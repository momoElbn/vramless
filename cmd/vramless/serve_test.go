package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/momoElbn/vramless/internal/catalog"
	"github.com/momoElbn/vramless/internal/meter"
	"github.com/momoElbn/vramless/models"
)

// testKey is the API key isolate sets.
const testKey = "test-key"

// isolate points the config at an empty home directory, clears the
// environment variables serve reads and sets the API key to testKey.
func isolate(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home) // Windows
	t.Setenv("VRAMLESS_STACK", "")
	t.Setenv("VRAMLESS_REGION", "")
	t.Setenv(envAPIKey, testKey)
	return home
}

func writeConfig(t *testing.T, home, yaml string) {
	t.Helper()
	dir := filepath.Join(home, ".vramless")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "config.yaml"), []byte(yaml), 0o600); err != nil {
		t.Fatal(err)
	}
}

// localListen ignores the configured address and listens on a free port,
// which it sends on addrs.
func localListen(addrs chan<- string) listenFunc {
	return func(ctx context.Context, network, _ string) (net.Listener, error) {
		ln, err := new(net.ListenConfig).Listen(ctx, network, "127.0.0.1:0")
		if err == nil {
			addrs <- ln.Addr().String()
		}
		return ln, err
	}
}

// fetch makes a request with the given API key (none when empty) and
// returns the response body, read and closed.
func fetch(t *testing.T, key, method, url, body string) string {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, url, err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("%s %s: %v", method, url, err)
	}
	return string(b)
}

func runServe(t *testing.T, ctx context.Context, listen listenFunc, args ...string) (string, error) {
	t.Helper()
	cmd := newServeCmd(models.Load, listen, offlineEnv())
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs(append([]string{}, args...)) // never nil: cobra would read os.Args
	err := cmd.ExecuteContext(ctx)
	return out.String(), err
}

func TestServeForwardsToBackend(t *testing.T) {
	home := isolate(t)
	var calls atomic.Int32
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if got := r.Header.Get("Authorization"); got != "Bearer test-key" {
			t.Errorf("backend got Authorization %q", got)
		}
		if r.URL.Path != "/v1/chat/completions" {
			t.Errorf("backend got path %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: {\"choices\":[]}\n\ndata: [DONE]\n\n")
	}))
	defer up.Close()

	addrs := make(chan string, 1)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	var log string
	go func() {
		out, err := runServe(t, ctx, localListen(addrs), "--backend-url", up.URL+"/v1")
		log = out
		done <- err
	}()
	var addr string
	select {
	case addr = <-addrs:
	case err := <-done:
		t.Fatalf("serve exited early: %v\n%s", err, log)
	}
	base := "http://" + addr + "/v1"

	if body := fetch(t, testKey, http.MethodGet, base+"/models", ""); !strings.Contains(body, `"id":"vramless/qwen4-35b"`) {
		t.Errorf("GET /v1/models = %s, want the default stack's model", body)
	}
	// The served name and the catalog ID both reach the backend.
	for _, model := range []string{"vramless/qwen4-35b", "qwen4-35b-team-1m"} {
		body := fetch(t, testKey, http.MethodPost, base+"/chat/completions", `{"model":"`+model+`","stream":true}`)
		if body != "data: {\"choices\":[]}\n\ndata: [DONE]\n\n" {
			t.Errorf("%s: stream = %q", model, body)
		}
	}
	// Without the key, or with another one, nothing reaches the backend.
	for _, key := range []string{"", "wrong"} {
		if body := fetch(t, key, http.MethodPost, base+"/chat/completions", `{"model":"qwen4-35b"}`); !strings.Contains(body, "invalid_api_key") {
			t.Errorf("key %q: %s, want a 401 error", key, body)
		}
	}
	if n := calls.Load(); n != 2 {
		t.Errorf("the backend got %d requests, want 2: requests without the key must not reach it", n)
	}
	// Prometheus scrapes without the key.
	if m := fetch(t, "", http.MethodGet, "http://"+addr+"/metrics", ""); !strings.Contains(m, `vramless_requests_total{backend="gpu",model="vramless/qwen4-35b",status="200"} 1`) {
		t.Errorf("GET /metrics lacks the request count:\n%s", m)
	}

	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("serve after Ctrl-C: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("serve didn't stop after its context ended")
	}
	// Logs are JSON lines.
	for _, want := range []string{`"msg":"gateway listening"`, `"stack":"dev"`, `"msg":"gateway stopping"`, `"status":200`} {
		if !strings.Contains(log, want) {
			t.Errorf("serve log lacks %s:\n%s", want, log)
		}
	}

	// The two answered requests are in the usage database; the two refused
	// for their key are not.
	store, err := meter.OpenSQLite(filepath.Join(home, ".vramless", "usage.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	rows, err := store.Requests(t.Context(), meter.Filter{})
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 || rows[0].Stack != "dev" || rows[0].Backend != "gpu" || rows[0].Status != http.StatusOK {
		t.Errorf("usage rows = %+v, want 2 answered requests on the GPU", rows)
	}
	if strings.Contains(log, "test-key") {
		t.Errorf("the API key is in the log:\n%s", log)
	}
}

func TestServeErrors(t *testing.T) {
	never := func(context.Context, string, string) (net.Listener, error) {
		t.Error("listen called")
		return nil, errors.New("unexpected")
	}
	tests := []struct {
		name   string
		config string
		args   []string
		listen listenFunc
		want   string
	}{
		{"no AWS for the stack's GPU", "", nil, never, "no AWS in this test"},
		{"pin without a URL", "", []string{"--backend-cert-sha256", strings.Repeat("a", 64)}, never, "--backend-url"},
		{"bad backend URL", "", []string{"--backend-url", "ftp://x/v1"}, never, "http://"},
		{"pin over http", "", []string{"--backend-url", "http://127.0.0.1:1/v1", "--backend-cert-sha256", strings.Repeat("a", 64)}, never, "https://"},
		{"bad pin", "", []string{"--backend-url", "https://127.0.0.1:1/v1", "--backend-cert-sha256", "abc"}, never, "hex"},
		{"bad config", "stacks: {dev: {bogus: 1}}\n", []string{"--backend-url", "http://127.0.0.1:1/v1"}, never, "bogus"},
		{"bad OTLP endpoint", "stacks: {dev: {telemetry: {otlp_endpoint: \"localhost:4318\"}}}\n", []string{"--backend-url", "http://127.0.0.1:1/v1"}, never, "otlp_endpoint"},
		{"model not in catalog", "stacks: {dev: {model: nope}}\n", []string{"--backend-url", "http://127.0.0.1:1/v1"}, never, `"nope" is not in the catalog`},
		{
			"listen fails", "", []string{"--backend-url", "http://127.0.0.1:1/v1"},
			func(context.Context, string, string) (net.Listener, error) {
				return nil, errors.New("address already in use")
			},
			"address already in use",
		},
		{"extra argument", "", []string{"--backend-url", "http://127.0.0.1:1/v1", "extra"}, never, "unknown command"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			home := isolate(t)
			if tt.config != "" {
				writeConfig(t, home, tt.config)
			}
			_, err := runServe(t, context.Background(), tt.listen, tt.args...)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("serve %v = %v, want an error containing %q", tt.args, err, tt.want)
			}
		})
	}
}

func TestServeNeedsAPIKey(t *testing.T) {
	isolate(t)
	t.Setenv(envAPIKey, "")
	never := func(context.Context, string, string) (net.Listener, error) {
		t.Error("listen called")
		return nil, errors.New("unexpected")
	}
	_, err := runServe(t, context.Background(), never, "--backend-url", "http://127.0.0.1:1/v1")
	if err == nil || !strings.Contains(err.Error(), "VRAMLESS_API_KEY") {
		t.Errorf("serve without a key = %v", err)
	}
}

func TestServeUnknownStack(t *testing.T) {
	isolate(t)
	t.Setenv("VRAMLESS_STACK", "prod")
	_, err := runServe(t, context.Background(), localListen(make(chan string, 1)), "--backend-url", "http://127.0.0.1:1/v1")
	if err == nil || !strings.Contains(err.Error(), "prod") {
		t.Errorf("serve with an unknown stack = %v", err)
	}
}

func TestFindModel(t *testing.T) {
	c := &catalog.Catalog{Models: []catalog.Model{
		{ID: "big", ServedName: "vramless/big"},
		{ID: "small"},
	}}
	load := func() (*catalog.Catalog, error) { return c, nil }
	for id, want := range map[string][]string{"big": {"vramless/big", "big"}, "small": {"small"}} {
		m, err := findModel(load, id)
		if err != nil {
			t.Fatal(err)
		}
		if got := modelNames(m); !slices.Equal(got, want) || servedName(m) != want[0] {
			t.Errorf("%s: names %q, served %q; want %q", id, got, servedName(m), want)
		}
	}
	if _, err := findModel(load, "nope"); err == nil {
		t.Error("findModel found a model that isn't there")
	}
	boom := errors.New("bad catalog")
	if _, err := findModel(func() (*catalog.Catalog, error) { return nil, boom }, "big"); !errors.Is(err, boom) {
		t.Errorf("findModel with a broken catalog = %v", err)
	}
}

// A request still streaming at shutdown is cut after the grace period
// rather than holding the gateway open.
func TestServeHTTPStopsWithOpenStream(t *testing.T) {
	ln, err := new(net.ListenConfig).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	started := make(chan struct{})
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.(http.Flusher).Flush()
		close(started)
		<-r.Context().Done()
	})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- serveHTTP(ctx, ln, h, slog.New(slog.DiscardHandler), 100*time.Millisecond) }()

	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://"+ln.Addr().String(), nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	<-started
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("serveHTTP = %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("serveHTTP didn't return")
	}
	if _, err := io.ReadAll(resp.Body); err == nil {
		t.Error("the open stream ended cleanly; want it cut")
	}
}

func TestServeHTTPListenerFails(t *testing.T) {
	ln, err := new(net.ListenConfig).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	_ = ln.Close()
	if err := serveHTTP(context.Background(), ln, http.NotFoundHandler(), slog.New(slog.DiscardHandler), time.Second); err == nil {
		t.Error("serveHTTP on a closed listener = nil")
	}
}

// A Windows Scheduled Task starts `vramless serve` with its settings in files:
// the environment a service can't carry, and the log it can't redirect.
func TestServeReadsItsEnvironmentAndWritesItsLogToFiles(t *testing.T) {
	home := isolate(t)
	t.Setenv(envAPIKey, "") // only the file has it
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"data":[]}`)
	}))
	defer up.Close()
	envFile := filepath.Join(home, "gateway.env")
	logFile := filepath.Join(home, "gateway.log")
	if err := os.WriteFile(envFile, []byte("# comment\n"+envAPIKey+"=file-key\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	addrs := make(chan string, 1)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	var out string
	go func() {
		var err error
		out, err = runServe(t, ctx, localListen(addrs), "--backend-url", up.URL+"/v1", "--env-file", envFile, "--log-file", logFile)
		done <- err
	}()
	var addr string
	select {
	case addr = <-addrs:
	case err := <-done:
		t.Fatalf("serve exited: %v\n%s", err, out)
	case <-time.After(5 * time.Second):
		t.Fatal("serve did not listen")
	}
	if got := fetch(t, "file-key", http.MethodGet, "http://"+addr+"/v1/models", ""); !strings.Contains(got, `"data"`) {
		t.Errorf("the key in the environment file was not accepted: %s", got)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatalf("serve: %v", err)
	}
	log, err := os.ReadFile(logFile)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(log), "gateway listening") || !strings.Contains(string(log), "gateway stopping") {
		t.Errorf("the log file lacks the gateway's lines:\n%s", log)
	}
	if strings.Contains(out, "gateway listening") {
		t.Errorf("the log went to the terminal as well:\n%s", out)
	}
}

func TestServeSaysWhatIsWrongWithItsFiles(t *testing.T) {
	home := isolate(t)
	bad := filepath.Join(home, "bad.env")
	if err := os.WriteFile(bad, []byte("no equals sign\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, args := range map[string][]string{
		"missing env file":           {"--env-file", filepath.Join(home, "none.env")},
		"malformed":                  {"--env-file", bad},
		"log in a missing directory": {"--log-file", filepath.Join(home, "no", "such", "dir", "gateway.log")},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := runServe(t, t.Context(), localListen(make(chan string, 1)), append([]string{"--backend-url", "http://127.0.0.1:9/v1"}, args...)...)
			if err == nil || !strings.Contains(err.Error(), "--") {
				t.Errorf("err = %v, want one that names the flag", err)
			}
		})
	}
}
