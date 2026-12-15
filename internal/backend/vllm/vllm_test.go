package vllm

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/momoElbn/vramless/internal/backend"
)

func chatReq(stream bool, body string) *backend.Request {
	return &backend.Request{Path: backend.PathChatCompletions, Model: "m", Stream: stream, Body: []byte(body)}
}

func readAll(t *testing.T, s backend.Stream) []string {
	t.Helper()
	var parts []string
	for {
		p, err := s.Next()
		if errors.Is(err, io.EOF) {
			return parts
		}
		if err != nil {
			t.Fatalf("Next after %d parts: %v", len(parts), err)
		}
		parts = append(parts, string(p))
	}
}

func newBackend(t *testing.T, cfg Config) *Backend {
	t.Helper()
	b, err := New(cfg)
	if err != nil {
		t.Fatalf("New(%+v): %v", cfg, err)
	}
	return b
}

func certPin(srv *httptest.Server) string {
	return fmt.Sprintf("%x", sha256.Sum256(srv.Certificate().Raw))
}

func TestNewRejects(t *testing.T) {
	for name, cfg := range map[string]Config{
		"no scheme":            {BaseURL: "127.0.0.1:8000/v1"},
		"ftp":                  {BaseURL: "ftp://example.com/v1"},
		"no host":              {BaseURL: "http:///v1"},
		"credentials":          {BaseURL: "https://user:pass@example.com/v1"}, //nolint:gosec // G101: a fake credential the test expects New to refuse
		"query":                {BaseURL: "https://example.com/v1?x=1"},
		"bad URL":              {BaseURL: "http://[::1"},
		"key over remote http": {BaseURL: "http://203.0.113.7/v1", APIKey: "k"},
		"pin over http":        {BaseURL: "http://127.0.0.1/v1", CertSHA256: strings.Repeat("a", 64)},
		"short pin":            {BaseURL: "https://127.0.0.1/v1", CertSHA256: "abcd"},
		"non-hex pin":          {BaseURL: "https://127.0.0.1/v1", CertSHA256: strings.Repeat("z", 64)},
	} {
		if _, err := New(cfg); err == nil {
			t.Errorf("%s: New(%+v) succeeded, want an error", name, cfg)
		}
	}
	for _, cfg := range []Config{
		{BaseURL: "http://127.0.0.1:8000/v1", APIKey: "k"},
		{BaseURL: "http://localhost:8000/v1/", APIKey: "k"},
		{BaseURL: "http://[::1]:8000/v1", APIKey: "k"},
		{BaseURL: "https://203.0.113.7/v1", APIKey: "k", CertSHA256: strings.Repeat("AB:", 31) + "AB"},
	} {
		if _, err := New(cfg); err != nil {
			t.Errorf("New(%+v): %v", cfg, err)
		}
	}
}

func TestParseCertSHA256(t *testing.T) {
	want := sha256.Sum256([]byte("cert"))
	for _, s := range []string{
		fmt.Sprintf("%x", want),
		fmt.Sprintf("%X", want),
		strings.ToUpper(strings.Join(splitPairs(fmt.Sprintf("%x", want)), ":")),
		" " + fmt.Sprintf("%x", want) + "\n",
	} {
		got, err := ParseCertSHA256(s)
		if err != nil || got != want {
			t.Errorf("ParseCertSHA256(%q) = %x, %v", s, got, err)
		}
	}
}

func splitPairs(s string) []string {
	var out []string
	for i := 0; i < len(s); i += 2 {
		out = append(out, s[i:i+2])
	}
	return out
}

func TestChatStreams(t *testing.T) {
	const body = "data: {\"a\":1}\n\ndata: {\"b\":2}\r\n\r\ndata: [DONE]\n\n"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/chat/completions" {
			t.Errorf("request %s %s", r.Method, r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer secret" {
			t.Errorf("Authorization = %q", got)
		}
		if got := r.Header.Get("Accept"); got != "text/event-stream" {
			t.Errorf("Accept = %q", got)
		}
		if got := r.Header.Get("Content-Type"); got != "application/json" {
			t.Errorf("Content-Type = %q", got)
		}
		if got := r.Header.Get("Accept-Encoding"); got != "" {
			t.Errorf("Accept-Encoding = %q, want none", got)
		}
		if b, _ := io.ReadAll(r.Body); string(b) != `{"stream":true}` {
			t.Errorf("body = %q", b)
		}
		w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
		_, _ = io.WriteString(w, body)
	}))
	defer srv.Close()

	b := newBackend(t, Config{BaseURL: srv.URL + "/v1/", APIKey: "secret"})
	s, err := b.Chat(context.Background(), chatReq(true, `{"stream":true}`))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if s.ContentType() != "text/event-stream; charset=utf-8" {
		t.Errorf("ContentType = %q", s.ContentType())
	}
	events := readAll(t, s)
	want := []string{"data: {\"a\":1}\n\n", "data: {\"b\":2}\r\n\r\n", "data: [DONE]\n\n"}
	if strings.Join(events, "|") != strings.Join(want, "|") {
		t.Errorf("events = %q, want %q", events, want)
	}
}

// An event comes out of Next as soon as it arrives, while the server is
// still sending.
func TestChatEventArrivesBeforeEnd(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: first\n\n")
		w.(http.Flusher).Flush()
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	defer srv.Close()
	defer close(release)

	s, err := newBackend(t, Config{BaseURL: srv.URL}).Chat(context.Background(), chatReq(true, `{}`))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	got := make(chan string, 1)
	go func() {
		ev, _ := s.Next()
		got <- string(ev)
	}()
	select {
	case ev := <-got:
		if ev != "data: first\n\n" {
			t.Errorf("event = %q", ev)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("first event not returned while the server holds the stream open")
	}
}

func TestChatNonStreamed(t *testing.T) {
	answer := strings.Repeat(`{"id": "x", "text": "é"}`, 3000) // longer than one read
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/completions" {
			t.Errorf("path = %s", r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "" {
			t.Errorf("Authorization = %q, want none without a key", got)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, answer)
	}))
	defer srv.Close()

	req := &backend.Request{Path: backend.PathCompletions, Body: []byte(`{}`)}
	s, err := newBackend(t, Config{BaseURL: srv.URL + "/v1"}).Chat(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if s.ContentType() != "application/json" {
		t.Errorf("ContentType = %q", s.ContentType())
	}
	if got := strings.Join(readAll(t, s), ""); got != answer {
		t.Errorf("answer changed: got %d bytes, want %d", len(got), len(answer))
	}
}

func TestChatHTTPError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Retry-After", "7")
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = io.WriteString(w, `{"error":{"message":"draining"}}`)
	}))
	defer srv.Close()

	_, err := newBackend(t, Config{BaseURL: srv.URL}).Chat(context.Background(), chatReq(true, `{}`))
	var he *backend.HTTPError
	if !errors.As(err, &he) {
		t.Fatalf("Chat = %v, want *backend.HTTPError", err)
	}
	if he.StatusCode != http.StatusServiceUnavailable || he.RetryAfter != "7" || string(he.Body) != `{"error":{"message":"draining"}}` {
		t.Errorf("HTTPError = %+v", he)
	}
}

func TestChatConnectionError(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	url := srv.URL
	srv.Close()
	if _, err := newBackend(t, Config{BaseURL: url}).Chat(context.Background(), chatReq(false, `{}`)); err == nil {
		t.Error("Chat to a closed server succeeded")
	}
}

func TestChatCancelStopsUpstream(t *testing.T) {
	upstreamDone := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: first\n\n")
		w.(http.Flusher).Flush()
		<-r.Context().Done()
		close(upstreamDone)
	}))
	defer srv.Close()

	ctx, cancel := context.WithCancel(context.Background())
	s, err := newBackend(t, Config{BaseURL: srv.URL}).Chat(ctx, chatReq(true, `{}`))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err := s.Next(); err != nil {
		t.Fatal(err)
	}
	cancel()
	if _, err := s.Next(); !errors.Is(err, context.Canceled) {
		t.Errorf("Next after cancel = %v, want context.Canceled", err)
	}
	select {
	case <-upstreamDone:
	case <-time.After(time.Second):
		t.Fatal("upstream request still open 1s after cancel")
	}
}

func TestPinnedCertificate(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{}`)
	}))
	defer srv.Close()

	t.Run("match", func(t *testing.T) {
		pin := strings.ToUpper(strings.Join(splitPairs(certPin(srv)), ":"))
		s, err := newBackend(t, Config{BaseURL: srv.URL + "/v1", APIKey: "k", CertSHA256: pin}).Chat(context.Background(), chatReq(false, `{}`))
		if err != nil {
			t.Fatalf("Chat with the right pin: %v", err)
		}
		_ = s.Close()
	})

	t.Run("mismatch", func(t *testing.T) {
		before := calls.Load()
		wrong := fmt.Sprintf("%x", sha256.Sum256([]byte("another certificate")))
		b := newBackend(t, Config{BaseURL: srv.URL + "/v1", APIKey: "k", CertSHA256: wrong})
		_, err := b.Chat(context.Background(), chatReq(false, `{}`))
		if !errors.Is(err, ErrCertMismatch) {
			t.Errorf("Chat with a wrong pin = %v, want ErrCertMismatch", err)
		}
		if err := b.Health(context.Background()); !errors.Is(err, ErrCertMismatch) {
			t.Errorf("Health with a wrong pin = %v, want ErrCertMismatch", err)
		}
		if calls.Load() != before {
			t.Error("the request reached the server despite the wrong pin")
		}
	})

	t.Run("no pin, self-signed", func(t *testing.T) {
		_, err := newBackend(t, Config{BaseURL: srv.URL}).Chat(context.Background(), chatReq(false, `{}`))
		if err == nil {
			t.Error("Chat to a self-signed server without a pin succeeded")
		}
	})
}

func TestHealth(t *testing.T) {
	var status atomic.Int32
	status.Store(http.StatusOK)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/v1/models" || r.Header.Get("Authorization") != "Bearer k" {
			t.Errorf("health request %s %s %q", r.Method, r.URL.Path, r.Header.Get("Authorization"))
		}
		w.WriteHeader(int(status.Load()))
	}))
	defer srv.Close()
	b := newBackend(t, Config{BaseURL: srv.URL + "/v1", APIKey: "k"})
	if err := b.Health(context.Background()); err != nil {
		t.Errorf("Health = %v", err)
	}
	status.Store(http.StatusServiceUnavailable)
	if err := b.Health(context.Background()); err == nil || !strings.Contains(err.Error(), "503") {
		t.Errorf("Health = %v, want an error naming 503", err)
	}
	srv.Close()
	if err := b.Health(context.Background()); err == nil {
		t.Error("Health of a closed server = nil")
	}
}

func TestCloseIdleConnectionsMakesTheNextRequestDialAgain(t *testing.T) {
	var conns atomic.Int32
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{}`)
	}))
	srv.Config.ConnState = func(_ net.Conn, s http.ConnState) {
		if s == http.StateNew {
			conns.Add(1)
		}
	}
	srv.Start()
	defer srv.Close()
	b := newBackend(t, Config{BaseURL: srv.URL + "/v1"})
	chat := func() {
		t.Helper()
		s, err := b.Chat(context.Background(), chatReq(false, `{}`))
		if err != nil {
			t.Fatal(err)
		}
		readAll(t, s)
		_ = s.Close()
	}
	chat()
	chat()
	if got := conns.Load(); got != 1 {
		t.Fatalf("%d connections for two requests, want the first one reused", got)
	}
	b.CloseIdleConnections()
	chat()
	if got := conns.Load(); got != 2 {
		t.Errorf("%d connections after CloseIdleConnections, want a new one", got)
	}
}
