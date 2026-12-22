package api

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/momoElbn/vramless/internal/auth"
	"github.com/momoElbn/vramless/internal/backend"
	"github.com/momoElbn/vramless/internal/backend/mock"
	"github.com/momoElbn/vramless/internal/backend/vllm"
)

// decodeError checks that resp is an OpenAI error JSON with the given
// status and returns it.
func decodeError(t *testing.T, r reply, status int) apiError {
	t.Helper()
	body := r.body
	if r.status != status {
		t.Fatalf("status = %d, want %d (body %s)", r.status, status, body)
	}
	if ct := r.header.Get("Content-Type"); ct != "application/json" {
		t.Errorf("Content-Type = %q", ct)
	}
	var e errorBody
	if err := json.Unmarshal([]byte(body), &e); err != nil || e.Error.Message == "" || e.Error.Type == "" {
		t.Fatalf("not an OpenAI error JSON: %s (%v)", body, err)
	}
	if !strings.Contains(body, `"param":null`) || !strings.Contains(body, `"code":`) {
		t.Errorf("error JSON lacks param or code: %s", body)
	}
	return e.Error
}

func TestNewNeedsRouterAndAuth(t *testing.T) {
	key, err := auth.NewSolo(testKey)
	if err != nil {
		t.Fatal(err)
	}
	rt := testRouter(t, mock.New(mock.Config{}))
	if _, err := New(Config{Auth: key}); err == nil {
		t.Error("New without a router succeeded")
	}
	if _, err := New(Config{Router: rt}); err == nil {
		t.Error("New without an authenticator succeeded")
	}
}

func TestModels(t *testing.T) {
	gw := newGateway(t, mock.New(mock.Config{}), func(c *Config) { c.Models = []string{"vramless/qwen4-35b", "vramless/dev-tiny"} })
	r := send(t, http.MethodGet, gw.URL+"/v1/models", "")
	got := r.body
	want := `{"object":"list","data":[` +
		`{"id":"vramless/qwen4-35b","object":"model","created":0,"owned_by":"vramless"},` +
		`{"id":"vramless/dev-tiny","object":"model","created":0,"owned_by":"vramless"}]}` + "\n"
	if r.status != http.StatusOK || got != want || r.header.Get("Content-Type") != "application/json" {
		t.Errorf("GET /v1/models = %d %q\n%s\nwant\n%s", r.status, r.header.Get("Content-Type"), got, want)
	}

	empty := newGateway(t, mock.New(mock.Config{}), func(c *Config) { c.Models = nil })
	if got := send(t, http.MethodGet, empty.URL+"/v1/models", "").body; got != `{"object":"list","data":[]}`+"\n" {
		t.Errorf("no models: %s", got)
	}
	if r := send(t, http.MethodHead, gw.URL+"/v1/models", ""); r.status != http.StatusOK {
		t.Errorf("HEAD /v1/models = %d", r.status)
	}
}

// /healthz says the gateway is up, which stack and build it serves, to anyone.
func TestHealthz(t *testing.T) {
	gw := newGateway(t, mock.New(mock.Config{}), func(c *Config) { c.Stack = "dev" })
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, gw.URL+"/healthz", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req) // without the key
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	// Without a version: a gateway older than the field leaves it out.
	if resp.StatusCode != http.StatusOK || strings.TrimSpace(string(body)) != `{"stack":"dev","status":"ok"}` {
		t.Errorf("HTTP %d %s", resp.StatusCode, body)
	}

	// With one: `vramless status` reads it to notice an old service.
	v := newGateway(t, mock.New(mock.Config{}), func(c *Config) {
		c.Stack, c.Version = "dev", "v0.3.2"
	})
	if got := send(t, http.MethodGet, v.URL+"/healthz", "").body; !strings.Contains(got, `"stack":"dev"`) || !strings.Contains(got, `"version":"v0.3.2"`) || !strings.Contains(got, `"status":"ok"`) {
		t.Errorf("healthz = %s", got)
	}
}

func TestRoutes(t *testing.T) {
	gw := newGateway(t, mock.New(mock.Config{}))
	tests := []struct {
		method, path string
		status       int
		allow        string
	}{
		{http.MethodGet, "/", http.StatusNotFound, ""},
		{http.MethodGet, "/v1/embeddings", http.StatusNotFound, ""},
		{http.MethodGet, "/v1/models/x", http.StatusNotFound, ""},
		{http.MethodGet, "/v1/chat/completions", http.StatusMethodNotAllowed, "POST"},
		{http.MethodPut, "/v1/completions", http.StatusMethodNotAllowed, "POST"},
		{http.MethodPost, "/v1/models", http.StatusMethodNotAllowed, "GET"},
	}
	for _, tt := range tests {
		r := send(t, tt.method, gw.URL+tt.path, "")
		decodeError(t, r, tt.status)
		if got := r.header.Get("Allow"); got != tt.allow {
			t.Errorf("%s %s: Allow = %q, want %q", tt.method, tt.path, got, tt.allow)
		}
	}
}

func TestBadRequests(t *testing.T) {
	m := mock.New(mock.Config{})
	gw := newGateway(t, m, func(c *Config) { c.MaxRequestBytes = 1000 })
	for body, status := range map[string]int{
		`{"model":`:                    http.StatusBadRequest,
		`{"messages":[]}`:              http.StatusBadRequest,
		`{"model":"m","stream":"yes"}`: http.StatusBadRequest,
		`{"model":"m","stream":true,"stream_options":1}`:          http.StatusBadRequest,
		`{"model":"m","pad":"` + strings.Repeat("x", 1000) + `"}`: http.StatusRequestEntityTooLarge,
	} {
		e := decodeError(t, post(t, gw.URL+"/v1/chat/completions", body), status)
		if e.Type != "invalid_request_error" {
			t.Errorf("%.40s: type = %q", body, e.Type)
		}
	}
	if n := len(m.Requests()); n != 0 {
		t.Errorf("%d bad requests reached the backend", n)
	}
}

func TestBackendErrors(t *testing.T) {
	openAIErr := []byte(`{"error":{"message":"This model's maximum context length is 8 tokens","type":"BadRequestError","param":null,"code":400}}`)
	tests := []struct {
		name       string
		err        error
		status     int
		retryAfter string
		body       string // exact body, when passed through
		code       string // our code, when wrapped
	}{
		{"OpenAI error passed through", &backend.HTTPError{StatusCode: 400, Body: openAIErr}, 400, "", string(openAIErr), ""},
		{"429 keeps its Retry-After", &backend.HTTPError{StatusCode: 429, RetryAfter: "3", Body: openAIErr}, 429, "3", string(openAIErr), ""},
		{"503 keeps its Retry-After", &backend.HTTPError{StatusCode: 503, RetryAfter: "7", Body: []byte("draining")}, 503, "7", "", codeBackend},
		{"503 always has Retry-After", &backend.HTTPError{StatusCode: 503, RetryAfter: "Wed, 21 Oct 2026 07:28:00 GMT"}, 503, retryAfter, "", codeBackend},
		{"negative Retry-After dropped", &backend.HTTPError{StatusCode: 503, RetryAfter: "-1"}, 503, retryAfter, "", codeBackend},
		{"plain-text error wrapped", &backend.HTTPError{StatusCode: 500, Body: []byte("Internal Server Error")}, 500, "", "", codeBackend},
		{"refused key is the gateway's", &backend.HTTPError{StatusCode: 401, Body: openAIErr}, 502, "", "", codeBackendAuth},
		{"forbidden too", &backend.HTTPError{StatusCode: 403}, 502, "", "", codeBackendAuth},
		{"odd status", &backend.HTTPError{StatusCode: 302}, 502, "", "", codeBackend},
		{"connection error", errors.New("dial tcp 127.0.0.1:1: connection refused"), 502, "", "", codeBackend},
		{"not implemented", fmt.Errorf("bedrock: %w", backend.ErrNotImplemented), 501, "", "", codeNotImplemented},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gw := newGateway(t, failing(tt.err))
			r := post(t, gw.URL+"/v1/chat/completions", streamReq)
			if got := r.header.Get("Retry-After"); got != tt.retryAfter {
				t.Errorf("Retry-After = %q, want %q", got, tt.retryAfter)
			}
			if tt.body != "" {
				if r.status != tt.status || r.body != tt.body {
					t.Errorf("got %d %s, want %d %s", r.status, r.body, tt.status, tt.body)
				}
				return
			}
			e := decodeError(t, r, tt.status)
			if e.Code == nil || *e.Code != tt.code {
				t.Errorf("error = %+v, want code %s", e, tt.code)
			}
		})
	}
}

// A backend whose certificate isn't the pinned one is refused before any
// request reaches it.
func TestPinnedCertMismatchRefused(t *testing.T) {
	var calls atomic.Int32
	up := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { calls.Add(1) }))
	defer up.Close()
	wrong := fmt.Sprintf("%x", sha256.Sum256([]byte("not the agent's certificate")))
	b, err := vllm.New(vllm.Config{BaseURL: up.URL + "/v1", APIKey: "k", CertSHA256: wrong})
	if err != nil {
		t.Fatal(err)
	}
	gw := newGateway(t, b)
	e := decodeError(t, post(t, gw.URL+"/v1/chat/completions", streamReq), http.StatusBadGateway)
	if !strings.Contains(e.Message, "pinned") {
		t.Errorf("message = %q, want it to name the pin", e.Message)
	}
	if calls.Load() != 0 {
		t.Error("the request reached the backend")
	}

	right := fmt.Sprintf("%x", sha256.Sum256(up.Certificate().Raw))
	if b, err = vllm.New(vllm.Config{BaseURL: up.URL + "/v1", APIKey: "k", CertSHA256: right}); err != nil {
		t.Fatal(err)
	}
	gw = newGateway(t, b)
	post(t, gw.URL+"/v1/chat/completions", `{"model":"m"}`)
	if calls.Load() != 1 {
		t.Errorf("with the right pin the backend got %d requests, want 1", calls.Load())
	}
}

func TestLogLine(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&buf, nil))
	gw := newGateway(t, mock.New(mock.Config{}), func(c *Config) { c.Logger = logger })
	post(t, gw.URL+"/v1/chat/completions", streamReq)
	post(t, gw.URL+"/v1/chat/completions", `{}`)
	gw.Close() // waits for the handlers, so the log is complete
	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("got %d log lines, want 2:\n%s", len(lines), buf.String())
	}
	for _, want := range []string{"method=POST", "path=/v1/chat/completions", "status=200", "model=vramless/test", "stream=true", "duration_ms="} {
		if !strings.Contains(lines[0], want) {
			t.Errorf("log line %q lacks %s", lines[0], want)
		}
	}
	if !strings.Contains(lines[1], "status=400") {
		t.Errorf("log line %q lacks status=400", lines[1])
	}
	// Prompts never reach the log.
	if strings.Contains(buf.String(), "hi") {
		t.Errorf("the log contains the prompt:\n%s", buf.String())
	}
}

// A backend's error body can quote the request, so only its status is
// logged.
func TestLogLeavesOutBackendErrorBody(t *testing.T) {
	var buf bytes.Buffer
	he := &backend.HTTPError{StatusCode: 400, Body: []byte(`{"error":{"message":"bad message: input_value='my secret prompt'"}}`)}
	gw := newGateway(t, failing(he), func(c *Config) { c.Logger = slog.New(slog.NewTextHandler(&buf, nil)) })
	if r := post(t, gw.URL+"/v1/chat/completions", streamReq); r.status != http.StatusBadRequest || !strings.Contains(r.body, "my secret prompt") {
		t.Errorf("the client should still get the backend's error: %d %s", r.status, r.body)
	}
	gw.Close()
	if strings.Contains(buf.String(), "secret") || !strings.Contains(buf.String(), "backend answered HTTP 400") {
		t.Errorf("log line:\n%s", buf.String())
	}
}

func TestDefaults(t *testing.T) {
	key, err := auth.NewSolo(testKey)
	if err != nil {
		t.Fatal(err)
	}
	s, err := New(Config{Router: testRouter(t, mock.New(mock.Config{})), Auth: key})
	if err != nil {
		t.Fatal(err)
	}
	if s.maxBytes != DefaultMaxRequestBytes || s.log == nil || s.sessions.gap != DefaultSessionGap {
		t.Errorf("defaults not applied: maxBytes %d, log %v", s.maxBytes, s.log)
	}
}
