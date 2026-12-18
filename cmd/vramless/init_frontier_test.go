package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/momoElbn/vramless/internal/awsx"
	"github.com/momoElbn/vramless/internal/openrouter"
)

// fakeOpenRouter accepts any code with a PKCE verifier, and knows one key.
type fakeOpenRouter struct {
	mu        sync.Mutex
	exchanges int
	srv       *httptest.Server
}

const testORKey = "sk-or-v1-from-the-browser"

func newFakeOpenRouter(t *testing.T) *fakeOpenRouter {
	f := &fakeOpenRouter{}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/v1/auth/keys", func(w http.ResponseWriter, r *http.Request) {
		var in map[string]string
		_ = json.NewDecoder(r.Body).Decode(&in)
		f.mu.Lock()
		f.exchanges++
		f.mu.Unlock()
		if in["code"] != "the-code" || len(in["code_verifier"]) < 43 {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		_, _ = io.WriteString(w, `{"key":"`+testORKey+`"}`)
	})
	mux.HandleFunc("GET /api/v1/key", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+testORKey {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = io.WriteString(w, `{"data":{"label":"vramless-dev","limit":null,"limit_remaining":null,"usage":0,"usage_monthly":0,"is_free_tier":true}}`)
	})
	// Made-up prices, not OpenRouter's: per token, two providers for Kimi
	// K3.1 (the median is between them), one each for the others.
	mux.HandleFunc("GET /api/v1/endpoints/zdr", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"data":[
		 {"model_id":"moonshotai/kimi-k3.1-pro","service_tier":null,"status":0,"pricing":{"prompt":"0.000001","completion":"0.000004"},"supported_parameters":["tools"]},
		 {"model_id":"moonshotai/kimi-k3.1-pro","service_tier":null,"status":0,"pricing":{"prompt":"0.000003","completion":"0.000006"},"supported_parameters":["tools"]},
		 {"model_id":"amazon/ergo-1.0","service_tier":null,"status":0,"pricing":{"prompt":"0.0000009","completion":"0.0000028"},"supported_parameters":["tools"]},
		 {"model_id":"z-ai/glm-5.4","service_tier":null,"status":0,"pricing":{"prompt":"0.0000006","completion":"0.0000022"},"supported_parameters":["tools"]},
		 {"model_id":"openai/gpt-6-luna","service_tier":null,"status":0,"pricing":{"prompt":"0.0000001","completion":"0.0000004"},"supported_parameters":["tools"]},
		 {"model_id":"x-ai/grok-4.7","service_tier":null,"status":0,"pricing":{"prompt":"0.000002","completion":"0.00001"},"supported_parameters":["tools"]}
		]}`)
	})
	f.srv = httptest.NewServer(mux)
	t.Cleanup(f.srv.Close)
	return f
}

func TestInitConnectsOpenRouterByPastingTheCode(t *testing.T) {
	h := newHarness(t)
	h.env.terminal = func(io.Reader) bool { return true }
	or := newFakeOpenRouter(t)
	h.env.frontier.openRouter = openrouter.Client{Site: or.srv.URL}
	// Fallback and hybrid, OpenRouter, the pasted code, the fallback (the
	// default), the hybrid (2: the second model), the idle timeout.
	out, err := h.init("2\n2\nthe-code\n\n2\n15m\n")
	if err != nil {
		t.Fatalf("init: %v\n%s", err, out)
	}
	contains(t, out, "Where should frontier models run?", "1. Bedrock (recommended)", "2. OpenRouter", "3. Your own API",
		"Open this page in a browser, authorize Vramless, and paste the code it shows:", or.srv.URL+"/auth?",
		"code_challenge_method=S256", "ZDR endpoints only", "OpenRouter connected: key \"vramless-dev\"",
		"The account has never bought credits", "Which frontier model answers while the GPU is off?", "1. Amazon Ergo 1.0 (ergo, the default, open weights)",
		"Which frontier model plans in hybrid mode?", "Hybrid: opencode's plan agent answers from kimi-k3.1 through OpenRouter", "frontier models through OpenRouter")
	if got := h.cloud.Params[awsx.OpenRouterKeyParam("dev")]; got != testORKey {
		t.Errorf("SSM has %q, want the new key", got)
	}
	cfg := h.configFile()
	contains(t, cfg, "fallback: ergo", "provider: openrouter", "hybrid: ")
	if strings.Contains(cfg, "sk-or") || strings.Contains(out, testORKey) {
		t.Error("the key is in the config or the output")
	}
	if h.cloud.BedrockAnswers != 0 {
		t.Error("init called Bedrock for OpenRouter")
	}

	// Run again: the stored key is kept, without a new exchange.
	out, err = h.init("1\n2\n\n1\n15m\n") // fallback, OpenRouter, keep, Ergo, timeout
	if err != nil {
		t.Fatalf("init again: %v\n%s", err, out)
	}
	contains(t, out, "OpenRouter is connected", "Keep this OpenRouter connection? [Y/n]")
	if or.exchanges != 1 {
		t.Errorf("%d exchanges, want 1", or.exchanges)
	}
	contains(t, h.configFile(), `hybrid: "off"`)
}

func TestInitOpenRouterWithoutATerminal(t *testing.T) {
	or := newFakeOpenRouter(t)

	// --yes, nothing stored: frontier models go off, with the way back.
	h := newHarness(t)
	h.env.frontier.openRouter = openrouter.Client{Site: or.srv.URL}
	out, err := h.init("", "--yes", "--provider", "openrouter")
	if err != nil {
		t.Fatalf("init: %v\n%s", err, out)
	}
	contains(t, out, "OpenRouter isn't connected, so frontier models are off for now.")
	contains(t, h.configFile(), `fallback: "off"`)

	// Asked for by name: an error.
	if out, err := h.init("", "--yes", "--provider", "openrouter", "--fallback", "kimi-k3.1"); err == nil || !strings.Contains(err.Error(), "--key-stdin") {
		t.Errorf("init --fallback kimi-k3.1 = %v\n%s", err, out)
	}

	// --key-stdin: checked, stored.
	out, err = h.init(testORKey+"\n", "--yes", "--provider", "openrouter", "--fallback", "kimi-k3.1", "--key-stdin")
	if err != nil {
		t.Fatalf("init --key-stdin: %v\n%s", err, out)
	}
	contains(t, h.configFile(), "fallback: kimi-k3.1", "provider: openrouter")
	if h.cloud.Params[awsx.OpenRouterKeyParam("dev")] != testORKey {
		t.Error("the key wasn't stored")
	}
	// A wrong key isn't stored.
	if _, err := h.init("sk-wrong\n", "--yes", "--provider", "openrouter", "--fallback", "kimi-k3.1", "--key-stdin"); err == nil {
		t.Error("a key OpenRouter refuses was accepted")
	}
}

func TestInitWithYourOwnAPI(t *testing.T) {
	api := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" || r.Header.Get("Authorization") != "Bearer sk-mine" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = io.WriteString(w, `{"data":[{"id":"qwen4-max"},{"id":"other"}]}`)
	}))
	defer api.Close()

	h := newHarness(t)
	h.env.terminal = func(io.Reader) bool { return true }
	h.env.frontier.apiHTTP = api.Client()
	// Fallback, own API, name, URL, model, location, key, idle timeout.
	out, err := h.init("1\n3\nmy-qwen\n" + api.URL + "/v1/\nqwen4-max\nSingapore\nsk-mine\n15m\n")
	if err != nil {
		t.Fatalf("init: %v\n%s", err, out)
	}
	contains(t, out, "Its API key (not shown as you type)", "API my-qwen answered, and lists qwen4-max", "frontier models through your API my-qwen")
	contains(t, h.configFile(), "fallback: my-qwen", "apis:", "my-qwen:", "base_url: "+api.URL+"/v1", "model: qwen4-max", "location: Singapore")
	if h.cloud.Params[awsx.ProviderAPIKeyParam("dev", "my-qwen")] != "sk-mine" || strings.Contains(h.configFile(), "sk-mine") {
		t.Error("the key isn't in SSM only")
	}

	// Without a terminal, by flags, with a key that's refused.
	h2 := newHarness(t)
	h2.env.frontier.apiHTTP = api.Client()
	_, err = h2.init("sk-wrong\n", "--yes", "--provider", "api", "--api-name", "mine", "--api-url", api.URL+"/v1",
		"--api-model", "qwen4-max", "--api-location", "Singapore", "--fallback", "mine", "--key-stdin")
	if err == nil || !strings.Contains(err.Error(), "refused the key") {
		t.Errorf("a refused key: %v", err)
	}
	// A catalog model's name can't name an API.
	_, err = h2.init("sk-mine\n", "--yes", "--provider", "api", "--api-name", "ergo", "--api-url", api.URL+"/v1",
		"--api-model", "m", "--api-location", "x", "--fallback", "ergo", "--key-stdin")
	if err == nil || !strings.Contains(err.Error(), "catalog model's") {
		t.Errorf("an API named ergo: %v", err)
	}
	// Plain HTTP is refused before anything is sent.
	_, err = h2.init("sk-mine\n", "--yes", "--provider", "api", "--api-name", "mine", "--api-url", "http://example.com/v1",
		"--api-model", "m", "--api-location", "x", "--fallback", "mine", "--key-stdin")
	if err == nil || !strings.Contains(err.Error(), "https") {
		t.Errorf("plain http: %v", err)
	}
}

func TestSystemBrowser(t *testing.T) {
	env := func(kv ...string) func(string) string {
		m := map[string]string{}
		for i := 0; i+1 < len(kv); i += 2 {
			m[kv[i]] = kv[i+1]
		}
		return func(k string) string { return m[k] }
	}
	if systemBrowser("darwin", env()) == nil {
		t.Error("macOS has a browser")
	}
	if systemBrowser("darwin", env("SSH_CONNECTION", "1.2.3.4 5 6.7.8.9 22")) != nil {
		t.Error("an SSH session opened a browser")
	}
	if systemBrowser("linux", env()) != nil || systemBrowser("linux", env("DISPLAY", ":0")) == nil {
		t.Error("Linux needs a display")
	}
	if systemBrowser("windows", env()) == nil {
		t.Error("Windows has a browser to open")
	}
	if systemBrowser("windows", env("SSH_CONNECTION", "1.2.3.4 5 6.7.8.9 22")) != nil {
		t.Error("an SSH session to Windows opened a browser")
	}
	if systemBrowser("freebsd", env()) != nil {
		t.Error("a system with no known opener opened a browser")
	}
}
