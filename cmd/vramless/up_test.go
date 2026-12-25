package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/momoElbn/vramless/internal/agent"
	"github.com/momoElbn/vramless/internal/awsx"
	"github.com/momoElbn/vramless/internal/awsx/awsfake"
	"github.com/momoElbn/vramless/internal/catalog"
	"github.com/momoElbn/vramless/internal/config"
	"github.com/momoElbn/vramless/internal/team"
	"github.com/momoElbn/vramless/models"
)

var testBucket = awsx.BucketName(awsfake.Account, testRegion)

func contains(t *testing.T, text string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(text, w) {
			t.Errorf("output lacks %q:\n%s", w, text)
		}
	}
}

func TestUpDryRun(t *testing.T) {
	h := newHarness(t)
	writeConfig(t, h.home, "stacks: {dev: {model: dev-tiny, provider: bedrock}}\n")
	out := h.mustUp("--dry-run", "--model", "dev-tiny")
	contains(t, out,
		"Stack dev in ca-central-1, model dev-tiny",
		"ok    AWS credentials",
		"Plan: 3 to create, 0 to change, 0 to delete",
		"+ aws_autoscaling_group.gpu",
		"What AWS bills",
		"Spot m7i.xlarge or m6i.xlarge",
		"after 15m without a request, and after 12h at the latest",
		"Qwen/Qwen2.5-Coder-1.5B-Instruct from Hugging Face",
		"terraform apply",
		"Dry run: nothing was created, started or changed in AWS.",
	)
	if strings.Contains(out, "a month") || strings.Contains(out, "an hour") {
		t.Errorf("a price is printed, and none is measured yet:\n%s", out)
	}
	// The frontier model: where its requests go, and its catalog prices.
	contains(t, out, "Frontier model: Amazon Ergo 1.0 (ergo) through us.amazon.ergo-1.0",
		"processed in us-east-1, us-east-2, us-west-1 or us-west-2",
		"doesn't use its requests to train any model", "$1.1 in, $3.3 out per 1M (catalog, 2026-12-17)")
	contains(t, out, "While the GPU is off or busy, Amazon Ergo 1.0 answers through Bedrock")

	// Through OpenRouter: no Bedrock call, and a warning while the key isn't
	// stored.
	h = newHarness(t)
	writeConfig(t, h.home, "stacks: {dev: {model: dev-tiny, provider: openrouter}}\n")
	out = h.mustUp("--dry-run", "--model", "dev-tiny")
	contains(t, out, "Frontier model: Amazon Ergo 1.0 (ergo) through OpenRouter, only from providers that keep nothing",
		"the stack has no OpenRouter key, so its requests would fail", "Amazon Ergo 1.0 answers through OpenRouter, per token")
	if h.applies != 0 || len(h.launches) != 0 || len(h.serviceCmds) != 0 {
		t.Errorf("a dry run applied %d times, launched %v, ran %v", h.applies, h.launches, h.serviceCmds)
	}
	if m := h.cloud.Mutations(); len(m) != 0 {
		t.Errorf("a dry run changed AWS: %v", m)
	}
	// Neither the config (as the test wrote it), the service file nor
	// opencode's config.
	for name, data := range h.files() {
		if name == ".vramless/config.yaml" && data == "stacks: {dev: {model: dev-tiny, provider: openrouter}}\n" {
			continue
		}
		if !strings.HasPrefix(name, ".vramless/stacks/dev/") {
			t.Errorf("a dry run wrote %s", name)
		}
	}
}

// A dry run is for looking before anything else is set up.
func TestUpDryRunOnAnyMachine(t *testing.T) {
	h := newHarness(t)
	h.env.goos = "windows"
	h.env.look = func(string) (string, error) { return "", errors.New("not found") }
	t.Setenv(envAgentBinary, "/nowhere/vramless-agent")
	out := h.mustUp("--dry-run", "--model", "dev-tiny")
	contains(t, out, "Plan:", "What AWS bills", "the agent binary is missing", "Dry run")
}

func TestUp(t *testing.T) {
	h := newHarness(t)
	out := h.mustUp("--model", "dev-tiny", "--yes")
	contains(t, out, "Plan: 3 to create", "What AWS bills", "Made an API key", "Uploaded the agent",
		"Port 443 is open to 203.0.113.7/32 only", "The gateway runs on http://127.0.0.1:4141/v1", "Opening opencode")

	key := h.apiKey()
	if len(key) != 64 {
		t.Fatalf("no API key in SSM")
	}
	if h.applies != 1 || h.group().Desired != 1 {
		t.Errorf("applies = %d, desired = %d", h.applies, h.group().Desired)
	}
	if got := h.cloud.CIDRs(); !slices.Equal(got, []string{"203.0.113.7/32"}) {
		t.Errorf("rules = %v", got)
	}
	h.cloud.Update(func() {
		var agents []string
		for k := range h.cloud.Buckets[testBucket] {
			agents = append(agents, k)
		}
		if len(agents) != 1 || !strings.HasPrefix(agents[0], "agent/") || !strings.HasSuffix(agents[0], "/vramless-agent") {
			t.Errorf("objects = %v", agents)
		}
	})

	// opencode gets the key and the model, for that process only.
	if len(h.launches) != 1 {
		t.Fatalf("launches = %v", h.launches)
	}
	l := h.launches[0]
	if l.path != "/usr/bin/opencode" || !slices.Equal(l.args, []string{"--standalone"}) {
		t.Errorf("ran %s %v", l.path, l.args)
	}
	if !slices.Contains(l.env, envAPIKey+"="+key) || slices.Contains(l.env, envAPIKey+"=stale") || !slices.Contains(l.env, "TERM=xterm") {
		t.Errorf("opencode's environment lacks the key or the shell's variables")
	}
	if !slices.Contains(l.env, envOpencodeConfig+`={"model":"vramless/dev-tiny"}`) {
		t.Errorf("the model isn't selected: %v", l.env)
	}

	// The key is nowhere else: not on screen, in a file, in a command or in
	// this process's environment.
	for where, text := range h.files() {
		if strings.Contains(text, key) {
			t.Errorf("the API key is in %s", where)
		}
	}
	for _, text := range append(slices.Clone(h.serviceCmds), append(os.Environ(), out, strings.Join(l.args, " "))...) {
		if strings.Contains(text, key) {
			t.Errorf("the API key leaked into %.60q", text)
		}
	}

	files := h.files()
	contains(t, files[".config/opencode/opencode.json"], `"vramless"`, "{env:VRAMLESS_API_KEY}", "http://127.0.0.1:4141/v1", "dev-tiny")
	if strings.Contains(files[".config/opencode/opencode.json"], `"model": "vramless/`) {
		t.Error("the user's default model was changed")
	}
	contains(t, files[".vramless/config.yaml"], "model: dev-tiny")
	unit := files[".config/systemd/user/vramless-gateway-dev.service"]
	contains(t, unit, `ExecStart="/opt/vramless/vramless" serve`, `Environment="VRAMLESS_STACK=dev"`)
	if !slices.Contains(h.serviceCmds, "systemctl --user restart vramless-gateway-dev.service") {
		t.Errorf("the gateway wasn't started: %v", h.serviceCmds)
	}

	// The variables the module got.
	var vars map[string]any
	if err := json.Unmarshal([]byte(files[".vramless/stacks/dev/stack.tfvars.json"]), &vars); err != nil {
		t.Fatal(err)
	}
	args, _ := json.Marshal(vars["engine_args"])
	contains(t, string(args),
		`"--model","s3://`+testBucket+`/models/Qwen/Qwen2.5-Coder-1.5B-Instruct/2e1fd397ee46e1388853d2af2c993145b0f1098a/"`,
		`"--served-model-name","dev-tiny"`, `"--load-format","runai_streamer"`)
	if vars["client_cidr"] != "" || vars["create_bucket"] != true || vars["idle_timeout"] != "15m" || len(vars["agent_sha256"].(string)) != 64 {
		t.Errorf("variables = %v", vars)
	}
}

func TestUpAgainSkipsWhatExists(t *testing.T) {
	h := newHarness(t)
	h.mustUp("--model", "dev-tiny", "--yes")
	key, before := h.apiKey(), len(h.cloud.Mutations())

	// Nothing to create and the GPU runs: nothing is asked.
	out := h.mustUp()
	contains(t, out, "already there", "The model is ready.")
	if h.applies != 1 || h.apiKey() != key || len(h.launches) != 2 {
		t.Errorf("applies = %d, launches = %d, new key = %v", h.applies, len(h.launches), h.apiKey() != key)
	}
	if got := h.cloud.Mutations()[before:]; len(got) != 0 {
		t.Errorf("a second up changed AWS: %v", got)
	}

	// Turned off: waking it again bills, so it asks, but applies nothing.
	if err := awsx.SetDesired(t.Context(), h.cloud, awsx.GroupName("dev"), 0); err != nil {
		t.Fatal(err)
	}
	if out, err := h.up(); err == nil || !strings.Contains(err.Error(), "--yes") {
		t.Errorf("without a terminal: %v\n%s", err, out)
	}
	h.env.terminal = func(io.Reader) bool { return true }
	if out, err := h.run(newUpCmd(h.load, h.env), "n\n"); err == nil || !strings.Contains(out, "Start the instance? [y/N]") {
		t.Errorf("declined: %v\n%s", err, out)
	}
	if h.group().Desired != 0 {
		t.Error("started after a no")
	}
	if out, err := h.run(newUpCmd(h.load, h.env), "y\n"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if h.group().Desired != 1 || h.applies != 1 {
		t.Errorf("desired = %d, applies = %d", h.group().Desired, h.applies)
	}
}

func TestUpAsksBeforeCreating(t *testing.T) {
	h := newHarness(t)
	out, err := h.up("--model", "dev-tiny")
	if err == nil || !strings.Contains(err.Error(), "--yes") {
		t.Fatalf("%v\n%s", err, out)
	}
	if h.applies != 0 || len(h.cloud.Mutations()) != 0 {
		t.Errorf("applied %d times, changed %v without a confirmation", h.applies, h.cloud.Mutations())
	}
}

// New settings replace the running instance, which keeps the old ones.
func TestUpReplacesAnOutdatedInstance(t *testing.T) {
	h := newHarness(t)
	h.mustUp("--model", "dev-tiny", "--yes")
	first := h.group().Instances[0].ID

	writeConfig(t, h.home, "stacks: {dev: {model: dev-tiny, idle_timeout: 30m}}\n")
	out := h.mustUp("--yes")
	contains(t, out, "1 to change", "old settings; turning it off first")
	g := h.group()
	if len(g.Instances) != 1 || g.Instances[0].ID == first || g.Instances[0].TemplateVersion != g.TemplateVersion {
		t.Errorf("group = %+v", g)
	}
}

func TestUpMirrorsGPUWeightsOnACPUInstance(t *testing.T) {
	h := newHarness(t)
	h.load = gpuCatalog(t)
	marker := "models/Qwen/Test-35B-FP8/" + strings.Repeat("c", 40) + ".complete"
	var launched []string
	h.cloud.OnDesired = func(name string, n int) {
		g, _ := h.cloud.Group(name)
		if n != 1 {
			return
		}
		launched = append(launched, g.Instances[0].Type)
		if g.Instances[0].Type == "m7i.xlarge" { // the agent mirrors the weights
			h.cloud.Update(func() { h.cloud.Buckets[testBucket][marker] = awsfake.Object{} })
		}
	}
	out := h.mustUp("--yes")
	contains(t, out, "on a CPU instance", "The weights are in the bucket.")
	if want := []string{"m7i.xlarge", "g7e.2xlarge"}; !slices.Equal(launched, want) {
		t.Errorf("launched %v, want %v", launched, want)
	}
	g := h.group()
	if !slices.Equal(g.Types, []string{"g7e.2xlarge", "g7e.4xlarge"}) || g.Desired != 1 {
		t.Errorf("group = %+v", g)
	}

	// With the weights there, the next wake goes straight to the GPU.
	if err := awsx.SetDesired(t.Context(), h.cloud, awsx.GroupName("dev"), 0); err != nil {
		t.Fatal(err)
	}
	launched = nil
	out = h.mustUp("--yes")
	if !slices.Equal(launched, []string{"g7e.2xlarge"}) || strings.Contains(out, "CPU instance") {
		t.Errorf("launched %v\n%s", launched, out)
	}
}

// `up --tier team` makes the team table, joins this machine and reserves its
// context: the stack's mode is team, and the config and the team table record
// the membership (Phase 12).
func TestUpTeamJoinsAndReserves(t *testing.T) {
	h := newHarness(t)
	h.load = gpuCatalog(t)
	marker := "models/Qwen/Test-35B-FP8/" + strings.Repeat("c", 40) + ".complete"
	h.cloud.OnDesired = func(name string, n int) {
		g, _ := h.cloud.Group(name)
		if n != 1 || len(g.Instances) == 0 {
			return
		}
		if g.Instances[0].Type == "m7i.xlarge" { // the agent mirrors the weights
			h.cloud.Update(func() { h.cloud.Buckets[testBucket][marker] = awsfake.Object{} })
		}
	}
	out := h.mustUp("--tier", "team", "--yes")
	contains(t, out, "Joined team dev as member", "1M context")

	// The stack is a team stack now, and the config records the membership.
	cfg := h.configFile()
	contains(t, cfg, "mode: team", "team:", "username: member", "context: 1048576")

	// The team table holds the member with the reserved context.
	store := team.NewDynamo(h.cloud.Clients().DynamoDB, awsx.TeamTableName("dev"))
	members, err := store.ListMembers(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(members) != 1 {
		t.Fatalf("the team has %d members, want 1: %+v", len(members), members)
	}
	if members[0].Username != "member" || members[0].Context != team.Context1M {
		t.Errorf("member = %+v, want username member and a 1M context", members[0])
	}
}

// When the account already has a team under another name, `up --tier team`
// refuses and names the command that joins it, instead of making a second team.
func TestUpTeamRefusesWhenAnotherTeamExists(t *testing.T) {
	h := newHarness(t)
	h.load = gpuCatalog(t)
	stateBucket := awsx.StateBucketName(awsfake.Account, testRegion)
	h.cloud.Update(func() {
		h.cloud.Buckets[stateBucket] = map[string]awsfake.Object{
			"teamstack/stack.tfvars.json": {Data: []byte(`{"stack":"teamstack","team":true}`)},
		}
	})
	out, err := h.up("--tier", "team", "--stack", "newstack", "--yes")
	if err == nil || !strings.Contains(err.Error(), "vramless up --tier team --stack teamstack") {
		t.Errorf("the up did not refuse and name the team stack: %v\n%s", err, out)
	}
}

// AWS takes a moment to act on a group set to 0, and keeps the instance if
// the group is set back to 1 first: the copy's CPU instance must be gone
// before the GPU is woken, or it is kept and never serves.
func TestUpWaitsForTheCopyInstanceToGo(t *testing.T) {
	h := newHarness(t)
	h.load = gpuCatalog(t)
	h.cloud.ScaleInAfter = 3
	marker := "models/Qwen/Test-35B-FP8/" + strings.Repeat("c", 40) + ".complete"
	h.cloud.OnDesired = func(name string, n int) {
		g, _ := h.cloud.Group(name)
		if n == 1 && len(g.Instances) > 0 && g.Instances[0].Type == "m7i.xlarge" {
			h.cloud.Update(func() { h.cloud.Buckets[testBucket][marker] = awsfake.Object{} })
		}
	}
	h.mustUp("--yes")
	g := h.group()
	if len(g.Instances) != 1 || g.Instances[0].Type != "g7e.2xlarge" {
		t.Errorf("serving on %+v, want one g7e.2xlarge", g.Instances)
	}
}

// An instance of a type the group no longer chooses, such as a copy
// instance a group kept, is replaced before the wake.
func TestUpReplacesAnInstanceOfAnotherType(t *testing.T) {
	h := newHarness(t)
	h.load = gpuCatalog(t)
	marker := "models/Qwen/Test-35B-FP8/" + strings.Repeat("c", 40) + ".complete"
	h.cloud.OnDesired = func(name string, n int) {
		g, _ := h.cloud.Group(name)
		if n == 1 && len(g.Instances) > 0 && g.Instances[0].Type == "m7i.xlarge" {
			h.cloud.Update(func() { h.cloud.Buckets[testBucket][marker] = awsfake.Object{} })
		}
	}
	h.mustUp("--yes")
	name := awsx.GroupName("dev")
	h.cloud.Update(func() {
		g := h.cloud.Groups[name]
		g.Instances[0].Type = "m7i.xlarge"
	})
	out := h.mustUp("--yes")
	contains(t, out, "old settings; turning it off first")
	g := h.group()
	if len(g.Instances) != 1 || g.Instances[0].Type != "g7e.2xlarge" {
		t.Errorf("serving on %+v, want one g7e.2xlarge", g.Instances)
	}
}

// However the copy ends, the instance is off and the group is as it was.
func TestUpRestoresTheGroupWhenTheCopyFails(t *testing.T) {
	h := newHarness(t)
	h.load = gpuCatalog(t)
	h.cloud.OnDesired = func(name string, n int) {
		if n == 1 { // the instance gives up and turns itself off
			h.cloud.Update(func() { h.cloud.Groups[name].Desired, h.cloud.Groups[name].Instances = 0, nil })
		}
	}
	out, err := h.up("--yes")
	if err == nil || !strings.Contains(err.Error(), "vramless logs") {
		t.Fatalf("%v\n%s", err, out)
	}
	g := h.group()
	if !slices.Equal(g.Types, []string{"g7e.2xlarge", "g7e.4xlarge"}) || g.Desired != 0 {
		t.Errorf("group = %+v", g)
	}
	if len(h.launches) != 0 {
		t.Error("opencode was opened")
	}
}

func TestUpNoCode(t *testing.T) {
	h := newHarness(t)
	h.env.look = func(string) (string, error) { return "", os.ErrNotExist }
	out := h.mustUp("--model", "dev-tiny", "--yes", "--no-code")
	contains(t, out, "base URL  http://127.0.0.1:4141/v1", "model     dev-tiny",
		"aws ssm get-parameter --region ca-central-1 --name /vramless/dev/api-key")
	if len(h.launches) != 0 || strings.Contains(out, h.apiKey()) {
		t.Errorf("opencode opened %d times, or the key was printed", len(h.launches))
	}
}

func TestUpFailures(t *testing.T) {
	for _, tc := range []struct {
		name   string
		args   []string
		broken func(t *testing.T, h *harness)
		want   string
		// wantOutput is looked for in what was printed.
		wantOutput string
	}{
		{name: "a model that isn't pinned", args: []string{}, want: "use `vramless up --tier budget` meanwhile"},
		{name: "two models", args: []string{"--tier", "budget", "--model", "dev-tiny"}, want: "not both"},
		{name: "unknown model", args: []string{"--model", "nope"}, want: "not in the catalog"},
		{name: "unknown fallback", args: []string{"--model", "dev-tiny", "--fallback", "gpt"}, want: "use deepseek-v3.2, ergo, haiku, kimi-k3.1, minimax-m2.5, sonnet or off"},
		{
			name: "credentials", want: "check(s) failed", wantOutput: "aws sso login",
			broken: func(_ *testing.T, h *harness) { h.cloud.Errors["GetCallerIdentity"] = errors.New("expired") },
		},
		{
			name: "keys only in this shell", want: "check(s) failed", wantOutput: "AWS_PROFILE",
			broken: func(_ *testing.T, h *harness) { h.cloud.Source = "EnvConfigCredentials" },
		},
		{
			name: "quota", want: "check(s) failed", wantOutput: "servicequotas",
			broken: func(_ *testing.T, h *harness) { h.cloud.Quotas["L-34B43A08"] = 0 },
		},
		{
			name: "opencode 1", want: "--no-code",
			broken: func(_ *testing.T, h *harness) {
				h.env.run = func(context.Context, string, ...string) ([]byte, error) { return []byte("1.4.0\n"), nil }
			},
		},
		{
			name: "no agent binary", want: "make agent",
			broken: func(t *testing.T, _ *harness) { t.Setenv(envAgentBinary, "/nowhere/vramless-agent") },
		},
		{
			name: "an unsupported system", want: "macOS, Linux and Windows",
			broken: func(_ *testing.T, h *harness) { h.env.goos = "freebsd" },
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			if tc.broken != nil {
				tc.broken(t, h)
			}
			args := tc.args
			if args == nil {
				args = []string{"--model", "dev-tiny"}
			}
			out, err := h.up(append(args, "--yes")...)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("up %v = %v, want an error with %q\n%s", args, err, tc.want, out)
			}
			contains(t, out, tc.wantOutput)
			if h.applies != 0 || len(h.cloud.Mutations()) != 0 {
				t.Errorf("changed AWS anyway: %d applies, %v", h.applies, h.cloud.Mutations())
			}
		})
	}
}

func TestUpRefusesAnotherRegion(t *testing.T) {
	h := newHarness(t)
	h.mustUp("--model", "dev-tiny", "--yes")
	t.Setenv("VRAMLESS_REGION", "us-east-1")
	out, err := h.up("--yes")
	if err == nil || !strings.Contains(err.Error(), "down --remove") {
		t.Fatalf("%v\n%s", err, out)
	}
}

func TestUpSaysWhenTheInstanceTurnsItselfOff(t *testing.T) {
	h := newHarness(t)
	h.agentState = agent.Starting
	h.cloud.OnDesired = func(name string, n int) {
		if n == 1 {
			h.cloud.Update(func() { h.cloud.Groups[name].Desired, h.cloud.Groups[name].Instances = 0, nil })
		}
	}
	h.env.now = fastClock()
	writeConfig(t, h.home, "stacks: {dev: {model: dev-tiny, cold_policy: wait}}\n") // up waits only then
	out, err := h.up("--model", "dev-tiny", "--yes")
	if err == nil || !strings.Contains(err.Error(), "turned itself off") {
		t.Fatalf("%v\n%s", err, out)
	}
}

// With cold_policy fallback, the default, opencode opens while the model
// is still starting: the frontier model answers meanwhile. --no-code waits.
func TestUpOpensOpencodeWhileTheModelStarts(t *testing.T) {
	h := newHarness(t)
	h.agentState = agent.Starting // never ready
	out := h.mustUp("--model", "dev-tiny", "--yes")
	contains(t, out, "Amazon Ergo 1.0 through Bedrock answers until the model is ready", "Opening opencode")
	if len(h.launches) != 1 {
		t.Errorf("opencode launched %d times, want once", len(h.launches))
	}
	if g := h.cloud.Groups["vramless-dev-gpu"]; g == nil || g.Desired != 1 {
		t.Errorf("the instance wasn't woken: %+v", g)
	}
}

func TestOpencodeEnviron(t *testing.T) {
	env, err := opencodeEnviron([]string{"A=1", envOpencodeConfig + `={"theme":"x","model":"other/m"}`}, "k", "vramless/dev-tiny", "")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"A=1", envAPIKey + "=k", envOpencodeConfig + `={"model":"vramless/dev-tiny","theme":"x"}`}
	if !slices.Equal(env, want) {
		t.Errorf("env = %q, want %q", env, want)
	}
	// Inline config that can't be merged is kept, with a warning.
	env, err = opencodeEnviron([]string{envOpencodeConfig + `={// mine` + "\n}"}, "k", "vramless/dev-tiny", "")
	if err == nil || !slices.Contains(env, envAPIKey+"=k") || !slices.Contains(env, envOpencodeConfig+"={// mine\n}") {
		t.Errorf("env = %q, %v", env, err)
	}
}

func TestUpShowsHowFarTheWeightsAreCopied(t *testing.T) {
	h := newHarness(t)
	h.agentMirror = []agent.Progress{
		{Copied: 0, Total: 3 << 30}, {Copied: 1 << 20, Total: 3 << 30}, // the same tenth
		{Copied: 1 << 30, Total: 3 << 30}, {Copied: 2 << 30, Total: 3 << 30}, {Copied: 3 << 30, Total: 3 << 30},
	}
	out := h.mustUp("--model", "dev-tiny", "--yes", "--no-code")
	contains(t, out, "copying the weights: 0% (0 B of 3.0 GiB)", "copying the weights: 33% (1.0 GiB of 3.0 GiB)",
		"copying the weights: 66% (2.0 GiB of 3.0 GiB)", "copying the weights: 100% (3.0 GiB of 3.0 GiB)", "model ready")
	if n := strings.Count(out, "copying the weights:"); n != 4 {
		t.Errorf("%d progress lines, want one for each tenth reached: 4\n%s", n, out)
	}
	if strings.Contains(out, "\r") {
		t.Error("a redrawing bar without a terminal")
	}
}

// --budget says what it serves and the context it will get before anything
// is applied: measured, or not yet. The numbers are made up.
func TestUpBudgetSaysItsContext(t *testing.T) {
	budget := func(context, maxOutput int) catalogLoader {
		return func() (*catalog.Catalog, error) {
			c, err := models.Load()
			if err != nil {
				return nil, err
			}
			// The only budget model: with no context it isn't enabled, and
			// --tier budget would take another one.
			c.Models = slices.DeleteFunc(c.Models, func(m catalog.Model) bool {
				return m.Tier == catalog.TierBudget && m.ID != budgetModel
			})
			for i := range c.Models {
				if c.Models[i].ID == budgetModel {
					c.Models[i].Context, c.Models[i].MaxOutput = context, maxOutput
				}
			}
			return c, nil
		}
	}
	h := newHarness(t)
	h.load = budget(0, 0)
	out, err := h.up("--tier", "budget", "--dry-run")
	if err != nil {
		t.Fatalf("up: %v\n%s", err, out)
	}
	contains(t, out, "The budget model is qwen4-35b (UD-IQ4_XS) on one GPU (g6.4xlarge, gr6.4xlarge), served by Strata. Its context isn't measured yet: scripts/check-budget-model.sh measures it")
	if i, j := strings.Index(out, "isn't measured yet"), strings.Index(out, "terraform plan"); i < 0 || j < 0 || i > j {
		t.Error("the context isn't said before the plan")
	}

	h = newHarness(t)
	h.load = budget(20480, 5120)
	contains(t, h.mustUp("--tier", "budget", "--dry-run"), "served by Strata, with 20,480 tokens of context as measured and up to 5,120 per answer.")
}

// The budget model's own name is said, not the default's.
func TestUpNamesTheOtherBudgetModel(t *testing.T) {
	h := newHarness(t)
	h.load = models.Load
	contains(t, h.mustUp("--model", "muse-glimmer-1.5-budget-512k", "--dry-run"), "The budget model is muse-glimmer-1.5 (GSQ-RCO-IQ3_S) on one GPU (g6.2xlarge, g6.4xlarge, gr6.4xlarge), served by Strata, with 524,288 tokens")
}

// The shipped budget model: what `up --budget --dry-run` says, pinned.
func TestUpBudgetDryRun(t *testing.T) {
	h := newHarness(t)
	h.load = models.Load
	out := h.mustUp("--tier", "budget", "--dry-run")
	// A path under the home directory is written with the separators the golden file uses.
	out = regexp.MustCompile(`\$HOME[^\s)]*`).ReplaceAllStringFunc(strings.ReplaceAll(out, h.home, "$HOME"), filepath.ToSlash)
	golden(t, "up_budget_dry_run.golden.txt", out)
}

// Strata's args are its image's settings, passed as they are (it answers to
// any name); the files to copy, the engine and the Spot strategy go to
// Terraform.
func TestUpBudgetVars(t *testing.T) {
	h := newHarness(t)
	h.load = models.Load
	h.mustUp("--tier", "budget", "--dry-run")
	v := h.planned
	if args := v.EngineArgs; len(args) < 3 || args[0] != "CONTEXT=1048576" || args[2] != "MODEL=UD-IQ4_XS" || slices.Contains(args, "--alias") {
		t.Errorf("engine_args = %q", args)
	}
	if v.Engine != "strata" || len(v.ModelFiles) != 4 || v.SpotAllocation != "price-capacity-optimized" {
		t.Errorf("engine %q, model_files %q, spot allocation %q", v.Engine, v.ModelFiles, v.SpotAllocation)
	}
	// The engine reads the Q8_0 n-gram table, one of the files copied.
	set, _ := budgetSetting(v.EngineArgs, "STRATA_SET")
	if !strings.Contains(set, "ple-gguf=/models/"+v.ModelFiles[3]) {
		t.Errorf("STRATA_SET = %q, files %q", set, v.ModelFiles)
	}
	if !slices.Equal(v.InstanceTypes, []string{"g6.4xlarge", "gr6.4xlarge"}) {
		t.Errorf("instance_types = %q", v.InstanceTypes)
	}
	if v.GPUProfile != "gpu" {
		t.Errorf("gpu_profile = %q, want gpu", v.GPUProfile)
	}
}

// dev-tiny is the CPU model: Terraform is told the stack has no GPU, which is
// how it tells a CPU instance from a GPU one.
func TestUpTellsTerraformTheCPUModelIsCPU(t *testing.T) {
	h := newHarness(t)
	h.load = models.Load
	h.mustUp("--model", "dev-tiny", "--dry-run")
	if v := h.planned; v.GPUProfile != "cpu" {
		t.Errorf("gpu_profile = %q, want cpu", v.GPUProfile)
	}
}

func budgetSetting(args []string, name string) (string, bool) {
	for _, a := range args {
		if v, ok := strings.CutPrefix(a, name+"="); ok {
			return v, true
		}
	}
	return "", false
}

// llama.cpp is told the names it answers to, after the catalog's args, which
// name its file.
func TestUpLlamaCppVars(t *testing.T) {
	h := newHarness(t)
	h.load = func() (*catalog.Catalog, error) {
		c, err := models.Load()
		if err != nil {
			return nil, err
		}
		for i := range c.Models {
			if m := &c.Models[i]; m.ID == budgetModel {
				m.Engine, m.Files, m.Links = catalog.EngineLlamaCpp, []string{"Q4/*"}, nil
				m.Args = []string{"--model", "/models/Q4/m-00001-of-00002.gguf", "--jinja"}
			}
		}
		return c, nil
	}
	h.mustUp("--tier", "budget", "--dry-run")
	if args := h.planned.EngineArgs; len(args) < 4 || args[0] != "--alias" || args[1] != "vramless/qwen4-35b-budget,qwen4-35b-budget-1m" || args[2] != "--model" {
		t.Errorf("engine_args = %q", args)
	}
	if h.planned.Engine != "llamacpp" {
		t.Errorf("engine %q", h.planned.Engine)
	}
}

// VRAMLESS_CONTEXT serves another context for one run, as the context sweep
// does; it changes the engine's argument and the limits opencode is told.
func TestUpContextOverride(t *testing.T) {
	h := newHarness(t)
	h.load = models.Load
	t.Setenv("VRAMLESS_CONTEXT", "262144")
	out := h.mustUp("--tier", "budget", "--dry-run")
	contains(t, out, "with 262,144 tokens of context for this run (VRAMLESS_CONTEXT) and up to 32,768 per answer")
	if strings.Contains(out, "as measured") {
		t.Errorf("a context for one run is called measured:\n%s", out)
	}
	if args := h.planned.EngineArgs; !slices.Contains(args, "CONTEXT=262144") {
		t.Errorf("engine_args = %q, want CONTEXT=262144", args)
	}

	t.Setenv("VRAMLESS_CONTEXT", "lots")
	if _, err := h.up("--tier", "budget", "--dry-run"); err == nil || !strings.Contains(err.Error(), "want a number of tokens") {
		t.Errorf("VRAMLESS_CONTEXT=lots: %v", err)
	}
}

// VRAMLESS_INSTANCE_TYPE narrows the run to one of the profile's types and
// is never saved; a type the profile doesn't have is refused before anything
// is applied.
func TestUpInstanceTypeOverride(t *testing.T) {
	h := newHarness(t)
	h.load = models.Load
	t.Setenv("VRAMLESS_INSTANCE_TYPE", "g6.4xlarge")
	out := h.mustUp("--tier", "budget", "--dry-run")
	contains(t, out, "Instance type g6.4xlarge for this run only (VRAMLESS_INSTANCE_TYPE)")
	if !slices.Equal(h.planned.InstanceTypes, []string{"g6.4xlarge"}) {
		t.Errorf("instance_types = %q, want [g6.4xlarge]", h.planned.InstanceTypes)
	}

	t.Setenv("VRAMLESS_INSTANCE_TYPE", "g7.4xlarge")
	if _, err := h.up("--tier", "budget", "--dry-run"); err == nil || !strings.Contains(err.Error(), `runs on g6.4xlarge, gr6.4xlarge, not g7.4xlarge`) {
		t.Errorf("VRAMLESS_INSTANCE_TYPE=g7.4xlarge: %v", err)
	}

	// The stack's config never holds an instance type: the override is one
	// run's, and the next up is back to the whole profile.
	t.Setenv("VRAMLESS_INSTANCE_TYPE", "")
	h.mustUp("--tier", "budget", "--dry-run")
	if !slices.Equal(h.planned.InstanceTypes, []string{"g6.4xlarge", "gr6.4xlarge"}) {
		t.Errorf("instance_types = %q, want the whole profile", h.planned.InstanceTypes)
	}
}

// --chaos adds the FIS template for this up only, and says how to start it.
func TestUpChaos(t *testing.T) {
	h := newHarness(t)
	out := h.mustUp("--model", "dev-tiny", "--chaos", "--yes")
	if !h.planned.EnableChaos {
		t.Error("--chaos didn't enable the FIS template")
	}
	contains(t, out, "FIS template vramless-dev-spot-interruption", "aws fis start-experiment --region ca-central-1")
	h.mustUp("--yes")
	if h.planned.EnableChaos {
		t.Error("an up without --chaos kept the FIS template")
	}
}

// Under cold_policy wait the fallback only takes what a busy GPU can't, and
// the cost box says so.
func TestUpDryRunColdPolicyWait(t *testing.T) {
	h := newHarness(t)
	writeConfig(t, h.home, "stacks: {dev: {model: dev-tiny, cold_policy: wait}}\n")
	contains(t, h.mustUp("--dry-run"), "When the GPU is busy or fails (cold_policy: wait), Amazon Ergo 1.0 answers")
}

// Hybrid mode (Phase 10B): up saves --hybrid, lists the hybrid model in
// opencode's block and gives it to the plan agent, for an opencode that
// was checked with it; an older one gets the GPU's model for every agent.
func TestUpHybridOpencode(t *testing.T) {
	for _, tc := range []struct {
		name, version, hybrid string
	}{
		{"opencode_hybrid_off", "2.5.1", "off"},
		{"opencode_hybrid_on", "2.5.1", "kimi-k3.1"},
		{"opencode_hybrid_old_opencode", "2.3.2", "kimi-k3.1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			h.env.run = func(context.Context, string, ...string) ([]byte, error) { return []byte(tc.version + "\n"), nil }
			out := h.mustUp("--model", "dev-tiny", "--hybrid", tc.hybrid, "--yes")
			cfg, err := config.Load(filepath.Join(h.home, ".vramless", "config.yaml"))
			if err != nil {
				t.Fatal(err)
			}
			if got := cfg.Stacks["dev"].Hybrid; got != tc.hybrid {
				t.Errorf("hybrid saved as %q, want %q", got, tc.hybrid)
			}
			file, err := os.ReadFile(filepath.Join(h.home, ".config", "opencode", "opencode.json"))
			if err != nil {
				t.Fatal(err)
			}
			inline := ""
			for _, kv := range h.launches[0].env {
				if v, ok := strings.CutPrefix(kv, envOpencodeConfig+"="); ok {
					inline = v
				}
			}
			golden(t, tc.name+".golden.txt", "opencode "+tc.version+", --hybrid "+tc.hybrid+"\n\n"+
				"opencode.json:\n"+string(file)+"\n"+envOpencodeConfig+":\n"+inline+"\n")
			switch tc.name {
			case "opencode_hybrid_on":
				contains(t, out, "Hybrid: opencode's plan agent answers from Kimi K3.1 (kimi-k3.1) through us.moonshotai.kimi-k3.1, processed in",
					"billed per token", "The build agent stays on the GPU")
			case "opencode_hybrid_old_opencode":
				contains(t, out, "opencode 2.3.2: hybrid mode was checked with opencode 2.5.1 and later, so every agent, the plan agent too, uses the GPU's model")
			}
		})
	}
}

func TestUpHybridFlag(t *testing.T) {
	h := newHarness(t)
	h.env.run = func(context.Context, string, ...string) ([]byte, error) { return []byte("2.5.1\n"), nil }
	for _, bad := range []string{"no-such-model", "Bad Name"} {
		if out, err := h.up("--model", "dev-tiny", "--hybrid", bad, "--yes", "--no-code"); err == nil || !strings.Contains(err.Error(), "hybrid") {
			t.Errorf("--hybrid %s: %v\n%s", bad, err, out)
		}
	}
	if h.applies != 0 {
		t.Errorf("a refused --hybrid applied %d times", h.applies)
	}
	// The dry run's cost box lists the hybrid model's prices per 1M tokens,
	// and no monthly figure for it.
	out := h.mustUp("--model", "dev-tiny", "--hybrid", "kimi-k3.1", "--dry-run", "--yes")
	contains(t, out, "opencode's plan agent: Kimi K3.1 through Bedrock, per token: $", "per 1M (catalog,", "not in the estimate")
	// An API of the person's can be the hybrid model.
	writeConfig(t, h.home, "apis:\n  mine:\n    base_url: https://llm.example.com/v1\n    model: big-model\n    location: the EU\n    context: 200000\n    max_output: 32000\n")
	h.cloud.Params[awsx.ProviderAPIKeyParam("dev", "mine")] = "k"
	out = h.mustUp("--model", "dev-tiny", "--hybrid", "mine", "--yes", "--no-code")
	contains(t, out, "Hybrid: opencode's plan agent answers from big-model through your API mine (https://llm.example.com/v1), which runs requests in the EU",
		"planning  vramless/mine")
	p := provider(t, filepath.Join(h.home, ".config", "opencode", "opencode.json"))
	m, ok := p["models"].(map[string]any)["vramless/mine"].(map[string]any)
	if !ok || m["name"] != "mine via mine (Vramless)" {
		t.Errorf("models = %v", p["models"])
	}
}

func TestOpencodeEnvironPlanAgent(t *testing.T) {
	env, err := opencodeEnviron([]string{envOpencodeConfig + `={"agent":{"plan":{"temperature":0.1},"build":{"steps":5}}}`}, "k",
		"vramless/dev-tiny", "vramless/vramless/ergo")
	if err != nil {
		t.Fatal(err)
	}
	want := envOpencodeConfig + `={"agent":{"build":{"steps":5},"plan":{"model":"vramless/vramless/ergo","temperature":0.1}},"model":"vramless/dev-tiny"}`
	if !slices.Contains(env, want) {
		t.Errorf("env = %q, want %q", env, want)
	}
}

// On Windows the gateway is a Scheduled Task, and everything it needs is in files
// next to its definition: up writes them and starts the task, down removes both.
func TestUpAndDownOnWindows(t *testing.T) {
	h := newHarness(t)
	h.env.goos = "windows"
	h.env.user = `PC\me`
	record := h.env.serviceRun
	h.env.serviceRun = func(ctx context.Context, name string, args ...string) ([]byte, error) {
		_, _ = record(ctx, name, args...)
		if name == "powershell" { // Get-ScheduledTask: the task's state
			return []byte("Running\r\n"), nil
		}
		return nil, nil
	}

	out := h.mustUp("--model", "dev-tiny", "--yes")
	contains(t, out, "The gateway runs on http://127.0.0.1:4141/v1")
	files := h.files()
	contains(t, files[".vramless/stacks/dev/gateway.env"], "VRAMLESS_STACK=dev")
	if strings.Contains(files[".vramless/stacks/dev/gateway.env"], "VRAMLESS_API_KEY") {
		t.Error("the API key is in a file: it belongs in SSM")
	}
	if _, ok := files[".vramless/stacks/dev/gateway-task.xml"]; !ok {
		t.Errorf("no task definition among %d files", len(files))
	}
	for _, want := range []string{`schtasks /Create /TN Vramless\gateway-dev`, `schtasks /Run /TN Vramless\gateway-dev`} {
		if !slices.ContainsFunc(h.serviceCmds, func(c string) bool { return strings.HasPrefix(c, want) }) {
			t.Errorf("no %q among %v", want, h.serviceCmds)
		}
	}

	h.serviceCmds = nil
	out = h.mustDown()
	contains(t, out, "The gateway is stopped.")
	if !slices.Contains(h.serviceCmds, `schtasks /Delete /TN Vramless\gateway-dev /F`) {
		t.Errorf("the task was not deleted: %v", h.serviceCmds)
	}
	files = h.files()
	for _, gone := range []string{".vramless/stacks/dev/gateway-task.xml", ".vramless/stacks/dev/gateway.env"} {
		if _, ok := files[gone]; ok {
			t.Errorf("%s is still there", gone)
		}
	}
}

func TestUpDryRunOnWindowsNamesTheTask(t *testing.T) {
	h := newHarness(t)
	h.env.goos = "windows"
	out := h.mustUp("--dry-run", "--model", "dev-tiny")
	contains(t, out, `install and start the gateway (the Scheduled Task Vramless\gateway-dev)`)
}

// The line has the same number of values in both views: a compact one with a
// second value left over printed "%!(EXTRA string=Bedrock)" on a terminal.
func TestInstanceStartingHasNoFormatErrors(t *testing.T) {
	for _, pretty := range []bool{true, false} {
		got := instanceStarting(pretty, "Amazon Ergo 1.0", "Bedrock")
		if strings.Contains(got, "%!") || strings.Contains(got, "%s") {
			t.Errorf("pretty=%v: %q", pretty, got)
		}
		if !strings.Contains(got, "Amazon Ergo 1.0 answers until the model is ready") &&
			!strings.Contains(got, "Amazon Ergo 1.0 through Bedrock answers until the model is ready") {
			t.Errorf("pretty=%v: %q lacks the model", pretty, got)
		}
	}
}
