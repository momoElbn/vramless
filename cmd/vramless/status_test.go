package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	cwtypes "github.com/aws/aws-sdk-go-v2/service/cloudwatchlogs/types"

	"github.com/momoElbn/vramless/internal/agent"
	"github.com/momoElbn/vramless/internal/awsx"
	"github.com/momoElbn/vramless/internal/meter"
	"github.com/momoElbn/vramless/internal/openrouter"
	"github.com/momoElbn/vramless/internal/team"
	"github.com/momoElbn/vramless/internal/version"
)

func (h *harness) status() string {
	h.t.Helper()
	out, err := h.run(newStatusCmd(h.load, h.env), "")
	if err != nil {
		h.t.Fatalf("status: %v\n%s", err, out)
	}
	return out
}

func TestStatus(t *testing.T) {
	h := newHarness(t)
	h.env.frontier.openRouter = openrouter.Client{Site: newFakeOpenRouter(t).srv.URL}
	h.cloud.Params[awsx.OpenRouterKeyParam("dev")] = testORKey
	contains(t, h.status(), "GPU:      not deployed", "isn't deployed", "Fix: vramless up", "Gateway:  not installed")

	h.mustUp("--model", "dev-tiny", "--yes")
	before := len(h.cloud.Mutations())
	out := h.status()
	contains(t, out, "Stack dev in ca-central-1, model dev-tiny", "GPU:      READY: i-", "m7i.xlarge, ca-central-1a",
		"Idle:     turns off in 14m0s without a request", "Gateway:  running on http://127.0.0.1:4141/v1",
		"Today:", "h of GPU time", "0 request(s), 0 answered by the fallback")
	if strings.Contains(out, "Problems:") {
		t.Errorf("a healthy stack has problems:\n%s", out)
	}
	if strings.Contains(out, h.apiKey()) {
		t.Error("the key is printed")
	}
	if got := h.cloud.Mutations()[before:]; len(got) != 0 {
		t.Errorf("status changed %v", got)
	}

	// The address moved and the config changed.
	h.ip = "198.51.100.9"
	writeConfig(t, h.home, "stacks: {dev: {model: qwen4-35b}}\n")
	h.load = gpuCatalog(t)
	contains(t, h.status(), "doesn't let this machine's address (198.51.100.9) in", "serves dev-tiny, not the config's qwen4-35b")

	h.mustDown()
	contains(t, h.status(), "GPU:      off", "Gateway:  not installed")
}

func TestStatusWithoutCredentials(t *testing.T) {
	h := newHarness(t)
	h.cloud.Errors["GetCallerIdentity"] = errors.New("the SSO session has expired")
	contains(t, h.status(), "GPU:      unknown", "the SSO session has expired", "aws sso login")
}

// A gateway left running across an upgrade still runs the old binary: brew
// replaces the CLI, but launchd keeps the process until `vramless up`
// restarts it. Status warns with both versions and the command that fixes it.
func TestStatusWarnsWhenTheGatewayIsOlder(t *testing.T) {
	h := newHarness(t)
	h.mustUp("--model", "dev-tiny", "--yes", "--no-code")

	// A release CLI against a gateway that doesn't report a version: the
	// gateway is older than the version field. The gateway's answer is
	// stubbed, not asked over HTTP: nothing listens on the stack's address
	// in a test, and a real gateway there would make this test lie.
	h.env.gatewayVersion = func(context.Context, string) (string, error) { return "", nil }
	oldVersion, oldRead := version.Version, version.ReadBuildInfo
	t.Cleanup(func() { version.Version, version.ReadBuildInfo = oldVersion, oldRead })
	version.Version = "v9.9.9"
	version.ReadBuildInfo = func() (*debug.BuildInfo, bool) { return nil, false }

	out := h.status()
	contains(t, out,
		"the gateway is running, but doesn't report its version",
		"it is older than this vramless (v9.9.9)",
		"vramless up restarts it")

	// A gateway that reports an older version, and one that reports the
	// same: the second is healthy, and says nothing.
	h.env.gatewayVersion = func(context.Context, string) (string, error) { return "v0.1.0", nil }
	out = h.status()
	contains(t, out, "the gateway is running v0.1.0, but this vramless is v9.9.9", "vramless up restarts it on the new version")

	h.env.gatewayVersion = func(context.Context, string) (string, error) { return "v9.9.9", nil }
	out = h.status()
	if strings.Contains(out, "Problems:") || strings.Contains(out, "doesn't report") {
		t.Errorf("a gateway on the CLI's version has a problem:\n%s", out)
	}

	// A development build says nothing: only a release knows the user
	// upgraded.
	version.Version = "dev"
	h.env.gatewayVersion = func(context.Context, string) (string, error) { return "", nil }
	out = h.status()
	if strings.Contains(out, "Problems:") || strings.Contains(out, "report its version") {
		t.Errorf("a dev build warned about the gateway:\n%s", out)
	}

	// A gateway that can't be reached: status's other lines say so; don't
	// report the version check twice.
	h.env.gatewayVersion = func(context.Context, string) (string, error) { return "", errors.New("connection refused") }
	out = h.status()
	if strings.Contains(out, "report its version") || strings.Contains(out, "older than this vramless") {
		t.Errorf("an unreachable gateway's version was reported:\n%s", out)
	}
}

func activity(message string) awsx.Activity {
	return awsx.Activity{Description: "Launching a new EC2 instance", Status: "Failed", Message: message, Start: time.Now()}
}

func TestStatusShowsNoCapacity(t *testing.T) {
	h := newHarness(t)
	h.cloud.Deploy("dev", []string{"c7i.xlarge"}, "1")
	h.cloud.Update(func() {
		h.cloud.Groups["vramless-dev-gpu"].Desired = 1
		h.cloud.Activities = append(h.cloud.Activities, activity("There is no Spot capacity available."))
	})
	contains(t, h.status(), "GPU:      WARMING", "AWS can't start an instance: There is no Spot capacity available.")
}

func TestLogs(t *testing.T) {
	h := newHarness(t)
	h.cloud.Deploy("dev", []string{"c7i.xlarge"}, "1")
	dir := filepath.Join(h.home, ".vramless", "stacks", "dev")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	long := strings.Repeat("x", gatewayTail) + "\ngateway line\n"
	if err := os.WriteFile(filepath.Join(dir, "gateway.log"), []byte(long), 0o600); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	for i, m := range []string{"too old", "agent started\n", "vllm loading"} {
		at := now.Add(-time.Minute * time.Duration(10-i))
		if i == 0 {
			at = now.Add(-2 * time.Hour)
		}
		h.cloud.Events = append(h.cloud.Events, cwtypes.FilteredLogEvent{
			EventId: aws.String(m), Timestamp: aws.Int64(at.UnixMilli()), LogStreamName: aws.String("agent/i-1"), Message: aws.String(m),
		})
	}
	out, err := h.run(newLogsCmd(h.env), "")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	contains(t, out, "== gateway", "gateway line", "== instance (CloudWatch log group vramless-dev-gpu",
		"agent/i-1 agent started\n", "agent/i-1 vllm loading")
	if strings.Contains(out, "too old") || strings.Contains(out, "xxxx") {
		t.Errorf("more than asked for:\n%.200s", out)
	}
	if !newLogsCmd(h.env).Hidden {
		t.Error("logs should be hidden")
	}
}

func TestStatusShowsTheWeightsCopy(t *testing.T) {
	h := newHarness(t)
	h.mustUp("--model", "dev-tiny", "--yes", "--no-code")
	h.agentState = agent.Starting
	h.agentMirror = slices.Repeat([]agent.Progress{{Copied: 1 << 30, Total: 4 << 30}}, 10)
	contains(t, h.status(), "GPU:      WARMING", "Weights:  copying into the bucket: 25% (1.0 GiB of 4.0 GiB)")
	h.agentMirror = nil
	if strings.Contains(h.status(), "Weights:") {
		t.Error("status shows a copy that isn't running")
	}
}

// status names the frontier model and counts today's fallbacks by reason.
func TestStatusShowsTheFallbacks(t *testing.T) {
	h := newHarness(t)
	store, err := meter.OpenSQLite(filepath.Join(h.home, ".vramless", "usage.db"))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	for _, reason := range []string{"cold", "cold", "overload"} {
		if err := store.Record(context.Background(), meter.Request{TS: now, Stack: "dev", Backend: meter.BackendBedrock,
			Status: 200, Duration: time.Second, FallbackReason: reason}); err != nil {
			t.Fatal(err)
		}
	}
	_ = store.Close()
	// A config written before provider existed keeps Bedrock.
	writeConfig(t, h.home, "stacks: {dev: {model: dev-tiny}}\n")
	contains(t, h.status(), "Frontier: Amazon Ergo 1.0 answers while the GPU is off or busy, through Bedrock (us.amazon.ergo-1.0)",
		"3 answered by the fallback (cold 2, overload 1)")
	// With backups, status names them and where they run.
	writeConfig(t, h.home, "stacks: {dev: {model: dev-tiny, backups: [kimi-k2.5, glm-5, deepseek-v3.2]}}\n")
	contains(t, h.status(), "through Bedrock (us.amazon.ergo-1.0); when it is busy, Kimi K2.5 (us-east-1 only), then GLM 5 (us-east-1 only), then DeepSeek V3.2 (us-east-1 only)")

	// Under cold_policy wait it only takes what a busy GPU can't; a quota
	// of 0 is a problem to fix.
	h.cloud.Quotas["L-B37A8021"] = 0
	writeConfig(t, h.home, "stacks: {dev: {model: dev-tiny, fallback: kimi-k3.1, cold_policy: wait}}\n")
	contains(t, h.status(), "Frontier: Kimi K3.1 answers only when the GPU is busy or fails (cold_policy: wait), through Bedrock (us.moonshotai.kimi-k3.1)",
		"the fallback, Kimi K3.1: the account's tokens-per-minute quota is 0 (L-B37A8021)")

	writeConfig(t, h.home, "stacks: {dev: {model: dev-tiny, fallback: \"off\", cold_policy: wait}}\n")
	contains(t, h.status(), "Frontier: off (--fallback off)")
}

// Through OpenRouter, status shows the key's spending and today's refusals,
// with what fixes them.
func TestStatusShowsOpenRouter(t *testing.T) {
	h := newHarness(t)
	or := newFakeOpenRouter(t)
	h.env.frontier.openRouter = openrouter.Client{Site: or.srv.URL}
	writeConfig(t, h.home, "stacks: {dev: {model: dev-tiny, provider: openrouter, fallback: kimi-k3.1}}\n")
	contains(t, h.status(), "Frontier: Kimi K3.1 answers while the GPU is off or busy, through OpenRouter (zero-retention providers only)",
		"Spend:    OpenRouter isn't connected", "the stack uses OpenRouter, and has no OpenRouter key")

	h.cloud.Params[awsx.OpenRouterKeyParam("dev")] = testORKey
	store, err := meter.OpenSQLite(filepath.Join(h.home, ".vramless", "usage.db"))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Record(context.Background(), meter.Request{TS: time.Now().UTC(), Stack: "dev", Backend: meter.BackendGPU,
		Status: 200, Duration: time.Second, FallbackRefused: openrouter.CauseCredits}); err != nil {
		t.Fatal(err)
	}
	if err := store.Record(context.Background(), meter.Request{TS: time.Now().UTC(), Stack: "dev", Backend: meter.BackendGPU,
		Status: 200, Duration: time.Second, FallbackRefused: openrouter.CauseNewAccount}); err != nil {
		t.Fatal(err)
	}
	_ = store.Close()
	contains(t, h.status(), "Spend:    OpenRouter: $0.00 this month (UTC) · credits: https://openrouter.ai/settings/credits",
		"2 refused by it (credits 1, new account 1)", "OpenRouter limits a new account for its first days", "OpenRouter's credits are used up: 1 request(s) today waited for the GPU instead", "add credits at")
}

// status shows every member of a Team-tier stack and what each has used today,
// so a teammate who stepped away is still visible.
func TestStatusShowsTheTeam(t *testing.T) {
	h := newHarness(t)
	h.load = gpuCatalog(t)
	writeConfig(t, h.home, `stacks:
  dev:
    model: qwen4-35b-team-1m
    mode: team
    team:
      user: u_alice
      username: alice
      context: 1048576
`)
	// Seed the team table: this machine and a teammate, with some usage today.
	store := team.NewDynamo(h.cloud.Clients().DynamoDB, awsx.TeamTableName("dev"))
	for _, m := range []team.Member{
		{UserID: "u_alice", Username: "alice", Context: team.Context1M},
		{UserID: "u_bob", Username: "bob", Context: team.Context512K},
	} {
		if _, err := store.Join(t.Context(), m, team.Capacity{Measured: false}); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.RecordUsage(t.Context(), "u_alice", 1000, 500); err != nil {
		t.Fatal(err)
	}
	if err := store.RecordUsage(t.Context(), "u_bob", 200, 100); err != nil {
		t.Fatal(err)
	}
	out := h.status()
	contains(t, out, "Team · 2 members, 2 active", "alice", "bob", "1M", "512K", "active", "u_alice", "u_bob")
	// The usage columns show what each has used today.
	contains(t, out, "1,000", "200")
}
