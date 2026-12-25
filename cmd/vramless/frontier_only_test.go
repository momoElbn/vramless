package main

import (
	"io"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/momoElbn/vramless/internal/meter"
	"github.com/momoElbn/vramless/internal/ui"
	"github.com/momoElbn/vramless/internal/ui/uitest"
)

// Phase 10D: up --gpu off makes the API key and starts the gateway, and
// nothing else in AWS.
func TestUpFrontierOnlyCreatesNothingButTheKey(t *testing.T) {
	h := newHarness(t)
	out, err := h.up("--gpu", "off", "--yes", "--no-code")
	if err != nil {
		t.Fatalf("up: %v\n%s", err, out)
	}
	contains(t, out, "There is no GPU", "Made an API key", "The gateway runs on", "model     vramless/ergo (no GPU)")
	contains(t, h.configFile(), `gpu: "off"`, "fallback: ergo", "hybrid: \"off\"")
	if h.terraform != 0 || h.applies != 0 {
		t.Errorf("Terraform was opened %d times and applied %d", h.terraform, h.applies)
	}
	for _, call := range h.cloud.Calls() {
		for _, bad := range []string{"SetDesiredCapacity", "RunInstances", "CreateBucket", "PutObject", "AuthorizeSecurityGroupIngress", "DescribeInstanceTypes"} {
			if strings.Contains(call, bad) {
				t.Errorf("a frontier-only up called %s", call)
			}
		}
	}
	if h.apiKey() == "" {
		t.Error("no API key in SSM")
	}
	if _, _, bucket := h.deployed(); bucket {
		t.Error("a bucket was made")
	}
	if len(h.serviceCmds) == 0 {
		t.Error("the gateway service wasn't started")
	}
}

func TestUpFrontierOnlyFlagsAndStates(t *testing.T) {
	h := newHarness(t)
	for name, tc := range map[string]struct {
		args []string
		want string
	}{
		"a GPU model":       {[]string{"--gpu", "off", "--model", "dev-tiny"}, "choose a GPU model"},
		"the budget model":  {[]string{"--gpu", "off", "--tier", "budget"}, "choose a GPU model"},
		"hybrid":            {[]string{"--gpu", "off", "--hybrid", "ergo"}, "don't go together"},
		"no frontier model": {[]string{"--gpu", "off", "--fallback", "off"}, "can't be off"},
		"a wrong value":     {[]string{"--gpu", "maybe"}, "use on or off"},
		"an unknown model":  {[]string{"--gpu", "off", "--fallback", "no-such-model"}, "no-such-model"},
	} {
		args := append(tc.args, "--yes", "--no-code")
		if out, err := h.up(args...); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: err = %v, want %q\n%s", name, err, tc.want, out)
		}
	}
	// A frontier-only stack with a running GPU instance isn't switched
	// under it: the GPU bills.
	h = newHarness(t)
	h.mustUp("--model", "dev-tiny", "--yes", "--no-code")
	if out, err := h.up("--gpu", "off", "--yes", "--no-code"); err == nil || !strings.Contains(err.Error(), "vramless down") {
		t.Errorf("--gpu off over a running GPU: %v\n%s", err, out)
	}
	// Turned off first, the same command goes on, and the GPU setup stays.
	h.mustDown()
	h.mustUp("--gpu", "off", "--yes", "--no-code")
	if g, _, _ := h.deployed(); !g {
		t.Error("the GPU setup was deleted by switching")
	}
	// And --gpu on brings the GPU back to the config.
	h.mustUp("--gpu", "on", "--model", "dev-tiny", "--yes", "--no-code")
	if strings.Contains(h.configFile(), "gpu:") {
		t.Errorf("--gpu on left a gpu key:\n%s", h.configFile())
	}
}

func TestUpFrontierOnlyDryRun(t *testing.T) {
	h := newHarness(t)
	out, err := h.up("--gpu", "off", "--dry-run")
	if err != nil {
		t.Fatalf("up: %v\n%s", err, out)
	}
	contains(t, out, "Steps:", "make the API key", "Dry run: nothing was created")
	if h.configFile() != "" || h.apiKey() != "" {
		t.Error("a dry run saved a config or made a key")
	}
}

// init: --gpu off, or the tier question's fourth answer, saves a stack with no
// GPU and checks no instance type or quota.
func TestInitFrontierOnly(t *testing.T) {
	h := newHarness(t)
	out, err := h.init("", "--gpu", "off", "--fallback", "ergo", "--provider", "bedrock", "--yes")
	if err != nil {
		t.Fatalf("init: %v\n%s", err, out)
	}
	contains(t, out, "no GPU: frontier model ergo through Bedrock answers everything", "Next: vramless up")
	contains(t, h.configFile(), `gpu: "off"`, "fallback: ergo", "hybrid: \"off\"")
	for _, call := range h.cloud.Calls() {
		// The Spot quotas (G/VT and Standard) are the GPU's; Bedrock's are the model's.
		if strings.Contains(call, "InstanceType") || strings.Contains(call, "L-3819A6DF") || strings.Contains(call, "L-34B43A08") {
			t.Errorf("init --gpu off called %s", call)
		}
	}
	if strings.Contains(out, "Spot vCPU quota") {
		t.Errorf("init checked the GPU quota:\n%s", out)
	}

	for name, tc := range map[string]struct {
		args []string
		want string
	}{
		"a model":  {[]string{"--gpu", "off", "--model", "dev-tiny"}, "choose a GPU model"},
		"hybrid":   {[]string{"--gpu", "off", "--hybrid", "ergo"}, "doesn't apply"},
		"no model": {[]string{"--gpu", "off", "--fallback", "off"}, "can't be off"},
		"a value":  {[]string{"--gpu", "maybe"}, "use on or off"},
	} {
		if _, err := h.init("", append(tc.args, "--yes")...); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: err = %v, want %q", name, err, tc.want)
		}
	}
}

func TestInitTierQuestionOffersNoGPU(t *testing.T) {
	h := newHarness(t)
	h.env.terminal = func(io.Reader) bool { return true }
	h.load = gpuCatalog(t)
	// The tier (2: frontier only, after the Team tier), where it runs
	// (1: Bedrock), which model (1: Ergo), then the billed Bedrock call.
	out, err := h.init("\n2\n1\n1\ny\n")
	if err != nil {
		t.Fatalf("init: %v\n%s", err, out)
	}
	contains(t, out, "Which tier?", "2. Frontier only · no GPU", "Which frontier model answers?")
	if strings.Contains(out, "Should a frontier model help") {
		t.Errorf("a stack with no GPU was asked what the frontier model is for:\n%s", out)
	}
	contains(t, h.configFile(), `gpu: "off"`, "fallback: ergo")

	// Running init again offers it as the default, and a GPU tier takes it
	// back: the region (Enter; nothing is in AWS yet), the tier (1: Team), the model, the context to reserve and the
	// username, then no frontier model (4).
	h2 := h
	out, err = h2.init("\n1\n1\n1\n\n4\n")
	if err != nil {
		t.Fatalf("init again: %v\n%s", err, out)
	}
	if strings.Contains(h.configFile(), "gpu:") {
		t.Errorf("choosing a GPU tier left gpu: off:\n%s", h.configFile())
	}
}

func TestDownAndStatusFrontierOnly(t *testing.T) {
	h := newHarness(t)
	h.mustUp("--gpu", "off", "--yes", "--no-code")

	out := h.status()
	contains(t, out, "Stack dev in ca-central-1, model ergo, no GPU", "Gateway:", "running on", "Model:", "answers every request (the stack has no GPU)", "Today:", "0 request(s)")
	if strings.Contains(out, "GPU:") || strings.Contains(out, "Problems") {
		t.Errorf("status shows a GPU row or a problem:\n%s", out)
	}
	h.onATerminal()
	compact := seen(t, h, h.status())
	golden(t, "status_frontier_only_terminal.golden.txt", compact)
	h.env.screen = nil

	down := h.mustDown()
	contains(t, down, "The gateway is stopped.", "This stack has no GPU, so only the gateway ran")
	if strings.Contains(down, "instance") {
		t.Errorf("down talks about an instance:\n%s", down)
	}
	h.onATerminal()
	golden(t, "down_frontier_only_terminal.golden.txt", seen(t, h, h.mustDown("--remove", "--yes")))
	if h.apiKey() != "" {
		t.Error("the API key is still in SSM after down --remove")
	}
}

// cost: a stack with no GPU has no GPU card or column, and its total is the
// model's tokens alone.
func TestCostFrontierOnly(t *testing.T) {
	home := isolate(t)
	writeConfig(t, home, "stacks:\n  dev:\n    gpu: \"off\"\n    fallback: ergo\n    provider: bedrock\n")
	store, err := meter.OpenSQLite(filepath.Join(home, ".vramless", "usage.db"))
	if err != nil {
		t.Fatal(err)
	}
	at := costNow.Add(-2 * time.Hour)
	for _, r := range []meter.Request{
		{TS: at, Stack: "dev", Model: "vramless/ergo", Backend: meter.BackendBedrock, Status: 200, Duration: time.Second,
			PromptTokens: 1_000_000, CompletionTokens: 500_000, FrontierModel: "ergo", SessionID: "s-one"},
		{TS: at.Add(time.Minute), Stack: "dev", Model: "vramless/ergo", Backend: meter.BackendBedrock, Status: 429, Duration: time.Second, FrontierModel: "ergo", SessionID: "s-one"},
	} {
		if err := store.Record(t.Context(), r); err != nil {
			t.Fatal(err)
		}
	}
	_ = store.Close()

	out, err := runCost(t, priced(1, 2))
	if err != nil {
		t.Fatal(err)
	}
	contains(t, out, "no GPU", "REQUESTS", "COST", "Model: ergo on Bedrock at $1.0000 in and $2.0000 out per 1M tokens.", "Total: $2.0000")
	if strings.Contains(out, "GPU:") || strings.Contains(out, "FALLBACK") || strings.Contains(out, "HYBRID") {
		t.Errorf("a GPU column or line in a stack with no GPU:\n%s", out)
	}
	j, err := runCost(t, priced(1, 2), "--json")
	if err != nil || !strings.Contains(j, `"no_gpu": true`) {
		t.Errorf("--json: %v\n%s", err, j)
	}

	env := cloudEnv{screen: func(io.Writer) ui.Env { return ui.Env{Terminal: true, UTF8: true, Width: 100} }}
	for name, args := range map[string][]string{"cost_frontier_only_terminal.golden.txt": nil, "cost_frontier_only_by_model_terminal.golden.txt": {"--by", "model"}} {
		compact, err := runCostOn(t, env, priced(1, 2), args...)
		if err != nil {
			t.Fatal(err)
		}
		golden(t, name, strings.Join(uitest.Screen(compact), "\n")+"\n")
	}
}

func TestLogsFrontierOnly(t *testing.T) {
	h := newHarness(t)
	h.mustUp("--gpu", "off", "--yes", "--no-code")
	out, err := h.run(newLogsCmd(h.env), "")
	if err != nil {
		t.Fatalf("logs: %v\n%s", err, out)
	}
	contains(t, out, "== gateway", "This stack has no GPU, so there is no instance log")
	if strings.Contains(out, "CloudWatch") {
		t.Errorf("logs looked for an instance log:\n%s", out)
	}
}
