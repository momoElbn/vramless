package remote

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httptrace"
	"net/netip"
	"net/textproto"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/momoElbn/vramless/internal/private"
)

var quiet = slog.New(slog.DiscardHandler)

// shelfDir is a folder for a book. What a host or a guest does in the background
// may still open the book's lock for a moment after it was stopped. Windows then
// refuses to delete the folder, so t.TempDir would fail the test.
func shelfDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "vramless-remote")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { eventually(t, "the book's folder is deleted", func() bool { return os.RemoveAll(dir) == nil }) })
	return dir
}

// newTestHost is a host on this computer's own address, listening.
func newTestHost(t *testing.T, handler http.HandlerFunc) *Host {
	t.Helper()
	if handler == nil {
		handler = func(w http.ResponseWriter, r *http.Request) { fmt.Fprintf(w, "hello %s", GuestOf(r.Context())) }
	}
	h, stop := runHost(t, NewShelf(shelfDir(t)), "0", handler)
	t.Cleanup(stop)
	return h
}

func runHost(t *testing.T, shelf *Shelf, port string, handler http.Handler) (*Host, func()) {
	t.Helper()
	h := NewHost(shelf, "v9.9.9", handler, quiet)
	h.addresses = func() []netip.Addr { return []netip.Addr{netip.MustParseAddr("127.0.0.1")} }
	h.port, h.every = port, 20*time.Millisecond
	if err := h.Turn(true); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	ctx, cancel := context.WithCancel(context.WithoutCancel(t.Context()))
	go func() { defer close(done); h.Run(ctx) }()
	eventually(t, "the host listens", func() bool { return len(h.Addresses()) == 1 })
	return h, func() { cancel(); <-done }
}

func newTestGuest(t *testing.T) *Guest {
	t.Helper()
	g := NewGuest(t.Context(), NewShelf(shelfDir(t)), quiet)
	g.beat = 20 * time.Millisecond
	t.Cleanup(func() { _ = g.connect("") })
	return g
}

func eventually(t *testing.T, what string, is func() bool) {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		if is() {
			return
		}
	}
	t.Fatalf("not in time: %s", what)
}

func paired(t *testing.T, h *Host, g *Guest) Computer {
	t.Helper()
	code, _, err := h.Code()
	if err != nil {
		t.Fatal(err)
	}
	c, err := g.Pair(t.Context(), h.Addresses()[0], strings.ToLower(code))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// get asks the host one thing the way the window's calls go.
func get(l *Link, path string) (int, string) {
	w := httptest.NewRecorder()
	r := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "http://127.0.0.1:1"+path, nil)
	r.Header.Set("Cookie", "vramless_app_1=secret")
	l.ServeHTTP(w, r)
	return w.Code, w.Body.String()
}

func TestAPairedComputerIsLetIn(t *testing.T) {
	t.Parallel()
	h := newTestHost(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Set-Cookie", "a=b")
		w.Header().Set("Content-Security-Policy", "default-src *")
		w.Header().Set("X-Kept", "yes")
		fmt.Fprintf(w, "%s %q", GuestOf(r.Context()), r.Header.Get("Cookie")) //nolint:gosec // G705: a test's answer
	})
	g := newTestGuest(t)
	c := paired(t, h, g)
	st, err := h.State()
	if err != nil || len(st.Paired) != 1 || st.Code != "" {
		t.Fatalf("the host's state: %+v %v", st, err)
	}
	if err := g.Use(c.ID()); err != nil {
		t.Fatal(err)
	}
	l := g.Active()
	eventually(t, "connected", func() bool { return l.State() == Connected })
	if l.Version() != "v9.9.9" {
		t.Errorf("version %q", l.Version())
	}
	w := httptest.NewRecorder()
	r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "http://127.0.0.1:1/api/app/info", nil)
	r.Header.Set("Cookie", "vramless_app_1=secret")
	l.ServeHTTP(w, r)
	if want := st.Paired[0].ID + ` ""`; w.Body.String() != want {
		t.Errorf("the host heard %q, want %q: the window's cookie is only for its own server", w.Body.String(), want)
	}
	if w.Header().Get("Set-Cookie") != "" || w.Header().Get("Content-Security-Policy") != "" || w.Header().Get("X-Kept") != "yes" {
		t.Errorf("headers from the host: %v", w.Header())
	}
	// The next start of the app shows the same computer.
	again := NewGuest(t.Context(), g.shelf, quiet)
	again.Start()
	if again.Active() == nil {
		t.Error("the host in use isn't remembered")
	}
	_ = again.connect("")
	for _, dir := range []string{filepath.Dir(h.shelf.path), filepath.Dir(g.shelf.path)} {
		if err := private.Check(filepath.Join(dir, "host.json")); err != nil {
			t.Error(err)
		}
	}
}

// ask is a request with a key of its own, or none.
func ask(t *testing.T, h *Host, shelf *Shelf, method, path, body string) (int, string, error) {
	t.Helper()
	cfg := &tls.Config{InsecureSkipVerify: true, MinVersion: tls.VersionTLS12} //nolint:gosec // G402: the test plays a stranger
	if shelf != nil {
		key, err := shelf.key()
		if err != nil {
			t.Fatal(err)
		}
		cert, err := certificate(key)
		if err != nil {
			t.Fatal(err)
		}
		cfg.Certificates = []tls.Certificate{cert}
	}
	tr := &http.Transport{TLSClientConfig: cfg}
	defer tr.CloseIdleConnections()
	req, err := http.NewRequestWithContext(t.Context(), method, "https://"+h.Addresses()[0]+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	resp, err := tr.RoundTrip(req)
	if err != nil {
		return 0, "", err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(data), nil
}

// What a host says is data for the page. It can't be a page or a script on this
// computer's own address, or change what this computer's server says of its own.
func TestAHostsAnswersAreOnlyData(t *testing.T) {
	t.Parallel()
	h := newTestHost(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Set-Cookie", "early=1")
		w.WriteHeader(http.StatusEarlyHints)
		w.Header().Set("Content-Type", r.URL.Query().Get("type"))
		_, _ = io.WriteString(w, "<script>1</script>")
	})
	g := newTestGuest(t)
	if err := g.Use(paired(t, h, g).ID()); err != nil {
		t.Fatal(err)
	}
	l := g.Active()
	eventually(t, "connected", func() bool { return l.State() == Connected })
	front := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", "default-src 'self'")
		l.ServeHTTP(w, r)
	}))
	defer front.Close()
	for sent, want := range map[string]string{"text/html": "text/plain; charset=utf-8", "text/javascript": "text/plain; charset=utf-8", "": "text/plain; charset=utf-8", "application/json": "application/json", "text/event-stream": "text/event-stream"} {
		early := false
		ctx := httptrace.WithClientTrace(t.Context(), &httptrace.ClientTrace{Got1xxResponse: func(int, textproto.MIMEHeader) error { early = true; return nil }})
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, front.URL+"/api/x?type="+sent, nil)
		resp, err := front.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if got := resp.Header.Get("Content-Type"); got != want {
			t.Errorf("%q came as %q", sent, got)
		}
		if early || resp.Header.Get("Set-Cookie") != "" || resp.Header.Get("Content-Security-Policy") != "default-src 'self'" {
			t.Errorf("early %v, headers %v", early, resp.Header)
		}
	}
}

func TestStrangersGetNothing(t *testing.T) {
	t.Parallel()
	asked := false
	h := newTestHost(t, func(http.ResponseWriter, *http.Request) { asked = true })
	paired(t, h, newTestGuest(t)) // someone else is
	if code, _, err := ask(t, h, nil, http.MethodGet, "/api/app/info", ""); err == nil {
		t.Errorf("no key: answered %d", code)
	}
	for _, path := range []string{"/hello", "/api/app/info", "/api/oc/session", "/"} {
		code, body, err := ask(t, h, NewShelf(shelfDir(t)), http.MethodGet, path, "")
		if err != nil || code != http.StatusForbidden || !strings.Contains(body, `"unpaired":true`) {
			t.Errorf("%s with another key: %d %s %v", path, code, body, err)
		}
	}
	if asked {
		t.Error("a stranger's request reached the app")
	}
	// Plain HTTP, as a browser on the network would try.
	c, err := new(net.Dialer).DialContext(t.Context(), "tcp", h.Addresses()[0])
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	fmt.Fprint(c, "GET /hello HTTP/1.1\r\nHost: x\r\n\r\n")
	if data, _ := io.ReadAll(c); bytes.Contains(data, []byte("200 OK")) {
		t.Errorf("plain HTTP was answered: %q", data)
	}
}

func TestARemovedComputerIsCutOff(t *testing.T) {
	t.Parallel()
	started, over := make(chan struct{}), make(chan struct{})
	h := newTestHost(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_ = http.NewResponseController(w).Flush()
		close(started)
		<-r.Context().Done() // like the events, it never ends by itself
		close(over)
	})
	g := newTestGuest(t)
	c := paired(t, h, g)
	if err := g.Use(c.ID()); err != nil {
		t.Fatal(err)
	}
	l := g.Active()
	eventually(t, "connected", func() bool { return l.State() == Connected })
	srv := httptest.NewServer(l)
	defer srv.Close()
	resp, err := srv.Client().Get(srv.URL + "/api/oc/event") //nolint:noctx // it ends with the server
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	<-started
	st, _ := h.State()
	if err := h.Forget(st.Paired[0].ID); err != nil {
		t.Fatal(err)
	}
	if err := within(over); err != nil {
		t.Fatal("the open connection went on:", err)
	}
	if _, err := io.ReadAll(resp.Body); err == nil {
		t.Log("the answer ended") // cut, or ended: both are over
	}
	eventually(t, "it hears that it isn't paired", func() bool { return l.State() == Unpaired })
	for range 200 { // over several hellos: none of them cuts a question off
		if code, _ := get(l, "/api/app/info"); code != http.StatusForbidden {
			t.Fatalf("a removed computer got %d", code)
		}
	}
}

func within(done <-chan struct{}) error {
	select {
	case <-done:
		return nil
	case <-time.After(10 * time.Second):
		return errors.New("not in 10 s")
	}
}

func TestTheSwitchCutsEveryoneOff(t *testing.T) {
	t.Parallel()
	h := newTestHost(t, nil)
	g := newTestGuest(t)
	c := paired(t, h, g)
	if err := g.Use(c.ID()); err != nil {
		t.Fatal(err)
	}
	l := g.Active()
	eventually(t, "connected", func() bool { return l.State() == Connected })
	// Another process turns it off: `vramless host --uninstall`.
	if err := NewShelf(filepath.Dir(h.shelf.path)).Change(func(b *Book) { b.On = false }); err != nil {
		t.Fatal(err)
	}
	eventually(t, "it stops listening", func() bool { return len(h.Addresses()) == 0 })
	eventually(t, "the other side notices", func() bool { return l.State() == Connecting })
	if code, body := get(l, "/api/app/info"); code != http.StatusBadGateway || !strings.Contains(body, `"away":true`) {
		t.Errorf("while it is away: %d %s", code, body)
	}
}

func TestCodes(t *testing.T) {
	t.Parallel()
	h := newTestHost(t, nil)
	g := newTestGuest(t)
	at := h.Addresses()[0]
	try := func(code string) error {
		_, err := g.Pair(t.Context(), at, code)
		return err
	}
	const wrong = "0000-0000-0000-0000"
	if err := try(wrong); !errors.Is(err, errNoCode) {
		t.Errorf("no code is open: %v", err)
	}
	if err := try("123"); err == nil {
		t.Error("a short code was taken")
	}

	// Used once.
	code, _, _ := h.Code()
	if err := try(code); err != nil {
		t.Fatal(err)
	}
	if err := try(code); !errors.Is(err, errNoCode) {
		t.Errorf("a used code: %v", err)
	}

	// Five wrong ones end it.
	code, _, _ = h.Code()
	for i := range codeTries {
		if err := try(wrong); !errors.Is(err, errWrongCode) {
			t.Errorf("wrong code %d: %v", i+1, err)
		}
	}
	if err := try(code); !errors.Is(err, errNoCode) {
		t.Errorf("the right code after five wrong ones: %v", err)
	}

	// Ten minutes.
	code, _, _ = h.Code()
	h.pairing.mu.Lock()
	h.pairing.now = func() time.Time { return time.Now().Add(codeLasts) }
	h.pairing.mu.Unlock()
	if err := try(code); !errors.Is(err, errNoCode) {
		t.Errorf("an old code: %v", err)
	}
	if b, _ := h.shelf.Get(); len(b.Guests) != 1 {
		t.Errorf("%d computers are paired, want the one with the right code", len(b.Guests))
	}
}

func TestCodesAreReadAsMeant(t *testing.T) {
	t.Parallel()
	seen := map[string]bool{}
	for range 100 {
		code, err := newCode()
		if err != nil {
			t.Fatal(err)
		}
		if len(code) != 19 || len(plainCode(code)) != codeLength || seen[code] {
			t.Fatalf("code %q", code)
		}
		seen[code] = true
	}
	if got := plainCode(" o1il-abcd efgh/jkmn "); got != "0111ABCDEFGHJKMN" {
		t.Errorf("read as %q", got)
	}
}

// A computer in the middle has a connection to each side, and passes on what
// they say. Neither side pairs with it.
func TestAComputerInTheMiddleIsFoundOut(t *testing.T) {
	t.Parallel()
	h := newTestHost(t, nil)
	middle := NewShelf(shelfDir(t))
	key, err := middle.key()
	if err != nil {
		t.Fatal(err)
	}
	cert, err := certificate(key)
	if err != nil {
		t.Fatal(err)
	}
	pass := func(change func(status int, body []byte) (int, []byte)) string {
		ln, err := tls.Listen("tcp", "127.0.0.1:0", hostTLS(cert))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = ln.Close() })
		go func() {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			defer c.Close()
			req, err := http.ReadRequest(bufio.NewReader(c))
			if err != nil {
				return
			}
			ask, _ := io.ReadAll(req.Body)
			status, body := http.StatusOK, []byte(nil)
			if change == nil {
				up, err := tls.Dial("tcp", h.Addresses()[0], guestTLS(cert, "")) //nolint:noctx // ends with the test
				if err != nil {
					return
				}
				defer up.Close()
				on, _ := http.NewRequest(http.MethodPost, "https://vramless/pair", bytes.NewReader(ask)) //nolint:noctx // as above
				_ = on.Write(up)
				resp, err := http.ReadResponse(bufio.NewReader(up), on)
				if err != nil {
					return
				}
				defer resp.Body.Close()
				status = resp.StatusCode
				body, _ = io.ReadAll(resp.Body)
			} else {
				status, body = change(status, ask)
			}
			fmt.Fprintf(c, "HTTP/1.1 %d X\r\nContent-Length: %d\r\n\r\n%s", status, len(body), body)
		}()
		return ln.Addr().String()
	}
	g := newTestGuest(t)
	code, _, _ := h.Code()
	if _, err := g.Pair(t.Context(), pass(nil), code); err == nil {
		t.Error("paired through a computer in the middle")
	}
	// One that says yes by itself, with the proof it was sent.
	if _, err := g.Pair(t.Context(), pass(func(_ int, ask []byte) (int, []byte) {
		var in pairAsk
		_ = json.Unmarshal(ask, &in)
		out, _ := json.Marshal(pairAnswer{Hello: Hello{Name: "yes"}, Proof: in.Proof})
		return http.StatusOK, out
	}), code); err == nil || !strings.Contains(err.Error(), "doesn't know the code") {
		t.Errorf("a computer without the code: %v", err)
	}
	if b, _ := h.shelf.Get(); len(b.Guests) != 0 {
		t.Errorf("the host paired with %+v", b.Guests)
	}
	if b, _ := g.shelf.Get(); len(b.Hosts) != 0 {
		t.Errorf("the other side paired with %+v", b.Hosts)
	}
}

// Another computer at the host's address, with another key, hears nothing: not
// even which computer asks.
func TestAnotherComputerAtTheHostsAddress(t *testing.T) {
	t.Parallel()
	g := newTestGuest(t)
	c := paired(t, newTestHost(t, nil), g)
	other := newTestHost(t, func(http.ResponseWriter, *http.Request) { t.Error("it was asked something") })
	c.Addresses = other.Addresses()
	if _, err := g.reach(t.Context(), c); !errors.Is(err, errOtherKey) {
		t.Errorf("another key: %v", err)
	}
}

func TestOnlyPrivateAddresses(t *testing.T) {
	t.Parallel()
	for address, want := range map[string]bool{
		"192.168.1.20": true, "10.0.0.5": true, "172.16.3.4": true, "100.101.102.103": true, "fd7a:115c:a1e0::1": true, "::ffff:192.168.1.2": true,
		"8.8.8.8": false, "172.32.0.1": false, "100.128.0.1": false, "2001:4860:4860::8888": false, "169.254.169.254": false, "0.0.0.0": false, "::": false, "127.0.0.1": false, "::ffff:8.8.8.8": false,
	} {
		if got := Private(netip.MustParseAddr(address)); got != want {
			t.Errorf("Private(%s) = %v", address, got)
		}
	}
	g := newTestGuest(t)
	for _, address := range []string{"8.8.8.8", "[2001:4860:4860::8888]", "1.1.1.1:443", "169.254.169.254"} {
		if _, err := g.Pair(t.Context(), address, "0000-0000-0000-0000"); !errors.Is(err, errPublic) {
			t.Errorf("%s: %v", address, err)
		}
	}
	network := func(s string) net.Addr {
		ip, n, err := net.ParseCIDR(s)
		if err != nil {
			t.Fatal(err)
		}
		return &net.IPNet{IP: ip, Mask: n.Mask}
	}
	got := fmt.Sprint(privateOf([]net.Addr{network("127.0.0.1/8"), network("203.0.113.9/24"), network("192.168.1.20/24"),
		network("100.101.102.103/32"), network("100.70.0.9/10"), network("fe80::1/64"), network("2001:db8::1/64"), network("fd00::7/64")}))
	if want := "[192.168.1.20/24 100.101.102.103/32 fd00::7/64]"; got != want {
		t.Errorf("listens on %s, want %s", got, want)
	}
}

// A connection from a public address is closed before anything is read.
func TestADoorRefusesPublicAddresses(t *testing.T) {
	t.Parallel()
	h := NewHost(NewShelf(shelfDir(t)), "", nil, quiet)
	public := &fakeConn{from: &net.TCPAddr{IP: net.ParseIP("203.0.113.9"), Port: 1}}
	home := &fakeConn{from: &net.TCPAddr{IP: net.ParseIP("192.168.1.9"), Port: 1}}
	d := &door{&fakeListener{conns: []net.Conn{public, home}}, h}
	c, err := d.Accept()
	if err != nil {
		t.Fatal(err)
	}
	if c.(*line).Conn != home || !public.closed {
		t.Error("the public address was let in")
	}
	// Strangers can't take every place.
	list := &fakeListener{}
	for range maxStrangers + 5 {
		list.conns = append(list.conns, &fakeConn{from: home.from})
	}
	d = &door{list, NewHost(NewShelf(shelfDir(t)), "", nil, quiet)}
	in := 0
	for {
		if _, err := d.Accept(); err != nil {
			break
		}
		in++
	}
	if in != maxStrangers {
		t.Errorf("%d strangers were let in", in)
	}
}

type fakeListener struct{ conns []net.Conn }

func (l *fakeListener) Accept() (net.Conn, error) {
	if len(l.conns) == 0 {
		return nil, net.ErrClosed
	}
	c := l.conns[0]
	l.conns = l.conns[1:]
	return c, nil
}
func (l *fakeListener) Close() error   { return nil }
func (l *fakeListener) Addr() net.Addr { return nil }

type fakeConn struct {
	net.Conn
	from   net.Addr
	closed bool
}

func (c *fakeConn) RemoteAddr() net.Addr { return c.from }
func (c *fakeConn) Close() error         { c.closed = true; return nil }

// The host goes away and comes back at the same address: the window's next
// request goes through, without anyone doing anything.
func TestTheLineComesBack(t *testing.T) {
	t.Parallel()
	ok := http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})
	h, stop := runHost(t, NewShelf(shelfDir(t)), "0", ok)
	g := newTestGuest(t)
	c := paired(t, h, g)
	if err := g.Use(c.ID()); err != nil {
		t.Fatal(err)
	}
	l := g.Active()
	eventually(t, "connected", func() bool { return l.State() == Connected })
	_, port, err := net.SplitHostPort(h.Addresses()[0])
	if err != nil {
		t.Fatal(err)
	}
	stop()
	eventually(t, "the drop is noticed", func() bool { return l.State() == Connecting })
	if code, body := get(l, "/x"); code != http.StatusBadGateway || !strings.Contains(body, `"away":true`) {
		t.Errorf("while it is away: %d %s", code, body)
	}
	_, stop = runHost(t, h.shelf, port, ok)
	t.Cleanup(stop)
	eventually(t, "it is back", func() bool { return l.State() == Connected })
	if code, _ := get(l, "/x"); code != http.StatusOK {
		t.Errorf("after it came back: %d", code)
	}
}

func TestPagesOpenOnTheOtherComputer(t *testing.T) {
	t.Parallel()
	h := newTestHost(t, nil)
	g := newTestGuest(t)
	pages := make(chan string, 1)
	g.OpenPage = func(p string) { pages <- p }
	c := paired(t, h, g)
	if err := g.Use(c.ID()); err != nil {
		t.Fatal(err)
	}
	eventually(t, "connected", func() bool { return g.Active().State() == Connected })
	st, _ := h.State()
	if err := h.OpenPage(st.Paired[0].ID, "https://github.com/login/device"); err != nil {
		t.Fatal(err)
	}
	select {
	case p := <-pages:
		if p != "https://github.com/login/device" {
			t.Errorf("opened %q", p)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("no page opened")
	}
}

func TestABrokenBookIsLeftAlone(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "host.json")
	if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	s := NewShelf(dir)
	if _, err := s.Get(); err == nil {
		t.Error("a broken book was read")
	}
	if err := s.Change(func(b *Book) { b.On = true }); err == nil {
		t.Error("a broken book was overwritten")
	}
	if data, _ := os.ReadFile(path); string(data) != "{" {
		t.Errorf("the book is now %q", data)
	}
}

func TestNamesFromTheOtherSideAreCleaned(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{" Desk\x1b[31m\ntop ": "Desk[31mtop", "": "A computer", strings.Repeat("a", 200): strings.Repeat("a", maxName)} {
		if got := cleanName(in); got != want {
			t.Errorf("cleanName(%q) = %q", in, got)
		}
	}
}
