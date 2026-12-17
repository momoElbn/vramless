package main

import (
	"context"
	"errors"
	"net"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/momoElbn/vramless/internal/awsx"
	"github.com/momoElbn/vramless/internal/meter"
)

// serveStack starts `serve` for the stack's own GPU and returns the gateway's
// address and a function that stops it and returns its log.
func serveStack(t *testing.T, h *harness) (string, func() string) {
	t.Helper()
	addrs := make(chan string, 1)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	var log string
	go func() {
		cmd := newServeCmd(h.load, localListen(addrs), h.env)
		var out strings.Builder
		cmd.SetOut(&out)
		cmd.SetErr(&out)
		cmd.SetArgs([]string{})
		err := cmd.ExecuteContext(ctx)
		log = out.String()
		done <- err
	}()
	stop := func() string {
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("serve: %v", err)
			}
		case <-time.After(10 * time.Second):
			t.Fatal("serve didn't stop")
		}
		return log
	}
	select {
	case addr := <-addrs:
		return addr, stop
	case err := <-done:
		cancel()
		t.Fatalf("serve exited early: %v\n%s", err, log)
		return "", nil
	}
}

// The user service can't inherit the shell's environment.
func TestServeTakesTheKeyFromSSM(t *testing.T) {
	h := newHarness(t)
	writeConfig(t, h.home, "stacks: {dev: {model: dev-tiny}}\n")
	h.cloud.Deploy("dev", []string{"c7i.xlarge"}, "1")
	const key = "the-key-in-ssm"
	h.cloud.Update(func() {
		h.cloud.Params[awsx.APIKeyParam("dev")] = key
		h.cloud.ParamTypes[awsx.APIKeyParam("dev")] = "SecureString"
		h.cloud.Groups[awsx.GroupName("dev")].Desired = 0
	})
	if err := awsx.SetDesired(t.Context(), h.cloud, awsx.GroupName("dev"), 1); err != nil {
		t.Fatal(err)
	}

	addr, stop := serveStack(t, h)
	base := "http://" + addr + "/v1"
	body := fetch(t, key, http.MethodPost, base+"/chat/completions", `{"model":"dev-tiny"}`)
	if body != `{"from":"the GPU"}` {
		t.Errorf("answer = %s", body)
	}
	if body := fetch(t, "other", http.MethodGet, base+"/models", ""); !strings.Contains(body, "invalid_api_key") {
		t.Errorf("another key: %s", body)
	}
	if body := fetch(t, "", http.MethodGet, "http://"+addr+"/healthz", ""); !strings.Contains(body, `"stack":"dev"`) {
		t.Errorf("healthz: %s", body)
	}
	// The gateway keeps the security group on this machine's address.
	wait(t, "the /32 rule", func() bool { return slices.Equal(h.cloud.CIDRs(), []string{testIP + "/32"}) })

	// The instance goes: its uptime row ends.
	if err := awsx.SetDesired(t.Context(), h.cloud, awsx.GroupName("dev"), 0); err != nil {
		t.Fatal(err)
	}
	usage := filepath.Join(h.home, ".vramless", "usage.db")
	wait(t, "the uptime row to end", func() bool {
		store, err := meter.OpenSQLite(usage)
		if err != nil {
			t.Fatal(err)
		}
		defer store.Close()
		ups, err := store.Uptimes(t.Context(), meter.Filter{Stack: "dev"})
		if err != nil {
			t.Fatal(err)
		}
		return len(ups) == 1 && !ups[0].End.IsZero() && ups[0].Type == "c7i.xlarge"
	})

	log := stop()
	if strings.Contains(log, key) {
		t.Errorf("the API key is in the log:\n%s", log)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if !slices.Equal(h.agentSeen, []string{"Bearer " + key}) {
		t.Errorf("the agent saw %q", h.agentSeen)
	}
}

// A request while the GPU is off wakes it.
func TestServeWakesTheGPU(t *testing.T) {
	h := newHarness(t)
	writeConfig(t, h.home, "stacks: {dev: {model: dev-tiny, cold_policy: wait, fallback: off}}\n")
	h.cloud.Deploy("dev", []string{"c7i.xlarge"}, "1")
	h.cloud.Update(func() { h.cloud.Params[awsx.APIKeyParam("dev")] = "k" })

	addr, stop := serveStack(t, h)
	defer stop()
	body := fetch(t, "k", http.MethodPost, "http://"+addr+"/v1/chat/completions", `{"model":"dev-tiny"}`)
	if body != `{"from":"the GPU"}` || h.group().Desired != 1 {
		t.Errorf("answer = %s, desired = %d", body, h.group().Desired)
	}
}

// Hybrid mode (Phase 10B): the hybrid model answers from Bedrock while the
// GPU stays off, and is listed next to the GPU's model.
func TestServeHybrid(t *testing.T) {
	h := newHarness(t)
	writeConfig(t, h.home, "stacks: {dev: {model: dev-tiny, cold_policy: wait, fallback: \"off\", hybrid: ergo}}\n")
	h.cloud.Deploy("dev", []string{"c7i.xlarge"}, "1")
	h.cloud.Update(func() {
		h.cloud.Params[awsx.APIKeyParam("dev")] = "k"
		h.cloud.Groups[awsx.GroupName("dev")].Desired = 0
	})

	addr, stop := serveStack(t, h)
	base := "http://" + addr + "/v1"
	if body := fetch(t, "k", http.MethodGet, base+"/models", ""); !strings.Contains(body, `"vramless/ergo"`) || !strings.Contains(body, `"dev-tiny"`) {
		t.Errorf("models: %s", body)
	}
	body := fetch(t, "k", http.MethodPost, base+"/chat/completions", `{"model":"vramless/ergo","max_tokens":20,"messages":[{"role":"user","content":"plan"}]}`)
	if !strings.Contains(body, `"chat.completion"`) || h.group().Desired != 0 {
		t.Errorf("answer = %s, desired = %d", body, h.group().Desired)
	}
	if h.cloud.BedrockAnswers != 1 {
		t.Errorf("Bedrock answered %d times, want once", h.cloud.BedrockAnswers)
	}
	log := stop()
	if !strings.Contains(log, `"msg":"hybrid"`) || !strings.Contains(log, `"region":"us-east-1"`) {
		t.Errorf("the log doesn't say the hybrid model is called in us-east-1 (Ergo's call_in):\n%s", log)
	}

	// An unknown hybrid model is refused before serving.
	writeConfig(t, h.home, "stacks: {dev: {model: dev-tiny, hybrid: no-such-model}}\n")
	if _, err := h.run(newServeCmd(h.load, localListen(make(chan string, 1)), h.env), ""); err == nil || !strings.Contains(err.Error(), `hybrid "no-such-model"`) {
		t.Errorf("serve with an unknown hybrid = %v", err)
	}
}

func TestServeStackNotDeployed(t *testing.T) {
	h := newHarness(t)
	never := func(context.Context, string, string) (net.Listener, error) {
		t.Error("listen called")
		return nil, errors.New("unexpected")
	}
	_, err := h.run(newServeCmd(h.load, never, h.env), "")
	if err == nil || !strings.Contains(err.Error(), "vramless up") {
		t.Errorf("serve = %v", err)
	}
}

func wait(t *testing.T, what string, done func() bool) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); !done(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("still waiting for %s", what)
		}
	}
}

// Phase 10D: a stack with gpu off serves its frontier model alone. There is
// no group in the account, nothing is woken, and the model is the only one
// listed.
func TestServeFrontierOnly(t *testing.T) {
	h := newHarness(t)
	writeConfig(t, h.home, "stacks: {dev: {gpu: \"off\", fallback: ergo}}\n")
	h.cloud.Update(func() { h.cloud.Params[awsx.APIKeyParam("dev")] = "k" })

	addr, stop := serveStack(t, h)
	base := "http://" + addr + "/v1"
	models := fetch(t, "k", http.MethodGet, base+"/models", "")
	if !strings.Contains(models, `"vramless/ergo"`) || strings.Contains(models, "dev-tiny") || strings.Contains(models, "qwen4") {
		t.Errorf("models: %s", models)
	}
	body := fetch(t, "k", http.MethodPost, base+"/chat/completions", `{"model":"vramless/ergo","max_tokens":20,"messages":[{"role":"user","content":"hi"}]}`)
	if !strings.Contains(body, `"chat.completion"`) {
		t.Errorf("answer = %s", body)
	}
	if h.cloud.BedrockAnswers != 1 {
		t.Errorf("Bedrock answered %d times, want once", h.cloud.BedrockAnswers)
	}
	for _, call := range h.cloud.Calls() {
		if strings.Contains(call, "SetDesiredCapacity") || strings.Contains(call, "DescribeAutoScalingGroups") || strings.Contains(call, "RunInstances") {
			t.Errorf("a frontier-only stack called %s", call)
		}
	}
	log := stop()
	if !strings.Contains(log, "no GPU") {
		t.Errorf("the log doesn't say there is no GPU:\n%s", log)
	}
}
