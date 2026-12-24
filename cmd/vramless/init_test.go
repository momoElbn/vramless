package main

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	quotatypes "github.com/aws/aws-sdk-go-v2/service/servicequotas/types"
	"github.com/aws/smithy-go"

	"github.com/momoElbn/vramless/internal/awsx"
	"github.com/momoElbn/vramless/models"
)

func (h *harness) init(stdin string, args ...string) (string, error) {
	h.t.Helper()
	return h.run(newInitCmd(h.load, h.env), stdin, args...)
}

func (h *harness) configFile() string {
	h.t.Helper()
	data, err := os.ReadFile(filepath.Join(h.home, ".vramless", "config.yaml"))
	if err != nil {
		return ""
	}
	return string(data)
}

func TestInitWithFlagsOnlyWritesTheConfig(t *testing.T) {
	h := newHarness(t)
	out, err := h.init("", "--fallback", "off", "--idle-timeout", "30m")
	if err != nil {
		t.Fatalf("init: %v\n%s", err, out)
	}
	contains(t, out, "Setting up stack dev in ca-central-1", "Checking the account:", "AWS credentials: account ********9012",
		"opencode: version 2.3.2", "Model: dev-tiny, the only one that can be deployed yet.",
		"Without a fallback, requests wait for the GPU (cold_policy: wait).", "Saved ", "model dev-tiny, fallback off, hybrid off, idle timeout 30m", "Next: vramless up")
	golden(t, "init_flags_only.golden.yaml", h.configFile())
	if h.cloud.BedrockAnswers != 0 {
		t.Error("init called Bedrock with the fallback off")
	}
	if m := h.cloud.Mutations(); len(m) != 0 {
		t.Errorf("init changed AWS: %v", m)
	}
}

func TestInitKeepsTheOtherStacksAndAnswers(t *testing.T) {
	h := newHarness(t)
	writeConfig(t, h.home, "stacks:\n  work:\n    model: dev-tiny\n    idle_timeout: 45m\n    fallback: off\n    cold_policy: wait\n")
	if out, err := h.init("", "--yes", "--stack", "dev", "--fallback", "off"); err != nil {
		t.Fatalf("init: %v\n%s", err, out)
	}
	contains(t, h.configFile(), "work:", "idle_timeout: 45m", "dev:", "idle_timeout: 15m")
	// Run again for the other stack: --yes keeps what is there.
	if out, err := h.init("", "--yes", "--stack", "work"); err != nil {
		t.Fatalf("init: %v\n%s", err, out)
	}
	contains(t, h.configFile(), "idle_timeout: 45m", `fallback: "off"`)
}

func TestInitWithoutATerminalNamesTheFlagsItNeeds(t *testing.T) {
	h := newHarness(t)
	out, err := h.init("")
	if err == nil {
		t.Fatalf("init without a terminal and without flags succeeded:\n%s", out)
	}
	for _, want := range []string{"no terminal to ask on", "--fallback", "--yes"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q lacks %q", err, want)
		}
	}
	if strings.Contains(err.Error(), "--model") {
		t.Errorf("error %q asks for --model, but only one model can be deployed", err)
	}
	if c := h.cloud.Calls(); len(c) != 0 || h.configFile() != "" {
		t.Errorf("it checked AWS (%v) or wrote a config before failing", c)
	}

	// With two models to choose from, --model is a needed flag too.
	h.load = gpuCatalog(t)
	_, err = h.init("", "--fallback", "off")
	if err == nil || !strings.Contains(err.Error(), "--model") || strings.Contains(err.Error(), "--idle-timeout") || strings.Contains(err.Error(), "--fallback") {
		t.Errorf("error = %v, want --model, not --fallback or --idle-timeout (it isn't asked)", err)
	}
}

func TestInitRefusesWhatItCantUse(t *testing.T) {
	h := newHarness(t)
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"--model", "nope", "--yes"}, "--model nope"},
		{[]string{"--model", "qwen4-35b", "--yes"}, "--model qwen4-35b"}, // not pinned yet in this catalog
		{[]string{"--fallback", "gpt", "--yes"}, "--fallback gpt: use deepseek-v3.2, ergo, glm-5, haiku, kimi-k2.5, kimi-k3.1, minimax-m2.5, sonnet or off"},
		{[]string{"--idle-timeout", "15", "--yes"}, "write a duration with a unit"},
		{[]string{"--idle-timeout", "10s", "--yes"}, "at least 1m"},
	} {
		if out, err := h.init("", tc.args...); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("init %v: err = %v, want %q\n%s", tc.args, err, tc.want, out)
		}
	}
	if h.configFile() != "" {
		t.Error("a refused init wrote the config")
	}
}

func TestInitAsksBeforeTheBilledBedrockCall(t *testing.T) {
	// Without --yes and without a terminal: not asked, not called.
	h := newHarness(t)
	out, err := h.init("", "--provider", "bedrock", "--fallback", "kimi-k3.1", "--idle-timeout", "15m")
	if err != nil {
		t.Fatalf("init: %v\n%s", err, out)
	}
	contains(t, out, "Bedrock isn't checked: its small call is billed, and init asks first. Pass --yes to allow it.")
	if h.cloud.BedrockAnswers != 0 {
		t.Error("Bedrock was called without a yes")
	}
	contains(t, h.configFile(), "fallback: kimi-k3.1", "routing: auto", "cold_policy: fallback")

	// With --yes: one call, and it passes.
	h = newHarness(t)
	out, err = h.init("", "--provider", "bedrock", "--fallback", "kimi-k3.1", "--idle-timeout", "15m", "--yes")
	if err != nil {
		t.Fatalf("init: %v\n%s", err, out)
	}
	// Where the requests go, and what Bedrock does with them (VRAMLESS.md §6).
	contains(t, out, "Bedrock fallback (us.moonshotai.kimi-k3.1): it answered",
		"Frontier model: Kimi K3.1 (kimi-k3.1) through us.moonshotai.kimi-k3.1, processed in ca-central-1, us-east-1, us-east-2 or us-west-2.",
		"Bedrock doesn't use its requests to train any model or share them with its maker. `--fallback off` keeps every request on the GPU.",
		"Bedrock data retention in ca-central-1: inherit")
	if h.cloud.BedrockAnswers != 1 {
		t.Errorf("%d Bedrock calls, want 1", h.cloud.BedrockAnswers)
	}

	// With a terminal and a no: skipped.
	h = newHarness(t)
	h.env.terminal = func(io.Reader) bool { return true }
	out, err = h.init("1\n1\n1\nn\n15m\n") // fallback, Bedrock, Kimi K3.1, no check
	if err != nil {
		t.Fatalf("init: %v\n%s", err, out)
	}
	if h.cloud.BedrockAnswers != 0 {
		t.Error("Bedrock was called after a no")
	}
	contains(t, out, "Check that Bedrock answers? This makes one small request (16 output tokens at most), which AWS bills. [Y/n]")
}

// A frontier model whose quota is 0 isn't called: the quota check says so,
// with the quota's code, and without the flag the fallback goes off.
func TestInitChecksTheFrontierModelsQuota(t *testing.T) {
	h := newHarness(t)
	h.cloud.Quotas["L-B37A8021"] = 0
	out, err := h.init("", "--provider", "bedrock", "--fallback", "kimi-k3.1", "--idle-timeout", "15m", "--yes")
	if err != nil {
		t.Fatalf("init: %v\n%s", err, out)
	}
	contains(t, out, "Bedrock quota for Kimi K3.1: the account's tokens-per-minute quota is 0 (L-B37A8021)",
		"processed in ca-central-1, us-east-1, us-east-2 or us-west-2.")
	if h.cloud.BedrockAnswers != 0 {
		t.Error("Bedrock was called with a quota of 0")
	}
	contains(t, h.configFile(), "fallback: kimi-k3.1")

	// The default, Ergo, is read where it is called: us-east-1.
	h = newHarness(t)
	h.cloud.Quotas["L-6DEC8A2E"] = 0
	out, err = h.init("", "--provider", "bedrock", "--idle-timeout", "15m", "--yes")
	if err != nil {
		t.Fatalf("init: %v\n%s", err, out)
	}
	contains(t, out, "(L-6DEC8A2E)", "processed in us-east-1, us-east-2, us-west-1 or us-west-2", "Without a fallback, requests wait for the GPU")
	contains(t, h.configFile(), `fallback: "off"`)

	// routing: country: only models that need a request to AWS have a Canada
	// profile. Another, named, is refused; with none named, frontier models go
	// off, with the reason.
	h = newHarness(t)
	writeConfig(t, h.home, "stacks:\n  dev:\n    routing: country\n")
	out, err = h.init("", "--provider", "bedrock", "--fallback", "kimi-k3.1", "--idle-timeout", "15m", "--yes")
	if err == nil || !strings.Contains(err.Error(), "fallback kimi-k3.1 has no ca inference profile, and routing: country keeps requests in CA (those that have one: haiku, sonnet)") {
		t.Errorf("init with routing country: %v\n%s", err, out)
	}
	out, err = h.init("", "--provider", "bedrock", "--idle-timeout", "15m", "--yes")
	if err != nil {
		t.Fatalf("init with routing country: %v\n%s", err, out)
	}
	contains(t, out, "routing: country keeps requests in CA, and no frontier model that works on a new account has a ca profile, so frontier models are off.", "--fallback: haiku, sonnet.")
	if cfg := h.configFile(); !strings.Contains(cfg, `fallback: "off"`) || strings.Contains(cfg, "backups") {
		t.Errorf("routing country wrote:\n%s", cfg)
	}
}

func TestInitTurnsTheFallbackOffWhenBedrockCantAnswer(t *testing.T) {
	throttled := &smithy.GenericAPIError{Code: "ThrottlingException", Message: "Too many requests"}

	// No flag for the fallback: it goes off, with the reason and the way back.
	h := newHarness(t)
	h.cloud.Errors["Converse"] = throttled
	out, err := h.init("", "--provider", "bedrock", "--idle-timeout", "15m", "--yes")
	if err != nil {
		t.Fatalf("init: %v\n%s", err, out)
	}
	contains(t, out, "tokens-per-minute quota", "servicequotas/home/services/bedrock", "--fallback off", "Without a fallback, requests wait for the GPU")
	contains(t, h.configFile(), `fallback: "off"`, "cold_policy: wait")

	// The person asked for kimi-k3.1: it stays, with the warning.
	h = newHarness(t)
	h.cloud.Errors["Converse"] = throttled
	out, err = h.init("", "--provider", "bedrock", "--fallback", "kimi-k3.1", "--idle-timeout", "15m", "--yes")
	if err != nil {
		t.Fatalf("init: %v\n%s", err, out)
	}
	contains(t, out, "tokens-per-minute quota")
	contains(t, h.configFile(), "fallback: kimi-k3.1")

	// Asked on a terminal: the person decides, and the default is to turn it off.
	h = newHarness(t)
	h.env.terminal = func(io.Reader) bool { return true }
	h.cloud.Errors["Converse"] = throttled
	out, err = h.init("1\n1\n1\ny\n\n15m\n") // fallback, Bedrock, Kimi K3.1, check, off
	if err != nil {
		t.Fatalf("init: %v\n%s", err, out)
	}
	contains(t, out, "Turn the fallback off for now? [Y/n]")
	contains(t, h.configFile(), `fallback: "off"`)
}

func TestInitOnATerminalAsksEachQuestion(t *testing.T) {
	h := newHarness(t)
	h.env.terminal = func(io.Reader) bool { return true }
	h.load = gpuCatalog(t)
	// The tier (1: Team, the only GPU tier this catalog has), the context
	// (1: the tier's one variant — the question is asked even so, as every
	// tier's models are chosen the same way), no frontier model (4). The
	// family question skips itself: the tier has one family. The idle
	// timeout isn't asked: a new stack keeps its 15 minutes.
	out, err := h.init("1\n1\n4\n")
	if err != nil {
		t.Fatalf("init: %v\n%s", err, out)
	}
	contains(t, out, "Which tier?", "Team · one GPU shared by several people, each with their own context",
		"Should a frontier model help your GPU model?", "1. Fallback: a frontier model answers while your GPU starts or is busy (recommended)",
		"4. Neither: every request waits for your GPU")
	if strings.Contains(out, "How long may the GPU idle") {
		t.Errorf("init asks about the idle timeout:\n%s", out)
	}
	contains(t, h.configFile(), "model: qwen4-35b-team-1m", "mode: team", `fallback: "off"`, "idle_timeout: 15m")
}

// The tier says whose stack it is: Team is a team's, the others one person's.
func TestInitTierSetsTheMode(t *testing.T) {
	h := newHarness(t)
	h.load = models.Load
	for _, tc := range []struct{ flag, value, mode string }{
		{"--tier", "team", "team"},
		{"--model", "qwen4-35b-team-1m", "team"}, // the same stack, still a team's
		{"--tier", "budget", "solo"},
		{"--model", "qwen4-35b-team-1m", "solo"}, // the 96 GB GPU for one person
	} {
		if out, err := h.init("", tc.flag, tc.value, "--fallback", "off", "--yes"); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		contains(t, h.configFile(), "mode: "+tc.mode)
	}
}

func TestInitTierFlagPicksTheTiersModel(t *testing.T) {
	h := newHarness(t)
	h.load = models.Load
	for tier, model := range map[string]string{"budget": "qwen4-35b-budget", "premium": "qwen4-35b-premium"} {
		if _, err := h.init("", "--tier", tier, "--fallback", "off", "--yes"); err != nil {
			t.Fatal(err)
		}
		contains(t, h.configFile(), "model: "+model)
	}
	if _, err := h.init("", "--tier", "budget", "--model", "dev-tiny", "--fallback", "off", "--yes"); err == nil || !strings.Contains(err.Error(), "not both") {
		t.Errorf("--tier with --model: err = %v", err)
	}
	if _, err := h.init("", "--tier", "nonsense", "--fallback", "off", "--yes"); err == nil || !strings.Contains(err.Error(), "use budget, premium or team") {
		t.Errorf("--tier nonsense: err = %v", err)
	}
}

func TestInitKeepsTheStacksModelWhileTheGPUQuotaIsPending(t *testing.T) {
	h := newHarness(t)
	h.load = gpuCatalog(t)
	h.cloud.Quotas["L-3819A6DF"] = 0
	created := time.Date(2026, 12, 13, 14, 46, 0, 0, time.UTC)
	h.cloud.QuotaRequests = map[string][]quotatypes.RequestedServiceQuotaChange{"L-3819A6DF": {
		{Status: quotatypes.RequestStatusCaseOpened, DesiredValue: aws.Float64(8), Created: &created},
	}}
	out, err := h.init("", "--yes", "--fallback", "off")
	if err != nil {
		t.Fatalf("init: %v\n%s", err, out)
	}
	contains(t, out, "your request for 8 vCPUs is still open (CASE_OPENED since 2026-12-13)",
		"there is no tier to choose yet")
	contains(t, h.configFile(), "model: qwen4-35b")

	// The quota is fine: the default stays the real model.
	h = newHarness(t)
	h.load = gpuCatalog(t)
	h.cloud.Quotas["L-3819A6DF"] = 32
	if out, err := h.init("", "--yes", "--fallback", "off"); err != nil {
		t.Fatalf("init: %v\n%s", err, out)
	}
	contains(t, h.configFile(), "model: qwen4-35b")
}

// The catalog as shipped: the Qwen4 models are pinned, and with the GPU quota
// the default is qwen4-35b.
func TestInitWithTheShippedCatalog(t *testing.T) {
	h := newHarness(t)
	h.load = models.Load
	h.cloud.Quotas["L-3819A6DF"] = 32
	out, err := h.init("", "--yes", "--fallback", "off")
	if err != nil {
		t.Fatalf("init: %v\n%s", err, out)
	}
	contains(t, h.configFile(), "model: qwen4-35b")

	h = newHarness(t)
	h.load = models.Load
	_, err = h.init("", "--fallback", "off", "--idle-timeout", "15m")
	if err == nil || !strings.Contains(err.Error(), "--model") {
		t.Errorf("with two models and no terminal, init = %v, want it to ask for --model", err)
	}
}

func TestInitStopsOnWhatCantBeWorkedAround(t *testing.T) {
	h := newHarness(t)
	h.cloud.Errors["GetCallerIdentity"] = errors.New("the SSO session has expired")
	out, err := h.init("", "--yes", "--fallback", "off")
	if err == nil || !strings.Contains(err.Error(), "1 check(s) failed") {
		t.Fatalf("err = %v\n%s", err, out)
	}
	contains(t, out, "the SSO session has expired", "Fix: sign in with `aws sso login`")
	if h.configFile() != "" {
		t.Error("init wrote the config after a failed check")
	}
}

func TestInitWarnsAboutOpencode(t *testing.T) {
	h := newHarness(t)
	h.env.look = func(string) (string, error) { return "", errors.New("not found") }
	out, err := h.init("", "--yes", "--fallback", "off")
	if err != nil {
		t.Fatalf("a missing opencode stopped init: %v\n%s", err, out)
	}
	contains(t, out, "warn  opencode: it isn't installed", "install opencode 2.x", "vramless up --no-code")

	h = newHarness(t)
	h.env.run = func(context.Context, string, ...string) ([]byte, error) { return []byte("1.9.0\n"), nil }
	out, err = h.init("", "--yes", "--fallback", "off")
	if err != nil {
		t.Fatalf("init: %v\n%s", err, out)
	}
	contains(t, out, "warn  opencode:", "install opencode 2.x")
}

func TestInitNamesTheFixWhenTheProfileCantBeLoaded(t *testing.T) {
	h := newHarness(t)
	h.env.aws = func(context.Context, string) (*awsx.Clients, error) {
		return nil, errors.New("AWS configuration: failed to get shared config profile, nope")
	}
	out, err := h.init("", "--yes", "--fallback", "off")
	if err == nil {
		t.Fatalf("init succeeded:\n%s", out)
	}
	for _, want := range []string{"failed to get shared config profile", "AWS_PROFILE", "aws configure sso"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q lacks %q", err, want)
		}
	}
	if h.configFile() != "" {
		t.Error("init wrote the config")
	}
}

// A Bedrock stack gets the catalog's backups that its routing reaches
// (D22); --backups names others or turns them off.
func TestInitGivesBedrockStacksBackups(t *testing.T) {
	h := newHarness(t)
	out, err := h.init("", "--provider", "bedrock", "--fallback", "kimi-k3.1", "--idle-timeout", "15m")
	if err != nil {
		t.Fatalf("init: %v\n%s", err, out)
	}
	contains(t, h.configFile(), "backups:\n      - kimi-k2.5\n      - glm-5\n      - deepseek-v3.2\n      - minimax-m2.5\n")

	for _, tc := range []struct {
		args []string
		want string // in the config, or "" for no backups
	}{
		{[]string{"--backups", "kimi-k2.5"}, "backups:\n      - kimi-k2.5\n"},
		{[]string{"--backups", "off"}, ""},
	} {
		h := newHarness(t)
		if out, err := h.init("", append([]string{"--provider", "bedrock", "--fallback", "kimi-k3.1", "--idle-timeout", "15m"}, tc.args...)...); err != nil {
			t.Fatalf("init %v: %v\n%s", tc.args, err, out)
		}
		if got := h.configFile(); tc.want == "" && strings.Contains(got, "backups") || tc.want != "" && !strings.Contains(got, tc.want) {
			t.Errorf("init %v wrote:\n%s", tc.args, got)
		}
	}

	// A backup routing: global can't reach (each runs in us-east-1 only) is
	// refused.
	h = newHarness(t)
	writeConfig(t, h.home, "stacks:\n  dev:\n    routing: global\n")
	if _, err := h.init("", "--provider", "bedrock", "--fallback", "ergo", "--idle-timeout", "15m", "--backups", "glm-5"); err == nil || !strings.Contains(err.Error(), "--backups: backups: fallback glm-5") {
		t.Errorf("a backup routing global can't reach: %v", err)
	}

	// OpenRouter has no backups, and asking for one is refused.
	h = newHarness(t)
	if _, err := h.init("", "--provider", "openrouter", "--fallback", "off", "--idle-timeout", "15m", "--backups", "glm-5"); err == nil || !strings.Contains(err.Error(), "need --provider bedrock") {
		t.Errorf("backups with OpenRouter: %v", err)
	}
}
