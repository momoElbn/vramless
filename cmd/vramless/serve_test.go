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
	"strings"
	"testing"
	"time"

	"github.com/momoElbn/vramless/internal/catalog"
	"github.com/momoElbn/vramless/models"
)

// isolate points the config at an empty home directory and clears the
// environment variables serve reads.
func isolate(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("VRAMLESS_STACK", "")
	t.Setenv("VRAMLESS_REGION", "")
	t.Setenv(envAPIKey, "")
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

// fetch makes a request and returns the response body, read and closed.
func fetch(t *testing.T, method, url, body string) string {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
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
	cmd := newServeCmd(models.Load, listen)
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs(args)
	err := cmd.ExecuteContext(ctx)
	return out.String(), err
}

func TestServeForwardsToBackend(t *testing.T) {
	isolate(t)
	t.Setenv(envAPIKey, "test-key")
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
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

	if body := fetch(t, http.MethodGet, base+"/models", ""); !strings.Contains(body, `"id":"vramless/qwen4-35b"`) {
		t.Errorf("GET /v1/models = %s, want the default stack's model", body)
	}
	body := fetch(t, http.MethodPost, base+"/chat/completions", `{"model":"vramless/qwen4-35b","stream":true}`)
	if body != "data: {\"choices\":[]}\n\ndata: [DONE]\n\n" {
		t.Errorf("stream = %q", body)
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
	for _, want := range []string{"gateway listening", "stack=dev", "gateway stopping", "status=200"} {
		if !strings.Contains(log, want) {
			t.Errorf("serve log lacks %q:\n%s", want, log)
		}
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
		{"no backend URL", "", nil, never, "backend-url"},
		{"bad backend URL", "", []string{"--backend-url", "ftp://x/v1"}, never, "http://"},
		{"pin over http", "", []string{"--backend-url", "http://127.0.0.1:1/v1", "--backend-cert-sha256", strings.Repeat("a", 64)}, never, "https://"},
		{"bad pin", "", []string{"--backend-url", "https://127.0.0.1:1/v1", "--backend-cert-sha256", "abc"}, never, "hex"},
		{"bad config", "stacks: {dev: {bogus: 1}}\n", []string{"--backend-url", "http://127.0.0.1:1/v1"}, never, "bogus"},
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

func TestServeUnknownStack(t *testing.T) {
	isolate(t)
	t.Setenv("VRAMLESS_STACK", "prod")
	_, err := runServe(t, context.Background(), localListen(make(chan string, 1)), "--backend-url", "http://127.0.0.1:1/v1")
	if err == nil || !strings.Contains(err.Error(), "prod") {
		t.Errorf("serve with an unknown stack = %v", err)
	}
}

func TestServedName(t *testing.T) {
	c := &catalog.Catalog{Models: []catalog.Model{
		{ID: "big", ServedName: "vramless/big"},
		{ID: "small"},
	}}
	load := func() (*catalog.Catalog, error) { return c, nil }
	for id, want := range map[string]string{"big": "vramless/big", "small": "small"} {
		if got, err := servedName(load, id); err != nil || got != want {
			t.Errorf("servedName(%q) = %q, %v; want %q", id, got, err, want)
		}
	}
	boom := errors.New("bad catalog")
	if _, err := servedName(func() (*catalog.Catalog, error) { return nil, boom }, "big"); !errors.Is(err, boom) {
		t.Errorf("servedName with a broken catalog = %v", err)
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
