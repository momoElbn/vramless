// Package e2e runs the real vramless binary the way opencode meets it: the
// config comes from `vramless opencode configure`, requests go through
// `vramless serve` to an OpenAI-compatible backend, and a chat request with a
// tool definition must come back as a well-formed tool call.
//
// TestStubBackend runs everywhere with a fake backend. TestLocalBackend needs
// a real model and runs from `make e2e-local`.
package e2e

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

const apiKey = "e2e-test-key" //nolint:gosec // G101: a made-up key for a throwaway gateway

var (
	buildOnce sync.Once
	binDir    string
	binPath   string
	buildErr  error
)

func TestMain(m *testing.M) {
	code := m.Run()
	if binDir != "" {
		_ = os.RemoveAll(binDir)
	}
	os.Exit(code)
}

// binary builds cmd/vramless once and returns its path.
func binary(t *testing.T) string {
	t.Helper()
	buildOnce.Do(func() {
		if binDir, buildErr = os.MkdirTemp("", "vramless-e2e-"); buildErr != nil {
			return
		}
		binPath = filepath.Join(binDir, "vramless"+exeSuffix())
		cmd := exec.CommandContext(context.Background(), "go", "build", "-o", binPath, "./cmd/vramless")
		cmd.Dir = filepath.Join("..", "..")
		cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
		if out, err := cmd.CombinedOutput(); err != nil {
			buildErr = fmt.Errorf("go build: %w\n%s", err, out)
		}
	})
	if buildErr != nil {
		t.Fatal(buildErr)
	}
	return binPath
}

// syncBuffer is a bytes.Buffer that a process and a test can share.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// machine is a fresh home directory with the environment vramless reads.
type machine struct {
	home, xdg, emptyPath string
	port                 string
}

func newMachine(t *testing.T) *machine {
	t.Helper()
	ln, err := new(net.ListenConfig).Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	_, port, _ := net.SplitHostPort(ln.Addr().String())
	_ = ln.Close()

	m := &machine{home: t.TempDir(), xdg: t.TempDir(), emptyPath: t.TempDir(), port: port}
	cfgDir := filepath.Join(m.home, ".vramless")
	if err := os.MkdirAll(cfgDir, 0o700); err != nil {
		t.Fatal(err)
	}
	// dev-tiny: the catalog's CPU model, the one `make e2e-local` serves.
	cfg := fmt.Sprintf("stacks:\n  dev:\n    model: dev-tiny\n    gateway: { listen: \"127.0.0.1:%s\" }\n", port)
	if err := os.WriteFile(filepath.Join(cfgDir, "config.yaml"), []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	return m
}

// env is the environment of vramless processes. PATH holds no opencode, so
// the result doesn't depend on the opencode installed on this machine.
func (m *machine) env() []string {
	return []string{
		"HOME=" + m.home,
		"USERPROFILE=" + m.home,                 // where Windows looks for it
		"SystemRoot=" + os.Getenv("SystemRoot"), // Windows programs need it to use the network; empty elsewhere
		"XDG_CONFIG_HOME=" + m.xdg,
		"PATH=" + m.emptyPath,
		"VRAMLESS_API_KEY=" + apiKey,
	}
}

// configure runs `vramless opencode configure` and returns the config file it wrote.
func (m *machine) configure(t *testing.T) string {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), binary(t), "opencode", "configure") //nolint:gosec // G204: the binary this test just built
	cmd.Env = m.env()
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("vramless opencode configure: %v\n%s", err, out)
	}
	return filepath.Join(m.xdg, "opencode", "opencode.json")
}

// serve starts `vramless serve` against backendURL and waits until it is
// listening (/metrics needs no key). It is stopped (SIGINT, as Ctrl-C) when the test ends.
func (m *machine) serve(t *testing.T, backendURL string) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	cmd := exec.CommandContext(ctx, binary(t), "serve", "--backend-url", backendURL) //nolint:gosec // G204: the binary this test just built
	cmd.Env = m.env()
	stderr := &syncBuffer{}
	cmd.Stderr = stderr
	stopLikeCtrlC(cmd)
	cmd.WaitDelay = 10 * time.Second
	if err := cmd.Start(); err != nil {
		cancel()
		t.Fatal(err)
	}
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()
	t.Cleanup(func() {
		cancel()
		select {
		case err := <-exited:
			// Stopped by SIGINT, so Wait reports the cancelled context.
			if err != nil && !errors.Is(err, context.Canceled) {
				t.Errorf("vramless serve exited with: %v", err)
			}
		case <-time.After(15 * time.Second):
			t.Error("vramless serve did not stop")
		}
		if t.Failed() {
			t.Logf("gateway log:\n%s", stderr.String())
		}
	})

	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case err := <-exited:
			t.Fatalf("vramless serve exited early: %v\n%s", err, stderr.String())
		default:
		}
		if resp, err := get(context.Background(), "http://127.0.0.1:"+m.port+"/metrics", ""); err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("the gateway did not come up\n%s", stderr.String())
}

func get(ctx context.Context, url, key string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil) //nolint:gosec // G704: the URL is the test's own gateway or backend
	if err != nil {
		return nil, err
	}
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	return http.DefaultClient.Do(req) //nolint:gosec // G704: as above
}

// opencodeProvider is the part of the config file opencode reads.
type opencodeProvider struct {
	Options struct {
		BaseURL string `json:"baseURL"`
		APIKey  string `json:"apiKey"`
	} `json:"options"`
	Models map[string]json.RawMessage `json:"models"`
}

// connection reads the config file the way opencode does: the base URL as
// written, the key from the environment variable named by {env:NAME}.
func connection(t *testing.T, configPath string) (baseURL, key string) {
	t.Helper()
	data, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatal(err)
	}
	var cfg struct {
		Provider map[string]opencodeProvider `json:"provider"`
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		t.Fatalf("%s: %v", configPath, err)
	}
	p, ok := cfg.Provider["vramless"]
	if !ok {
		t.Fatalf("no vramless provider in %s", configPath)
	}
	ref := p.Options.APIKey
	if !strings.HasPrefix(ref, "{env:") || !strings.HasSuffix(ref, "}") {
		t.Fatalf("apiKey = %q, want an {env:NAME} reference", ref)
	}
	if name := strings.TrimSuffix(strings.TrimPrefix(ref, "{env:"), "}"); name != "VRAMLESS_API_KEY" {
		t.Fatalf("apiKey reads %s", name)
	}
	return p.Options.BaseURL, apiKey // the value the test set in VRAMLESS_API_KEY
}

// checkContext checks the token limits in the config file against the backend.
// opencode sizes its requests by them, so a server with less context than the
// file says refuses them, whatever the small requests below manage. A backend
// that reports no max_model_len (llama.cpp, Ollama) is taken at its word.
func checkContext(t *testing.T, configPath, backendURL, model string) {
	t.Helper()
	data, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatal(err)
	}
	var cfg struct {
		Provider map[string]struct {
			Models map[string]struct {
				Limit struct {
					Context int `json:"context"`
					Output  int `json:"output"`
				} `json:"limit"`
			} `json:"models"`
		} `json:"provider"`
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		t.Fatalf("%s: %v", configPath, err)
	}
	limit := cfg.Provider["vramless"].Models[model].Limit
	if limit.Output <= 0 || limit.Context <= limit.Output {
		t.Fatalf("limit = %+v, want an output limit below a context limit", limit)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	resp, err := get(ctx, backendURL+"/models", os.Getenv("E2E_BACKEND_KEY"))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var list struct {
		Data []struct {
			ID          string `json:"id"`
			MaxModelLen int    `json:"max_model_len"`
		} `json:"data"`
	}
	if resp.StatusCode != http.StatusOK || json.NewDecoder(resp.Body).Decode(&list) != nil {
		return
	}
	for _, m := range list.Data {
		if m.ID == model && m.MaxModelLen > 0 && m.MaxModelLen < limit.Context {
			t.Errorf("the backend serves %d tokens of context, the config tells opencode %d", m.MaxModelLen, limit.Context)
		}
	}
}

// toolName and the schema below are what an agent such as opencode sends.
const toolName = "read_file"

func chatBody(model, toolChoice string, stream bool) []byte {
	body := map[string]any{
		"model": model,
		"messages": []map[string]any{
			{"role": "system", "content": "You are a coding agent. Use the tools to look at the project."},
			{"role": "user", "content": "Read the file README.md."},
		},
		"tools": []map[string]any{{
			"type": "function",
			"function": map[string]any{
				"name":        toolName,
				"description": "Read a file from the project",
				"parameters": map[string]any{
					"type":       "object",
					"properties": map[string]any{"path": map[string]any{"type": "string", "description": "File path relative to the project root"}},
					"required":   []string{"path"},
				},
			},
		}},
		"tool_choice": toolChoice,
		"temperature": 0,
		"max_tokens":  256,
		"stream":      stream,
	}
	out, err := json.Marshal(body)
	if err != nil {
		panic(err)
	}
	return out
}

func post(ctx context.Context, url, key string, body []byte) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	return http.DefaultClient.Do(req)
}

// toolCall is a tool call as the client assembles it.
type toolCall struct {
	ID, Type, Name, Arguments string
}

// checkToolCalls fails the test unless calls hold one well-formed call of
// the tool: an ID, type "function", the tool's name, and arguments that are a
// JSON object with the required string "path".
func checkToolCalls(t *testing.T, calls []toolCall) {
	t.Helper()
	if len(calls) == 0 {
		t.Fatal("the answer has no tool call")
	}
	c := calls[0]
	if c.ID == "" {
		t.Error("tool call has no id")
	}
	if c.Type != "function" {
		t.Errorf("tool call type = %q, want function", c.Type)
	}
	if c.Name != toolName {
		t.Errorf("tool call name = %q, want %q", c.Name, toolName)
	}
	var args map[string]any
	if err := json.Unmarshal([]byte(c.Arguments), &args); err != nil {
		t.Fatalf("tool call arguments %q are not a JSON object: %v", c.Arguments, err)
	}
	if path, ok := args["path"].(string); !ok || path == "" {
		t.Errorf("tool call arguments %q lack a string path", c.Arguments)
	}
}

// checkHeaders checks what the gateway adds to every completion.
func checkHeaders(t *testing.T, resp *http.Response) {
	t.Helper()
	if got := resp.Header.Get("X-Vramless-Backend"); got != "gpu" {
		t.Errorf("X-Vramless-Backend = %q, want gpu", got)
	}
	if resp.Header.Get("X-Vramless-Session") == "" {
		t.Error("no X-Vramless-Session header")
	}
}

// chatToolCall sends a chat request with a tool and returns the tool calls in
// the answer, streamed or not.
func chatToolCall(t *testing.T, baseURL, key, model, toolChoice string, stream bool) []toolCall {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), localTimeout())
	defer cancel()
	resp, err := post(ctx, baseURL+"/chat/completions", key, chatBody(model, toolChoice, stream))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("status %d: %s", resp.StatusCode, body)
	}
	checkHeaders(t, resp)
	if stream {
		return readStreamedToolCalls(t, resp.Body)
	}
	var out struct {
		Choices []struct {
			Message struct {
				ToolCalls []struct {
					ID       string `json:"id"`
					Type     string `json:"type"`
					Function struct {
						Name      string `json:"name"`
						Arguments string `json:"arguments"`
					} `json:"function"`
				} `json:"tool_calls"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatalf("decode answer: %v", err)
	}
	if len(out.Choices) == 0 {
		t.Fatal("the answer has no choices")
	}
	var calls []toolCall
	for _, c := range out.Choices[0].Message.ToolCalls {
		calls = append(calls, toolCall{c.ID, c.Type, c.Function.Name, c.Function.Arguments})
	}
	return calls
}

// readStreamedToolCalls assembles tool calls from SSE chunks, the way a
// client does: fragments of one call share an index, the id and name come in
// the first, the arguments in pieces. The stream must end with [DONE].
func readStreamedToolCalls(t *testing.T, body io.Reader) []toolCall {
	t.Helper()
	byIndex := map[int]*toolCall{}
	var order []int
	done := false
	sc := bufio.NewScanner(body)
	sc.Buffer(make([]byte, 0, 64<<10), 4<<20)
	for sc.Scan() {
		line := sc.Text()
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "[DONE]" {
			done = true
			break
		}
		var chunk struct {
			Error   json.RawMessage `json:"error"`
			Choices []struct {
				Delta struct {
					ToolCalls []struct {
						Index    int    `json:"index"`
						ID       string `json:"id"`
						Type     string `json:"type"`
						Function struct {
							Name      string `json:"name"`
							Arguments string `json:"arguments"`
						} `json:"function"`
					} `json:"tool_calls"`
				} `json:"delta"`
			} `json:"choices"`
		}
		if err := json.Unmarshal([]byte(data), &chunk); err != nil {
			t.Fatalf("bad chunk %q: %v", data, err)
		}
		if len(chunk.Error) > 0 {
			t.Fatalf("error event in the stream: %s", chunk.Error)
		}
		for _, ch := range chunk.Choices {
			for _, d := range ch.Delta.ToolCalls {
				c := byIndex[d.Index]
				if c == nil {
					c = &toolCall{}
					byIndex[d.Index] = c
					order = append(order, d.Index)
				}
				if d.ID != "" {
					c.ID = d.ID
				}
				if d.Type != "" {
					c.Type = d.Type
				}
				c.Name += d.Function.Name
				c.Arguments += d.Function.Arguments
			}
		}
	}
	if err := sc.Err(); err != nil {
		t.Fatalf("read stream: %v", err)
	}
	if !done {
		t.Fatal("the stream ended without [DONE]")
	}
	calls := make([]toolCall, 0, len(order))
	for _, i := range order {
		calls = append(calls, *byIndex[i])
	}
	return calls
}

// scenario is the whole check, against a backend at backendURL (ending in /v1).
func scenario(t *testing.T, backendURL, model, toolChoice string) {
	t.Helper()
	m := newMachine(t)
	configPath := m.configure(t)
	m.serve(t, backendURL)
	baseURL, key := connection(t, configPath)

	// The config points at the gateway that is running.
	if want := "http://127.0.0.1:" + m.port + "/v1"; baseURL != want {
		t.Fatalf("the opencode config says %s, the gateway listens on %s", baseURL, want)
	}
	checkContext(t, configPath, backendURL, model)

	t.Run("wrong key is refused", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		resp, err := post(ctx, baseURL+"/chat/completions", "wrong", chatBody(model, toolChoice, false))
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusUnauthorized {
			t.Errorf("status = %d, want 401", resp.StatusCode)
		}
	})
	t.Run("models lists the stack's model", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		resp, err := get(ctx, baseURL+"/models", key)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"`+model+`"`) {
			t.Errorf("GET /v1/models = %d %s", resp.StatusCode, body)
		}
	})
	t.Run("tool call, not streamed", func(t *testing.T) {
		checkToolCalls(t, chatToolCall(t, baseURL, key, model, toolChoice, false))
	})
	t.Run("tool call, streamed", func(t *testing.T) {
		checkToolCalls(t, chatToolCall(t, baseURL, key, model, toolChoice, true))
	})
}

// exeSuffix is ".exe" on Windows, where a program without it can't be started.
func exeSuffix() string {
	if runtime.GOOS == "windows" {
		return ".exe"
	}
	return ""
}
