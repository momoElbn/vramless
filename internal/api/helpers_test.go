package api

import (
	"bufio"
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/momoElbn/vramless/internal/auth"
	"github.com/momoElbn/vramless/internal/backend"
	"github.com/momoElbn/vramless/internal/backend/vllm"
	"github.com/momoElbn/vramless/internal/router"
	"github.com/momoElbn/vramless/internal/wake"
)

// testKey is the client key every test gateway expects.
const testKey = "test-key"

// testModels are the model names test gateways serve.
var testModels = []string{"m", "vramless/test"}

// newGateway serves the API in front of b, on a GPU that is always ready.
func newGateway(t *testing.T, b backend.Backend, edit ...func(*Config)) *httptest.Server {
	t.Helper()
	gw, _ := newRoutedGateway(t, router.Config{GPU: b, States: wake.Static(wake.Ready)}, edit...)
	return gw
}

// testRouter returns a router in front of b, on a GPU that is always
// ready.
func testRouter(t *testing.T, b backend.Backend) *router.Router {
	t.Helper()
	rt, err := router.New(router.Config{GPU: b, States: wake.Static(wake.Ready), Models: testModels})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(rt.Close)
	return rt
}

// newRoutedGateway serves the API with a router built from rc. Unset
// models and logger get the test defaults.
func newRoutedGateway(t *testing.T, rc router.Config, edit ...func(*Config)) (*httptest.Server, *router.Router) {
	t.Helper()
	if rc.Models == nil {
		rc.Models = testModels
	}
	if rc.Logger == nil {
		rc.Logger = slog.New(slog.DiscardHandler)
	}
	rt, err := router.New(rc)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(rt.Close)
	key, err := auth.NewSolo(testKey)
	if err != nil {
		t.Fatal(err)
	}
	cfg := Config{Router: rt, Auth: key, Models: []string{"vramless/test"}, Logger: slog.New(slog.DiscardHandler)}
	for _, e := range edit {
		e(&cfg)
	}
	s, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(s)
	t.Cleanup(srv.Close)
	return srv, rt
}

// upstream is a fake OpenAI-compatible server for the vllm backend. Its
// handler gets the request body already read.
type upstream struct {
	*httptest.Server
	bodies chan []byte // every request body, in order
}

func newUpstream(t *testing.T, h func(w http.ResponseWriter, r *http.Request)) *upstream {
	t.Helper()
	u := &upstream{bodies: make(chan []byte, 16)}
	u.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("upstream: read body: %v", err)
		}
		u.bodies <- body
		h(w, r)
	}))
	t.Cleanup(u.Close)
	return u
}

func (u *upstream) backend(t *testing.T) *vllm.Backend {
	t.Helper()
	b, err := vllm.New(vllm.Config{BaseURL: u.URL + "/v1"})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func (u *upstream) lastBody(t *testing.T) []byte {
	t.Helper()
	select {
	case b := <-u.bodies:
		return b
	case <-time.After(5 * time.Second):
		t.Fatal("upstream got no request")
		return nil
	}
}

// writeSlowly writes parts with a flush and a short pause after each, so
// the gateway reads them in separate pieces.
func writeSlowly(w http.ResponseWriter, parts ...string) {
	for _, p := range parts {
		_, _ = io.WriteString(w, p)
		w.(http.Flusher).Flush()
		time.Sleep(2 * time.Millisecond)
	}
}

// reply is a whole response, read and closed.
type reply struct {
	status int
	header http.Header
	body   string
}

// send makes a request to the gateway and reads the whole response. A
// non-empty body is sent as JSON.
func send(t *testing.T, method, url, body string) reply {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	authorize(req)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, url, err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("%s %s: read response: %v", method, url, err)
	}
	return reply{status: resp.StatusCode, header: resp.Header, body: string(b)}
}

// authorize adds the test key to req.
func authorize(req *http.Request) { req.Header.Set("Authorization", "Bearer "+testKey) }

func post(t *testing.T, url, body string) reply {
	t.Helper()
	return send(t, http.MethodPost, url, body)
}

// openStream posts a streamed request and returns its first SSE event. It
// fails the test if that event doesn't arrive within 5s: the gateway is
// holding it back. The connection stays open until ctx is cancelled.
func openStream(ctx context.Context, t *testing.T, url, body string) string {
	t.Helper()
	type result struct {
		ev  string
		err error
	}
	got := make(chan result, 1)
	go func() {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, strings.NewReader(body))
		if err != nil {
			got <- result{err: err}
			return
		}
		req.Header.Set("Content-Type", "application/json")
		authorize(req)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			got <- result{err: err}
			return
		}
		defer resp.Body.Close()
		ev, err := readEvent(bufio.NewReader(resp.Body))
		got <- result{ev, err}
		<-ctx.Done()
	}()
	select {
	case r := <-got:
		if r.err != nil {
			t.Fatalf("read the first event: %v", r.err)
		}
		return r.ev
	case <-time.After(5 * time.Second):
		t.Fatal("the first event didn't reach the client within 5s: not flushed")
		return ""
	}
}

// readEvent reads one SSE event (through its blank line) from an LF stream.
func readEvent(br *bufio.Reader) (string, error) {
	var ev []byte
	for {
		line, err := br.ReadBytes('\n')
		ev = append(ev, line...)
		if err != nil {
			return string(ev), err
		}
		if len(line) == 1 {
			return string(ev), nil
		}
	}
}

// fakeBackend is a Backend built from functions.
type fakeBackend struct {
	chat func(ctx context.Context, req *backend.Request) (backend.Stream, error)
}

func (f fakeBackend) Chat(ctx context.Context, req *backend.Request) (backend.Stream, error) {
	return f.chat(ctx, req)
}

func (fakeBackend) Health(context.Context) error { return nil }

func failing(err error) fakeBackend {
	return fakeBackend{chat: func(context.Context, *backend.Request) (backend.Stream, error) { return nil, err }}
}

// fakeStream returns parts, then err (io.EOF when nil).
type fakeStream struct {
	contentType string
	parts       [][]byte
	err         error
}

func (s *fakeStream) ContentType() string { return s.contentType }
func (s *fakeStream) Close() error        { return nil }
func (s *fakeStream) Next() ([]byte, error) {
	if len(s.parts) == 0 {
		if s.err != nil {
			return nil, s.err
		}
		return nil, io.EOF
	}
	p := s.parts[0]
	s.parts = s.parts[1:]
	return p, nil
}

func streaming(s *fakeStream) fakeBackend {
	return fakeBackend{chat: func(context.Context, *backend.Request) (backend.Stream, error) { return s, nil }}
}
