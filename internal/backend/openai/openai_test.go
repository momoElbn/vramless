package openai

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/momoElbn/vramless/internal/backend"
)

// fakeAPI answers like OpenRouter: a streamed chat with reasoning, a tool
// call and usage, or a whole JSON answer. It records what it was sent.
func fakeAPI(t *testing.T, got *map[string]any, auth *string) *httptest.Server {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*auth = r.Header.Get("Authorization")
		for _, h := range []string{"HTTP-Referer", "X-Title", "X-OpenRouter-Title"} {
			if r.Header.Get(h) != "" {
				t.Errorf("%s sent: Vramless never sends attribution headers", h)
			}
		}
		_ = json.NewDecoder(r.Body).Decode(got)
		if (*got)["stream"] == true {
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = io.WriteString(w, ": OPENROUTER PROCESSING\n\n"+
				`data: {"id":"g1","model":"moonshotai/kimi-k3.1-pro","provider":"Inferact","choices":[{"index":0,"delta":{"role":"assistant","content":"","reasoning":"Look at main.go.","reasoning_details":[{"type":"reasoning.text"}]}}]}`+"\n\n"+
				`data: {"id":"g1","model":"moonshotai/kimi-k3.1-pro","choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"call_1","type":"function","function":{"name":"read","arguments":"{\"path\":\"main.go\"}"}}]},"finish_reason":"tool_calls"}]}`+"\n\n"+
				`data: {"id":"g1","model":"moonshotai/kimi-k3.1-pro","choices":[],"usage":{"prompt_tokens":300,"completion_tokens":20,"total_tokens":320,"prompt_tokens_details":{"cached_tokens":200},"cost":0.0012}}`+"\n\n"+
				"data: [DONE]\n\n")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":"g2","model":"moonshotai/kimi-k3.1-pro","choices":[{"index":0,"message":{"role":"assistant","content":"OK","reasoning":null}}],"usage":{"prompt_tokens":5,"completion_tokens":1}}`)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func newTest(t *testing.T, srv *httptest.Server, openRouter bool) *Backend {
	pool := srv.Client().Transport.(*http.Transport).TLSClientConfig.RootCAs
	b, err := New(Config{BaseURL: srv.URL + "/api/v1", APIKey: "sk-or-v1-test", //nolint:gosec // G101: a made-up key for the fake
		Model: "moonshotai/kimi-k3.1-pro", OpenRouter: openRouter, RootCAs: pool})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func readAll(t *testing.T, st backend.Stream) string {
	t.Helper()
	var b strings.Builder
	for {
		part, err := st.Next()
		b.Write(part)
		if errors.Is(err, io.EOF) {
			return b.String()
		}
		if err != nil {
			t.Fatal(err)
		}
	}
}

func TestStreamedChatThroughOpenRouter(t *testing.T) {
	var sent map[string]any
	var auth string
	b := newTest(t, fakeAPI(t, &sent, &auth), true)
	body := `{"model":"vramless/qwen4-35b","stream":true,"stream_options":{"include_usage":true},"provider":{"zdr":false},"messages":[{"role":"user","content":"hi"}],"tools":[{"type":"function","function":{"name":"read"}}]}`
	st, err := b.Chat(context.Background(), &backend.Request{Path: backend.PathChatCompletions, Model: "vramless/qwen4-35b", Stream: true, Body: []byte(body)})
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	out := readAll(t, st)

	if auth != "Bearer sk-or-v1-test" {
		t.Errorf("Authorization %q: want the provider's key", auth)
	}
	if sent["model"] != "moonshotai/kimi-k3.1-pro" || sent["tools"] == nil {
		t.Errorf("sent model %v, tools %v: want the provider's name and the tools untouched", sent["model"], sent["tools"])
	}
	p, _ := sent["provider"].(map[string]any)
	if p["zdr"] != true || p["data_collection"] != "deny" || p["require_parameters"] != true {
		t.Errorf("provider = %v: want the zero-retention filter, whatever the client sent", sent["provider"])
	}
	for _, want := range []string{`"model":"vramless/qwen4-35b"`, `"reasoning_content":"Look at main.go."`, `"tool_calls"`, `"cached_tokens":200`, "data: [DONE]"} {
		if !strings.Contains(out, want) {
			t.Errorf("answer lacks %s:\n%s", want, out)
		}
	}
	for _, unwanted := range []string{"moonshotai/kimi-k3.1-pro", `"reasoning":`, "reasoning_details"} {
		if strings.Contains(out, unwanted) {
			t.Errorf("answer still has %s:\n%s", unwanted, out)
		}
	}
}

func TestWholeAnswerFromOwnAPI(t *testing.T) {
	var sent map[string]any
	var auth string
	b := newTest(t, fakeAPI(t, &sent, &auth), false)
	st, err := b.Chat(context.Background(), &backend.Request{Path: backend.PathChatCompletions, Model: "vramless/qwen4-35b",
		Body: []byte(`{"model":"vramless/qwen4-35b","messages":[{"role":"user","content":"hi"}]}`)})
	if err != nil {
		t.Fatal(err)
	}
	out := readAll(t, st)
	if _, ok := sent["provider"]; ok {
		t.Error("an own API got OpenRouter's provider filter")
	}
	if !strings.Contains(out, `"model":"vramless/qwen4-35b"`) || strings.Contains(out, `"reasoning"`) {
		t.Errorf("answer = %s", out)
	}
}

func TestErrorsAndConfig(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Retry-After", "7")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(w, `{"error":{"code":429,"message":"Rate limit reached: new accounts are limited"}}`)
	}))
	defer srv.Close()
	b := newTest(t, srv, true)
	_, err := b.Chat(context.Background(), &backend.Request{Path: backend.PathChatCompletions, Model: "m", Body: []byte(`{"model":"m"}`)})
	var he *backend.HTTPError
	if !errors.As(err, &he) || he.StatusCode != http.StatusTooManyRequests || he.RetryAfter != "7" || !strings.Contains(string(he.Body), "new accounts") {
		t.Fatalf("Chat = %v: want the 429 with its body and Retry-After", err)
	}
	for _, cfg := range []Config{
		{BaseURL: "http://api.example.com/v1", APIKey: "k", Model: "m"},
		{BaseURL: "https://api.example.com/v1", Model: "m"},
		{BaseURL: "https://api.example.com/v1", APIKey: "k"},
	} {
		if _, err := New(cfg); err == nil {
			t.Errorf("New(%+v) = nil error", cfg)
		}
	}
	if _, err := b.Chat(context.Background(), &backend.Request{Body: []byte(`[1]`)}); err == nil {
		t.Error("a body that isn't an object was sent")
	}
}

func TestProviderKeyRefusedIsA502(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"error":{"code":401,"message":"User not found."}}`)
	}))
	defer srv.Close()
	_, err := newTest(t, srv, true).Chat(context.Background(), &backend.Request{Path: backend.PathChatCompletions, Model: "m", Body: []byte(`{"model":"m"}`)})
	var he *backend.HTTPError
	if !errors.As(err, &he) || he.StatusCode != http.StatusBadGateway || !strings.Contains(string(he.Body), "vramless init") {
		t.Fatalf("Chat = %v: want a 502 naming the fix", err)
	}
}
