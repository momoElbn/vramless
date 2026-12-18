package e2e

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// localTimeout is how long one request to the real model may take: a tiny
// model on a CPU is slow. E2E_REQUEST_TIMEOUT overrides it (Go duration).
func localTimeout() time.Duration {
	if d, err := time.ParseDuration(os.Getenv("E2E_REQUEST_TIMEOUT")); err == nil {
		return d
	}
	return 5 * time.Minute
}

// TestLocalBackend runs the scenario against a real model. `make e2e-local`
// starts deploy/dev/docker-compose.yml and sets E2E_BACKEND_URL to it; any
// OpenAI-compatible server that answers to the model name dev-tiny works
// (docs/development.md, "Local end-to-end").
//
// E2E_TOOL_CHOICE is the request's tool_choice. The default, "required",
// makes vLLM force a tool call, which a 1.5B model can't be trusted to make
// on its own; the gateway passes the field through untouched either way.
func TestLocalBackend(t *testing.T) {
	url := os.Getenv("E2E_BACKEND_URL")
	if url == "" {
		t.Skip("E2E_BACKEND_URL is not set: run `make e2e-local` to test against a real model")
	}
	waitForBackend(t, url)
	choice := os.Getenv("E2E_TOOL_CHOICE")
	if choice == "" {
		choice = "required"
	}
	scenario(t, url, "dev-tiny", choice)
}

// waitForBackend waits until GET <url>/models answers (the first start
// downloads the weights). E2E_WAIT is how long to wait (default 20m).
func waitForBackend(t *testing.T, url string) {
	t.Helper()
	wait := 20 * time.Minute
	if d, err := time.ParseDuration(os.Getenv("E2E_WAIT")); err == nil {
		wait = d
	}
	deadline := time.Now().Add(wait)
	for {
		resp, err := get(context.Background(), url+"/models", os.Getenv("E2E_BACKEND_KEY"))
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("the backend at %s did not answer within %v (last error: %v)", url, wait, err)
		}
		time.Sleep(3 * time.Second)
	}
}

// TestCheckContext covers the backends checkContext meets: one with enough
// context, and one that doesn't say.
func TestCheckContext(t *testing.T) {
	config := filepath.Join(t.TempDir(), "opencode.json")
	const file = `{"provider":{"vramless":{"models":{"dev-tiny":{"limit":{"context":32768,"output":4096}}}}}}`
	if err := os.WriteFile(config, []byte(file), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{
		"enough":   `{"data":[{"id":"dev-tiny","max_model_len":32768}]}`,
		"unstated": `{"data":[{"id":"dev-tiny"}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				fmt.Fprint(w, body)
			}))
			defer backend.Close()
			checkContext(t, config, backend.URL+"/v1", "dev-tiny")
		})
	}
}

// TestStubBackend runs the scenario against a fake OpenAI server that
// answers with a tool call. It checks the binary, the config command, the key
// handling and that the gateway passes tools through, without a model.
func TestStubBackend(t *testing.T) {
	var seen struct {
		chat    int
		badBody []string
	}
	stub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+apiKey {
			http.Error(w, `{"error":{"message":"bad key","type":"invalid_request_error","code":"invalid_api_key"}}`, http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/v1/models":
			fmt.Fprint(w, `{"object":"list","data":[{"id":"dev-tiny","object":"model"}]}`)
		case "/v1/chat/completions":
			seen.chat++
			stubChat(t, w, r, &seen.badBody)
		default:
			http.NotFound(w, r)
		}
	}))
	defer stub.Close()

	scenario(t, stub.URL+"/v1", "dev-tiny", "auto")

	if seen.chat != 2 {
		t.Errorf("the backend saw %d chat requests, want 2 (the wrong-key request must not reach it)", seen.chat)
	}
	for _, b := range seen.badBody {
		t.Error(b)
	}
}

// stubChat answers a chat request with one tool call, and records anything
// the gateway changed in the request.
func stubChat(t *testing.T, w http.ResponseWriter, r *http.Request, bad *[]string) {
	t.Helper()
	body, _ := io.ReadAll(r.Body)
	var req struct {
		Model         string           `json:"model"`
		Stream        bool             `json:"stream"`
		Tools         []map[string]any `json:"tools"`
		ToolChoice    string           `json:"tool_choice"`
		StreamOptions struct {
			IncludeUsage bool `json:"include_usage"`
		} `json:"stream_options"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		*bad = append(*bad, "backend got a body that isn't JSON: "+string(body))
		http.Error(w, "bad body", http.StatusBadRequest)
		return
	}
	if req.Model != "dev-tiny" || len(req.Tools) != 1 || req.ToolChoice != "auto" {
		*bad = append(*bad, "the gateway changed the request: "+string(body))
	}
	if req.Stream && !req.StreamOptions.IncludeUsage {
		*bad = append(*bad, "a streamed request reached the backend without stream_options.include_usage")
	}

	const args = `{"path":"README.md"}`
	if !req.Stream {
		fmt.Fprintf(w, `{"id":"stub-1","object":"chat.completion","model":"dev-tiny","choices":[{"index":0,"finish_reason":"tool_calls","message":{"role":"assistant","content":null,"tool_calls":[{"id":"call_1","type":"function","function":{"name":%q,"arguments":%q}}]}}],"usage":{"prompt_tokens":40,"completion_tokens":12,"total_tokens":52}}`, toolName, args)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	// Like vLLM: id and name first, then the arguments in pieces.
	half := len(args) / 2
	events := []string{
		`{"id":"stub-1","object":"chat.completion.chunk","model":"dev-tiny","choices":[{"index":0,"delta":{"role":"assistant"},"finish_reason":null}]}`,
		fmt.Sprintf(`{"id":"stub-1","object":"chat.completion.chunk","model":"dev-tiny","choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"call_1","type":"function","function":{"name":%q,"arguments":""}}]},"finish_reason":null}]}`, toolName),
		fmt.Sprintf(`{"id":"stub-1","object":"chat.completion.chunk","model":"dev-tiny","choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"function":{"arguments":%q}}]},"finish_reason":null}]}`, args[:half]),
		fmt.Sprintf(`{"id":"stub-1","object":"chat.completion.chunk","model":"dev-tiny","choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"function":{"arguments":%q}}]},"finish_reason":null}]}`, args[half:]),
		`{"id":"stub-1","object":"chat.completion.chunk","model":"dev-tiny","choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}]}`,
		`{"id":"stub-1","object":"chat.completion.chunk","model":"dev-tiny","choices":[],"usage":{"prompt_tokens":40,"completion_tokens":12,"total_tokens":52}}`,
	}
	for _, e := range events {
		if _, err := fmt.Fprintf(w, "data: %s\n\n", e); err != nil {
			return
		}
		w.(http.Flusher).Flush()
	}
	_, _ = io.WriteString(w, "data: [DONE]\n\n")
}
