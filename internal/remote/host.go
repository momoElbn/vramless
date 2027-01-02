package remote

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"sync"
	"sync/atomic"
	"time"
)

// maxStrangers is how many connections computers that aren't paired may hold.
const maxStrangers = 32

// Host lets the paired computers in. It listens on this computer's private
// addresses while the book says so.
type Host struct {
	shelf   *Shelf
	handler http.Handler // what a paired computer may ask; GuestOf says which asks
	version string
	log     *slog.Logger

	addresses func() []netip.Addr // ownAddresses; the tests' own
	port      string              // Port; the tests' own
	every     time.Duration       // between two looks at the addresses

	pairing pairing
	poke    chan struct{}
	always  atomic.Bool // `vramless host` listens whatever the book says

	mu      sync.Mutex
	open    map[netip.Addr]net.Listener
	problem string
	lines   map[*line]struct{}
	guests  map[string]*guest // by id: those that were here since the start
}

type guest struct {
	seen  time.Time
	pages []string // to open on that computer
}

// line is one connection.
type line struct {
	net.Conn
	host *Host
	who  atomic.Pointer[string] // the paired computer's id, once it said who it is
	once sync.Once
}

func (l *line) Close() error {
	l.once.Do(func() {
		l.host.mu.Lock()
		delete(l.host.lines, l)
		l.host.mu.Unlock()
	})
	return l.Conn.Close()
}

// NewHost serves handler to the computers paired in shelf.
func NewHost(shelf *Shelf, version string, handler http.Handler, log *slog.Logger) *Host {
	return &Host{shelf: shelf, handler: handler, version: version, log: log, addresses: ownAddresses, port: Port, every: 10 * time.Second,
		poke: make(chan struct{}, 1), open: map[netip.Addr]net.Listener{}, lines: map[*line]struct{}{}, guests: map[string]*guest{}}
}

// Always makes it listen also while the book says no, until Turn(false).
func (h *Host) Always() { h.always.Store(true) }

// OnlyHere makes it listen on this computer's own 127.0.0.1 and a free port
// instead: for tests with both ends on one computer.
func (h *Host) OnlyHere() {
	h.addresses, h.port = func() []netip.Addr { return []netip.Addr{netip.AddrFrom4([4]byte{127, 0, 0, 1})} }, "0"
	h.every = 50 * time.Millisecond
}

// Letting reports whether paired computers may come in.
func (h *Host) Letting() bool {
	b, err := h.shelf.Get()
	return err == nil && h.lets(b)
}

func (h *Host) lets(b Book) bool { return b.On || h.always.Load() }

// Look has Run look at the book now.
func (h *Host) Look() {
	select {
	case h.poke <- struct{}{}:
	default: // it is about to
	}
}

// Run listens until ctx is done. A computer's addresses change as it moves
// between networks, so it looks again now and then.
func (h *Host) Run(ctx context.Context) {
	srv := &http.Server{
		Handler:           h,
		ReadHeaderTimeout: 10 * time.Second, // also the handshake's
		IdleTimeout:       2 * time.Minute,
		MaxHeaderBytes:    64 << 10,
		TLSNextProto:      map[string]func(*http.Server, *tls.Conn, http.Handler){}, // no HTTP/2: the terminal is a WebSocket
		ErrorLog:          slog.NewLogLogger(h.log.Handler(), slog.LevelDebug),
		BaseContext:       func(net.Listener) context.Context { return ctx },
		ConnContext: func(ctx context.Context, c net.Conn) context.Context {
			if t, ok := c.(*tls.Conn); ok {
				if l, ok := t.NetConn().(*line); ok {
					return context.WithValue(ctx, lineKey{}, l)
				}
			}
			return ctx
		},
	}
	defer func() {
		_ = srv.Close()
		h.cut(func(string) bool { return true })
	}()
	tick := time.NewTicker(h.every)
	defer tick.Stop()
	for {
		h.listen(ctx, srv)
		select {
		case <-ctx.Done():
			h.close(nil)
			return
		case <-tick.C:
		case <-h.poke:
		}
	}
}

type lineKey struct{}

// listen opens the addresses that should be open, and closes the others.
func (h *Host) listen(ctx context.Context, srv *http.Server) {
	b, err := h.shelf.Get()
	if err != nil {
		h.say(err)
		h.close(nil)
		return
	}
	// A computer removed by another process, such as `vramless host --uninstall`.
	h.cut(func(id string) bool { _, ok := find(b.Guests, id); return !ok })
	if !h.lets(b) {
		h.pairing.close()
		h.say(nil)
		h.close(nil)
		h.cut(func(string) bool { return true })
		return
	}
	want := h.addresses()
	h.close(want)
	var failed error
	for _, a := range want {
		h.mu.Lock()
		_, there := h.open[a]
		h.mu.Unlock()
		if there {
			continue
		}
		key, err := h.shelf.key()
		if err != nil {
			h.say(err)
			return
		}
		cert, err := certificate(key)
		if err != nil {
			h.say(err)
			return
		}
		ln, err := new(net.ListenConfig).Listen(ctx, "tcp", net.JoinHostPort(a.String(), h.port))
		if err != nil {
			failed = err // another address may work
			continue
		}
		h.mu.Lock()
		h.open[a] = ln
		h.mu.Unlock()
		go func() { _ = srv.Serve(tls.NewListener(&door{ln, h}, hostTLS(cert))) }() // it ends with its listener
	}
	h.mu.Lock()
	some := len(h.open) > 0
	h.mu.Unlock()
	switch {
	case some:
		h.say(nil)
	case failed != nil:
		h.log.Warn("other computers can't connect", slog.String("error", failed.Error()))
		h.say(errors.New("port " + h.port + " can't be opened on this computer: is another Vramless using it?"))
	default:
		h.say(errors.New("this computer isn't on a private network"))
	}
}

func (h *Host) say(err error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.problem = ""
	if err != nil {
		h.problem = err.Error()
	}
}

// close ends the listeners on addresses that aren't in keep.
func (h *Host) close(keep []netip.Addr) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for a, ln := range h.open {
		if !slices.Contains(keep, a) {
			_ = ln.Close()
			delete(h.open, a)
		}
	}
}

// cut ends the connections of the paired computers that gone names.
func (h *Host) cut(gone func(id string) bool) {
	h.mu.Lock()
	var over []*line
	for l := range h.lines {
		if who := l.who.Load(); who != nil && gone(*who) {
			over = append(over, l)
		}
	}
	h.mu.Unlock()
	for _, l := range over { // Close takes the lock
		_ = l.Close()
	}
}

// door is a listener that lets only private addresses in, and few strangers.
type door struct {
	net.Listener
	host *Host
}

func (d *door) Accept() (net.Conn, error) {
	for {
		c, err := d.Listener.Accept()
		if err != nil {
			return nil, err
		}
		l := &line{Conn: c, host: d.host}
		if !mayCall(addrOf(c.RemoteAddr())) || !d.host.admit(l) {
			_ = c.Close()
			continue
		}
		if t, ok := c.(*net.TCPConn); ok {
			_ = t.SetKeepAliveConfig(keepAlive)
		}
		return l, nil
	}
}

// keepAlive finds out soon that a laptop was closed.
var keepAlive = net.KeepAliveConfig{Enable: true, Idle: 10 * time.Second, Interval: 5 * time.Second, Count: 3}

func (h *Host) admit(l *line) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	strangers := 0
	for x := range h.lines {
		if x.who.Load() == nil {
			strangers++
		}
	}
	if strangers >= maxStrangers {
		return false
	}
	h.lines[l] = struct{}{}
	return true
}

type guestKey struct{}

// GuestOf is the id of the paired computer that asks; empty for this one.
func GuestOf(ctx context.Context) string {
	id, _ := ctx.Value(guestKey{}).(string)
	return id
}

// WithGuest is what Host does to a paired computer's request; for tests.
func WithGuest(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, guestKey{}, id)
}

// Hello is what a host says of itself, every few seconds.
type Hello struct {
	Name      string   `json:"name"`
	Version   string   `json:"version"`
	Addresses []string `json:"addresses"`
	Pages     []string `json:"pages,omitempty"` // to open on the other computer: a sign-in's
}

func (h *Host) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.TLS == nil {
		refuse(w, http.StatusForbidden, errors.New("no key"))
		return
	}
	spki, err := peerKey(*r.TLS)
	if err != nil {
		w.Header().Set("Connection", "close")
		refuse(w, http.StatusForbidden, err)
		return
	}
	if r.URL.Path == "/pair" && r.Method == http.MethodPost {
		h.pair(w, r, spki)
		return
	}
	who := Computer{Key: publicKey(spki)}
	id := who.ID()
	paired := func() bool {
		b, err := h.shelf.Get()
		if err != nil {
			return false
		}
		c, ok := find(b.Guests, id)
		return ok && c.Key == who.Key && h.lets(b)
	}
	if !paired() {
		w.Header().Set("Connection", "close")
		refuse(w, http.StatusForbidden, errUnpaired)
		return
	}
	if l, ok := r.Context().Value(lineKey{}).(*line); ok {
		l.who.Store(&id)
		if !paired() { // removed just now: cut may have missed this connection
			_ = l.Close()
			return
		}
	}
	h.saw(id)
	if r.URL.Path == "/hello" {
		writeJSON(w, http.StatusOK, h.hello(id))
		return
	}
	h.handler.ServeHTTP(w, r.WithContext(WithGuest(r.Context(), id)))
}

// errUnpaired is what a computer hears that this one doesn't know, or no longer.
var errUnpaired = errors.New("this computer isn't paired")

func refuse(w http.ResponseWriter, code int, err error) {
	writeJSON(w, code, map[string]any{"error": err.Error(), "unpaired": errors.Is(err, errUnpaired)})
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v) // the other side may be gone
}

// pairAsk and pairAnswer are the two halves of a pairing.
type pairAsk struct {
	Name  string `json:"name"`
	Proof []byte `json:"proof"`
}

type pairAnswer struct {
	Hello
	Proof []byte `json:"proof"`
}

func (h *Host) pair(w http.ResponseWriter, r *http.Request, guest []byte) {
	w.Header().Set("Connection", "close")
	_ = http.NewResponseController(w).SetReadDeadline(time.Now().Add(10 * time.Second))
	var in pairAsk
	if err := json.NewDecoder(io.LimitReader(r.Body, 4<<10)).Decode(&in); err != nil {
		refuse(w, http.StatusBadRequest, errors.New("that isn't a pairing"))
		return
	}
	key, err := h.shelf.key()
	if err != nil {
		refuse(w, http.StatusInternalServerError, err)
		return
	}
	own, err := spkiOf(key)
	if err != nil {
		refuse(w, http.StatusInternalServerError, err)
		return
	}
	line, err := lineOf(r.TLS)
	if err != nil {
		refuse(w, http.StatusBadRequest, err)
		return
	}
	proof, err := h.pairing.use(line, guest, own, in.Proof)
	if err != nil {
		h.log.Warn("a computer didn't pair", slog.String("from", r.RemoteAddr), slog.String("error", err.Error()))
		refuse(w, http.StatusForbidden, err)
		return
	}
	c := Computer{Name: cleanName(in.Name), Key: publicKey(guest), Seen: time.Now()}
	if err := h.shelf.Change(func(b *Book) { b.Guests = put(b.Guests, c) }); err != nil {
		refuse(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, pairAnswer{Hello: h.hello(""), Proof: proof})
}

func (h *Host) hello(id string) Hello {
	v := Hello{Name: ThisName(), Version: h.version, Addresses: h.Addresses()}
	h.mu.Lock()
	defer h.mu.Unlock()
	if g := h.guests[id]; g != nil {
		v.Pages, g.pages = g.pages, nil
	}
	return v
}

// saw remembers when a computer was last here, in the book at most every five
// minutes.
func (h *Host) saw(id string) {
	now := time.Now()
	h.mu.Lock()
	g := h.guests[id]
	if g == nil {
		g = &guest{}
		h.guests[id] = g
	}
	g.seen = now
	h.mu.Unlock()
	b, err := h.shelf.Get()
	if err != nil {
		return
	}
	if c, ok := find(b.Guests, id); !ok || now.Sub(c.Seen) < 5*time.Minute {
		return
	}
	err = h.shelf.Change(func(b *Book) {
		if i := slices.IndexFunc(b.Guests, func(c Computer) bool { return c.ID() == id }); i >= 0 {
			b.Guests[i].Seen = now
		}
	})
	if err != nil {
		h.log.Warn("the time of a visit isn't kept", slog.String("error", err.Error()))
	}
}

// OpenPage has a paired computer open a web page in its own browser.
func (h *Host) OpenPage(id, page string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	g := h.guests[id]
	if g == nil || len(g.pages) >= 4 {
		return errors.New("the page can't be opened on the other computer")
	}
	g.pages = append(g.pages, page)
	return nil
}

// Addresses are where this computer listens.
func (h *Host) Addresses() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := make([]string, 0, len(h.open))
	for a, ln := range h.open {
		_, port, err := net.SplitHostPort(ln.Addr().String())
		if err != nil || port == Port {
			out = append(out, a.String())
		} else {
			out = append(out, net.JoinHostPort(a.String(), port))
		}
	}
	// The home network's own first: it is what a person recognises. IPv6 last.
	rank := func(s string) int {
		a, err := netip.ParseAddr(s)
		switch {
		case err != nil || a.Is4() && !shared.Contains(a):
			return 0
		case a.Is4():
			return 1
		}
		return 2
	}
	slices.SortFunc(out, func(a, b string) int {
		if d := rank(a) - rank(b); d != 0 {
			return d
		}
		if a < b {
			return -1
		}
		return 1
	})
	return out
}

// GuestState is a paired computer as the interface shows it.
type GuestState struct {
	ID   string    `json:"id"`
	Name string    `json:"name"`
	Seen time.Time `json:"seen"`
	Here bool      `json:"here,omitempty"` // it is connected now
}

// HostState is GET /api/app/host.
type HostState struct {
	On        bool         `json:"on"`
	Name      string       `json:"name"`
	Addresses []string     `json:"addresses"`
	Ways      []Way        `json:"ways"` // those of them to give to a person
	Code      string       `json:"code,omitempty"`
	Until     *time.Time   `json:"until,omitempty"`
	Paired    []GuestState `json:"paired"`
	Problem   string       `json:"problem,omitempty"`
}

// State is where things are.
func (h *Host) State() (HostState, error) {
	b, err := h.shelf.Get()
	if err != nil {
		return HostState{}, err
	}
	at := h.Addresses()
	v := HostState{On: h.lets(b), Name: ThisName(), Addresses: at, Ways: WaysOf(at), Paired: []GuestState{}}
	if code, until := h.pairing.get(); code != "" {
		v.Code, v.Until = code, &until
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if v.On {
		v.Problem = h.problem
	}
	here := map[string]bool{}
	for l := range h.lines {
		if who := l.who.Load(); who != nil {
			here[*who] = true
		}
	}
	for _, c := range b.Guests {
		g := GuestState{ID: c.ID(), Name: c.Name, Seen: c.Seen, Here: here[c.ID()]}
		if now := h.guests[g.ID]; now != nil && now.seen.After(g.Seen) {
			g.Seen = now.seen
		}
		v.Paired = append(v.Paired, g)
	}
	return v, nil
}

// Turn lets the paired computers in, or no longer.
func (h *Host) Turn(on bool) error {
	if err := h.shelf.Change(func(b *Book) { b.On = on }); err != nil {
		return err
	}
	if !on {
		h.always.Store(false)
		h.pairing.close()
		h.close(nil)
		h.cut(func(string) bool { return true })
	}
	h.Look()
	return nil
}

// Code opens a new code, in the place of the one before.
func (h *Host) Code() (string, time.Time, error) { return h.pairing.open() }

// Forget ends a pairing, and the computer's connections at once.
func (h *Host) Forget(id string) error {
	if err := h.shelf.Change(func(b *Book) { b.Guests = drop(b.Guests, id) }); err != nil {
		return err
	}
	h.cut(func(x string) bool { return x == id })
	h.mu.Lock()
	delete(h.guests, id)
	h.mu.Unlock()
	return nil
}
