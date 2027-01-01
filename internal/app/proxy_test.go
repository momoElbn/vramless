package app

import (
	"bufio"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// fakeOc is the opencode of the proxy tests: it records what it was asked
// for and answers 200, or streams two events gated on a channel.
type fakeOc struct {
	mu       sync.Mutex
	requests []fakeOcRequest

	serverURL  string        // the fake's own URL, for the tests to wire up
	release    chan struct{} // holds the event stream between the events
	sentSecond bool
}

type fakeOcRequest struct {
	method, path, query, body        string
	auth                             string
	hasCookie, hasOrigin, hasReferer bool
}

func newFakeOc(t *testing.T) (*fakeOc, *httptest.Server) {
	t.Helper()
	f := &fakeOc{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		f.mu.Lock()
		f.requests = append(f.requests, fakeOcRequest{
			method:     r.Method,
			path:       r.URL.Path,
			query:      r.URL.RawQuery,
			body:       string(body),
			auth:       r.Header.Get("Authorization"),
			hasCookie:  r.Header.Get("Cookie") != "",
			hasOrigin:  r.Header.Get("Origin") != "",
			hasReferer: r.Header.Get("Referer") != "",
		})
		stream := r.URL.Path == "/api/event" && f.release != nil
		f.mu.Unlock()

		if stream {
			w.Header().Set("Content-Type", "text/event-stream")
			w.WriteHeader(http.StatusOK)
			fmt.Fprint(w, "event: one\ndata: {}\n\n")
			w.(http.Flusher).Flush()
			<-f.release
			fmt.Fprint(w, "event: two\ndata: {}\n\n")
			w.(http.Flusher).Flush()
			f.mu.Lock()
			f.sentSecond = true
			f.mu.Unlock()
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"ok":true}`)
	}))
	t.Cleanup(srv.Close)
	return f, srv
}

func (f *fakeOc) last(t *testing.T) fakeOcRequest {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.requests) == 0 {
		t.Fatal("opencode got no request")
	}
	return f.requests[len(f.requests)-1]
}

// proxyServer runs the app's handler over a fake opencode.
func proxyServer(t *testing.T, f *fakeOc) *server {
	t.Helper()
	return testServer(t, serverConfig{OcURL: f.serverURL, OcPassword: "ocpass"})
}

func TestProxyAddsAuthAndRemovesTheCookies(t *testing.T) {
	f, srv := newFakeOc(t)
	f.serverURL = srv.URL
	s := proxyServer(t, f)

	r := httptest.NewRequestWithContext(t.Context(), "GET", "http://"+testHostPort+"/api/oc/project?foo=bar", nil)
	r.Host = testHostPort
	r.Header.Set("Cookie", "vramless_app_8080=testsess; other=1")
	r.Header.Set("Origin", "http://"+testHostPort)
	r.Header.Set("Referer", "http://"+testHostPort+"/")
	r.AddCookie(&http.Cookie{Name: "vramless_app_8080", Value: "testsess"}) //nolint:gosec // G124: a cookie of a request
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("answered %d", w.Code)
	}

	got := f.last(t)
	wantAuth := "Basic " + base64.StdEncoding.EncodeToString([]byte("opencode:ocpass"))
	if got.auth != wantAuth {
		t.Errorf("Authorization = %q, want %q", got.auth, wantAuth)
	}
	if got.hasCookie {
		t.Error("the cookie reached opencode")
	}
	if got.hasOrigin {
		t.Error("Origin reached opencode")
	}
	if got.hasReferer {
		t.Error("Referer reached opencode")
	}
	if got.path != "/api/project" {
		t.Errorf("opencode was asked for %q, want /api/project", got.path)
	}
	if got.query != "foo=bar" {
		t.Errorf("the query was not passed on: %q", got.query)
	}
}

func TestProxyAllowList(t *testing.T) {
	f, srv := newFakeOc(t)
	f.serverURL = srv.URL
	s := proxyServer(t, f)

	allowed := [][2]string{
		{"GET", "/api/oc/project"},
		{"GET", "/api/oc/model"},
		{"GET", "/api/oc/model/default"},
		{"GET", "/api/oc/event"},
		{"GET", "/api/oc/permission/request"},
		{"GET", "/api/oc/form"},
		{"GET", "/api/oc/session"},
		{"GET", "/api/oc/session/active"},
		{"GET", "/api/oc/session/abc_123-456"},
		{"GET", "/api/oc/session/abc/message"},
		{"GET", "/api/oc/session/abc/inbox"},
		{"PATCH", "/api/oc/session/abc/inbox/msg_1"},
		{"POST", "/api/oc/session/abc/generate"},
		{"DELETE", "/api/oc/session/abc/inbox/msg_1"},
		{"GET", "/api/oc/vcs"},
		{"GET", "/api/oc/vcs/status"},
		{"GET", "/api/oc/location"},
		{"GET", "/api/oc/fs/find"},
		{"POST", "/api/oc/session/abc/compact"},
		{"POST", "/api/oc/session/abc/revert/stage"},
		{"DELETE", "/api/oc/session/abc/revert"},
		{"POST", "/api/oc/pty"},
		{"PUT", "/api/oc/pty/pty_1"},
		{"DELETE", "/api/oc/pty/pty_1"},
		{"POST", "/api/oc/session"},
		{"POST", "/api/oc/session/abc/prompt"},
		{"POST", "/api/oc/session/abc/interrupt"},
		{"GET", "/api/oc/shell/sh_1/output"},
		{"DELETE", "/api/oc/shell/sh_1"},
		{"POST", "/api/oc/session/abc/agent"},
		{"POST", "/api/oc/session/abc/model"},
		{"POST", "/api/oc/session/abc/permission/xyz/reply"},
		{"POST", "/api/oc/session/abc/form/frm_1/reply"},
		{"DELETE", "/api/oc/session/abc/form/frm_1"},
		{"PATCH", "/api/oc/session/abc"},
		{"DELETE", "/api/oc/session/abc"},
	}
	for _, tc := range allowed {
		r := httptest.NewRequestWithContext(t.Context(), tc[0], "http://"+testHostPort+tc[1], strings.NewReader("{}"))
		r.Host = testHostPort
		r.Header.Set("Cookie", cookieFor("8080"))
		w := httptest.NewRecorder()
		s.ServeHTTP(w, r)
		if w.Code != http.StatusOK {
			t.Errorf("%s %s answered %d, want 200", tc[0], tc[1], w.Code)
		}
	}

	refused := [][2]string{
		{"POST", "/api/oc/project"},
		{"POST", "/api/oc/session/abc/form"},
		{"POST", "/api/oc/session/abc/inbox"},
		{"POST", "/api/oc/experimental/generate/text"},
		{"GET", "/api/oc/fs/list"},
		{"GET", "/api/oc/fs/read"},
		{"POST", "/api/oc/session/abc/revert/commit"},
		{"GET", "/api/oc/shell"},
		{"POST", "/api/oc/shell"}, // a command belongs to a task
		{"GET", "/api/oc/session/x/../../config"},
		{"GET", "/api/oc/pty"},
		{"POST", "/api/oc/pty/pty_1/connect-token"},
		{"PUT", "/api/oc/session/x"},
		{"DELETE", "/api/oc/session"},
		{"PUT", "/api/oc/session"},
		{"GET", "/api/oc/session//x"},     // an empty segment
		{"GET", "/api/oc//session"},       // //
		{"GET", "/api/oc/session/./x"},    // . is not an id
		{"GET", "/api/oc/session%2Fx"},    // an encoded slash
		{"GET", "/api/oc/session%5Cx"},    // an encoded backslash
		{"GET", "/api/oc/session\\x"},     // a backslash
		{"GET", "/api/oc/session/bad id"}, // a space is not an id... the URL parse may refuse it, so this one is built by hand below
	}
	for _, tc := range refused[:len(refused)-1] {
		r := httptest.NewRequestWithContext(t.Context(), tc[0], "http://"+testHostPort+tc[1], nil)
		r.Host = testHostPort
		r.Header.Set("Cookie", cookieFor("8080"))
		w := httptest.NewRecorder()
		s.ServeHTTP(w, r)
		if w.Code != http.StatusNotFound {
			t.Errorf("%s %s answered %d, want 404", tc[0], tc[1], w.Code)
		}
	}
	// The id with a space: built by hand, because the URL parser may
	// refuse a space in the target.
	r := httptest.NewRequestWithContext(t.Context(), "GET", "http://"+testHostPort+"/api/oc/session", nil)
	r.Host = testHostPort
	r.URL.Path = "/api/oc/session/bad id"
	r.Header.Set("Cookie", cookieFor("8080"))
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	if w.Code != http.StatusNotFound {
		t.Errorf("GET /api/oc/session/bad id answered %d, want 404", w.Code)
	}
}

func TestProxyPromptBodyLimit(t *testing.T) {
	f, srv := newFakeOc(t)
	f.serverURL = srv.URL
	s := proxyServer(t, f)

	r := httptest.NewRequestWithContext(t.Context(), "POST", "http://"+testHostPort+"/api/oc/session/abc/prompt", nil)
	r.Host = testHostPort
	r.Header.Set("Cookie", cookieFor("8080"))
	r.ContentLength = ocPromptBodyLimit + 1
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	if w.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("a prompt over 20 MiB answered %d, want 413", w.Code)
	}
}

func TestProxyErrorHandler(t *testing.T) {
	// An opencode that does not answer: the port is closed.
	f, srv := newFakeOc(t)
	f.serverURL = srv.URL
	s := proxyServer(t, f)
	srv.Close() // the fake is gone

	r := httptest.NewRequestWithContext(t.Context(), "GET", "http://"+testHostPort+"/api/oc/project", nil)
	r.Host = testHostPort
	r.Header.Set("Cookie", cookieFor("8080"))
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	if w.Code != http.StatusBadGateway {
		t.Fatalf("answered %d, want 502", w.Code)
	}
	var body map[string]string
	decodeJSON(t, w.Body.String(), &body)
	if body["error"] != "opencode doesn't answer" {
		t.Errorf("502 body = %v", body)
	}
}

func TestProxyStreamsEventsOneByOne(t *testing.T) {
	f, srv := newFakeOc(t)
	f.release = make(chan struct{})
	srvURL := srv.URL

	p := newOcProxy(srvURL, "ocpass", nil)
	ts := httptest.NewServer(http.HandlerFunc(p.serve))
	defer ts.Close()

	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, ts.URL+"/api/oc/event", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	// The client reads the first event; the fake waits on the channel
	// before sending the second, so reading the first proves it arrived
	// event by event, without waiting for the stream to end.
	scanner := bufio.NewScanner(resp.Body)
	read := make(chan string, 8)
	go func() {
		for scanner.Scan() {
			read <- scanner.Text()
		}
		close(read)
	}()
	// nextEvent skips the "data:" lines and answers with the next
	// "event:" line.
	nextEvent := func() string {
		t.Helper()
		for {
			line, ok := <-read
			if !ok {
				t.Fatal("the stream ended before the second event")
			}
			if strings.HasPrefix(line, "event: ") {
				return line
			}
		}
	}
	if line := nextEvent(); line != "event: one" {
		t.Errorf("first event = %q, want %q", line, "event: one")
	}

	// The second event has not been sent yet: the fake is still waiting.
	f.mu.Lock()
	sent := f.sentSecond
	f.mu.Unlock()
	if sent {
		t.Error("the second event was sent before the channel was released")
	}
	close(f.release)

	if line := nextEvent(); line != "event: two" {
		t.Errorf("second event = %q, want %q", line, "event: two")
	}
}
