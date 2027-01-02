package remote

import (
	"bufio"
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/http/httputil"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Guest is this computer as the one that uses others.
type Guest struct {
	shelf *Shelf
	log   *slog.Logger
	// OpenPage opens a host's page in this computer's browser; the caller says
	// which are welcome. nil: none are.
	OpenPage func(page string)

	beat time.Duration   // between two hellos
	life context.Context //nolint:containedctx // the app's: a link lives as long, and no request made it

	mu   sync.Mutex
	link *Link                // to the host that the window shows
	lent map[string]*borrowed // by the host's id
}

// NewGuest uses the hosts paired in shelf until life ends.
func NewGuest(life context.Context, shelf *Shelf, log *slog.Logger) *Guest {
	return &Guest{shelf: shelf, log: log, beat: 2 * time.Second, life: life}
}

// dial connects to a host. It must show key, or any while pairing (""). The
// check of the address is on what the name led to.
func (g *Guest) dial(ctx context.Context, address, key string) (*tls.Conn, error) {
	own, err := g.shelf.key()
	if err != nil {
		return nil, err
	}
	cert, err := certificate(own)
	if err != nil {
		return nil, err
	}
	public := false
	d := &net.Dialer{Timeout: 5 * time.Second, KeepAliveConfig: keepAlive, Control: func(_, to string, _ syscall.RawConn) error {
		if a, err := netip.ParseAddrPort(to); err != nil || !mayCall(a.Addr()) {
			public = true
			return errPublic
		}
		return nil
	}}
	c, err := d.DialContext(ctx, "tcp", address)
	if err != nil {
		if public {
			return nil, errPublic
		}
		return nil, err
	}
	t := tls.Client(c, guestTLS(cert, key))
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := t.HandshakeContext(ctx); err != nil {
		_ = c.Close()
		return nil, fmt.Errorf("%w: %w", errOther, err)
	}
	return t, nil
}

// withPort is a typed address with the port hosts listen on.
func withPort(address string) string {
	address = strings.TrimSpace(address)
	if _, _, err := net.SplitHostPort(address); err == nil {
		return address
	}
	return net.JoinHostPort(strings.Trim(address, "[]"), Port)
}

// Pair makes this computer and the host at address know each other. Both prove
// that they know the code over this very connection, so nothing is kept of a
// computer in the middle.
func (g *Guest) Pair(ctx context.Context, address, code string) (Computer, error) {
	code = plainCode(code)
	if len(code) != codeLength {
		return Computer{}, fmt.Errorf("a code has %d letters and digits", codeLength)
	}
	if strings.TrimSpace(address) == "" {
		return Computer{}, errors.New("enter the other computer's address")
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	c, err := g.dial(ctx, withPort(address), "")
	if errors.Is(err, errPublic) {
		return Computer{}, errPublic
	}
	if err != nil {
		g.log.Debug("no host there", slog.String("error", err.Error()))
		return Computer{}, g.whyNot(address, err)
	}
	defer c.Close()
	if end, ok := ctx.Deadline(); ok {
		_ = c.SetDeadline(end)
	}
	cs := c.ConnectionState()
	host, err := peerKey(cs)
	if err != nil {
		return Computer{}, err
	}
	key, err := g.shelf.key()
	if err != nil {
		return Computer{}, err
	}
	own, err := spkiOf(key)
	if err != nil {
		return Computer{}, err
	}
	if bytes.Equal(own, host) {
		return Computer{}, errors.New("that is this computer")
	}
	line, err := lineOf(&cs)
	if err != nil {
		return Computer{}, err
	}
	body, err := json.Marshal(pairAsk{Name: ThisName(), Proof: proofOf(code, "guest", line, own, host)})
	if err != nil {
		return Computer{}, fmt.Errorf("pair: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://vramless/pair", bytes.NewReader(body))
	if err != nil {
		return Computer{}, fmt.Errorf("pair: %w", err)
	}
	if err := req.Write(c); err != nil {
		return Computer{}, errors.New("the other computer hung up. Try again")
	}
	resp, err := http.ReadResponse(bufio.NewReader(c), req)
	if err != nil {
		return Computer{}, errors.New("the other computer hung up. Try again")
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if err != nil {
		return Computer{}, errors.New("the other computer hung up. Try again")
	}
	var out struct {
		pairAnswer
		Error string `json:"error"`
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return Computer{}, errors.New("that isn't a Vramless this one understands. Update both")
	}
	if resp.StatusCode != http.StatusOK {
		// Its words come from a computer nobody has vouched for yet.
		if out.Error == errNoCode.Error() {
			return Computer{}, errNoCode
		}
		return Computer{}, errWrongCode
	}
	if !hmac.Equal(out.Proof, proofOf(code, "host", line, own, host)) {
		return Computer{}, errors.New("the computer that answered doesn't know the code. Nothing was paired")
	}
	h := Computer{Name: cleanName(out.Name), Key: publicKey(host), Addresses: places(append([]string{address}, out.Addresses...))}
	if err := g.shelf.Change(func(b *Book) { b.Hosts = put(b.Hosts, h) }); err != nil {
		return Computer{}, err
	}
	return h, nil
}

// maxPlaces is how many addresses are kept of a host.
const maxPlaces = 8

func places(all []string) []string {
	var out []string
	for _, a := range all {
		if a = withPort(a); len(a) <= 260 && len(out) < maxPlaces && !slices.Contains(out, a) {
			out = append(out, a)
		}
	}
	return out
}

// reach connects to the first of the host's addresses where it answers itself:
// one works at home, another away.
func (g *Guest) reach(ctx context.Context, h Computer) (*tls.Conn, error) {
	if len(h.Addresses) == 0 {
		return nil, errors.New("the computer has no address")
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	type try struct {
		c   *tls.Conn
		err error
	}
	tries := make(chan try, len(h.Addresses))
	for _, a := range h.Addresses {
		go func() {
			c, err := g.dial(ctx, a, h.Key)
			tries <- try{c, err}
		}()
	}
	var last error
	for i := range h.Addresses {
		t := <-tries
		if t.err != nil {
			last = t.err
			continue
		}
		go func() { // the others came too late
			for range len(h.Addresses) - i - 1 {
				if t := <-tries; t.c != nil {
					_ = t.c.Close()
				}
			}
		}()
		return t.c, nil
	}
	return nil, last
}

// The states of a link.
const (
	Connecting = "connecting"
	Connected  = "connected"
	Unpaired   = "unpaired" // the host removed this computer
)

// Link is the line to one host.
type Link struct {
	g     *Guest
	host  Computer
	tr    *http.Transport
	proxy *httputil.ReverseProxy
	stop  context.CancelFunc

	mu    sync.Mutex
	state string
	hello Hello
	conns map[*wire]struct{}
	over  bool // the window shows another computer now
}

// wire is a connection that the link can cut.
type wire struct {
	net.Conn
	link *Link
	once sync.Once
}

func (w *wire) Close() error {
	w.once.Do(func() {
		w.link.mu.Lock()
		delete(w.link.conns, w)
		w.link.mu.Unlock()
	})
	return w.Conn.Close()
}

func (g *Guest) newLink(h Computer) *Link {
	l := &Link{g: g, host: h, state: Connecting, conns: map[*wire]struct{}{}}
	l.tr = &http.Transport{
		DialTLSContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			c, err := g.reach(ctx, l.computer())
			if err != nil {
				return nil, err
			}
			w := &wire{Conn: c, link: l}
			l.mu.Lock()
			defer l.mu.Unlock()
			if l.over {
				_ = c.Close()
				return nil, errors.New("the line is closed")
			}
			l.conns[w] = struct{}{}
			return w, nil
		},
		TLSNextProto:    map[string]func(string, *tls.Conn) http.RoundTripper{}, // HTTP/1.1, for the WebSocket
		IdleConnTimeout: 30 * time.Second,
		MaxIdleConns:    32, MaxIdleConnsPerHost: 32,
		DisableCompression: true,
	}
	l.proxy = &httputil.ReverseProxy{
		Transport:     noInterim{l.tr},
		FlushInterval: -1, // the events come as they happen
		ErrorLog:      slog.NewLogLogger(g.log.Handler(), slog.LevelDebug),
		Rewrite: func(r *httputil.ProxyRequest) {
			r.Out.URL.Scheme, r.Out.URL.Host, r.Out.Host = "https", "vramless", "vramless"
			// The cookie is for this computer's own server, and no other's.
			for _, name := range []string{"Cookie", "Origin", "Referer"} {
				r.Out.Header.Del(name)
			}
		},
		ModifyResponse: func(r *http.Response) error {
			// What this server says about its own page stays as it is.
			for _, name := range []string{"Set-Cookie", "Content-Security-Policy", "Location", "Clear-Site-Data", "Refresh", "X-Content-Type-Options", "Referrer-Policy", "Cache-Control"} {
				r.Header.Del(name)
			}
			// It is data for the page, never a page or a script of its own.
			switch kind, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); kind {
			case "application/json", "text/event-stream":
			default:
				if r.Request != nil && mayShow(r.Request.URL.Path, kind) {
					break
				}
				r.Header.Set("Content-Type", "text/plain; charset=utf-8")
			}
			return nil
		},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			g.log.Debug("the other computer doesn't answer", slog.String("error", err.Error()))
			if r.Context().Err() == nil && l.State() == Connected { // the next hello says whether it was only this call
				l.set(Connecting, nil)
			}
			writeJSON(w, http.StatusBadGateway, map[string]any{"error": l.host.Name + " doesn't answer", "away": true})
		},
	}
	return l
}

// noInterim leaves out what a host sends ahead of its answer (1xx): the proxy
// would pass that on unchecked, and drop this server's own headers with it.
type noInterim struct{ http.RoundTripper }

func (t noInterim) RoundTrip(r *http.Request) (*http.Response, error) {
	return t.RoundTripper.RoundTrip(r.WithContext(untraced{r.Context()}))
}

// untraced hides the proxy's httptrace hooks.
type untraced struct{ context.Context }

func (c untraced) Value(key any) any {
	v := c.Context.Value(key)
	if _, ok := v.(*httptrace.ClientTrace); ok {
		return nil
	}
	return v
}

// computer is the host with the addresses the book has now.
func (l *Link) computer() Computer {
	if b, err := l.g.shelf.Get(); err == nil {
		if h, ok := find(b.Hosts, l.host.ID()); ok {
			return h
		}
	}
	return l.host
}

// ServeHTTP passes a request on to the host.
func (l *Link) ServeHTTP(w http.ResponseWriter, r *http.Request) { l.proxy.ServeHTTP(w, r) }

// Host is the computer at the other end.
func (l *Link) Host() Computer { return l.host }

func (l *Link) cut() {
	l.mu.Lock()
	all := make([]*wire, 0, len(l.conns))
	for w := range l.conns {
		all = append(all, w)
	}
	l.mu.Unlock()
	for _, w := range all { // Close takes the lock
		_ = w.Close()
	}
	l.tr.CloseIdleConnections()
}

// ask says hello once. Only an answer changes the link's state.
func (l *Link) ask(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://vramless/hello", nil)
	if err != nil {
		return err
	}
	resp, err := l.tr.RoundTrip(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if err != nil {
		return err
	}
	var v struct {
		Hello
		Unpaired bool `json:"unpaired"`
	}
	err = json.Unmarshal(data, &v)
	switch {
	case v.Unpaired:
		return errUnpaired
	case err != nil || resp.StatusCode != http.StatusOK:
		return errors.New("the other computer's answer isn't what this Vramless expects")
	}
	v.Name = cleanName(v.Name)
	l.set(Connected, &v.Hello)
	return nil
}

func (l *Link) set(state string, v *Hello) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.state = state
	if v != nil {
		l.hello = *v
	}
}

// follow says hello again and again. A line that dropped is cut at once: after
// a laptop slept, its connections would else wait for an answer that never comes.
func (l *Link) follow(ctx context.Context) {
	defer func() {
		l.mu.Lock()
		l.over = true
		l.mu.Unlock()
		l.cut()
	}()
	late := false
	for {
		err := l.ask(ctx)
		switch {
		case errors.Is(err, errUnpaired):
			if l.State() != Unpaired { // once: what is asked later is over connections that the host refuses itself
				l.cut() // first: who sees the state asks over a new connection, and hears it from the host
				l.set(Unpaired, nil)
			}
		case errors.Is(err, context.DeadlineExceeded) && !late:
			late = true // a busy computer may take its time once
		case err != nil:
			l.set(Connecting, nil)
			l.cut()
		default:
			late = false
			l.keep()
			l.mu.Lock()
			pages := l.hello.Pages
			l.hello.Pages = nil
			l.mu.Unlock()
			for _, p := range pages {
				if l.g.OpenPage != nil {
					l.g.OpenPage(p)
				}
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(l.g.beat):
		}
	}
}

// keep writes down where the host is now, and what it is called.
func (l *Link) keep() {
	l.mu.Lock()
	v := l.hello
	l.mu.Unlock()
	was := l.computer()
	now := places(append(slices.Clone(v.Addresses), was.Addresses...)) // the older ones may be another network's
	if v.Name == was.Name && !slices.ContainsFunc(v.Addresses, func(a string) bool { return !slices.Contains(was.Addresses, withPort(a)) }) {
		return
	}
	err := l.g.shelf.Change(func(b *Book) {
		for i := range b.Hosts {
			if b.Hosts[i].Key == l.host.Key {
				b.Hosts[i].Name, b.Hosts[i].Addresses = v.Name, now
			}
		}
	})
	if err != nil {
		l.g.log.Warn("the other computer's address isn't kept", slog.String("error", err.Error()))
	}
}

// Start takes up the host the window showed last.
func (g *Guest) Start() {
	if b, err := g.shelf.Get(); err == nil && b.Active != "" {
		_ = g.connect(b.Active)
	}
}

// Active is the line to the host the window shows; nil: it shows this computer.
func (g *Guest) Active() *Link {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.link
}

func (g *Guest) connect(id string) error {
	var h Computer
	if id != "" {
		b, err := g.shelf.Get()
		if err != nil {
			return err
		}
		var ok bool
		if h, ok = find(b.Hosts, id); !ok {
			return errors.New("that computer isn't paired with this one")
		}
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.link != nil {
		if id != "" && g.link.host.Key == h.Key && g.link.State() != Unpaired {
			return nil
		}
		g.link.stop()
		g.link = nil
	}
	if id != "" {
		l := g.newLink(h)
		ctx, cancel := context.WithCancel(g.life)
		l.stop = cancel
		g.link = l
		go l.follow(ctx)
	}
	return nil
}

// Use shows a host in the window, or this computer ("").
func (g *Guest) Use(id string) error {
	if err := g.connect(id); err != nil {
		return err
	}
	return g.shelf.Change(func(b *Book) { b.Active = id })
}

// Forget ends a pairing on this side, and its connections. The host is told
// nothing: it lists this computer until it is removed there too.
func (g *Guest) Forget(id string) error {
	if l := g.Active(); l != nil && l.host.ID() == id {
		if err := g.connect(""); err != nil {
			return err
		}
	}
	err := g.shelf.Change(func(b *Book) {
		b.Hosts = drop(b.Hosts, id)
		if b.Active == id {
			b.Active = ""
		}
	})
	g.giveBack(id) // after the book: no new one opens
	return err
}

// State is where the line is.
func (l *Link) State() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.state
}

// Version is the host's; empty until it answered.
func (l *Link) Version() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.hello.Version
}

// Place is a host as the interface shows it.
type Place struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	State   string `json:"state"`
	Version string `json:"version,omitempty"`
}

// Hosts are the paired ones. With look the ones that aren't shown are asked
// whether they are there, which takes a moment.
func (g *Guest) Hosts(ctx context.Context, look bool) ([]Place, error) {
	b, err := g.shelf.Get()
	if err != nil {
		return nil, err
	}
	active := g.Active()
	out := make([]Place, len(b.Hosts))
	var asked sync.WaitGroup
	for i, h := range b.Hosts {
		out[i] = Place{ID: h.ID(), Name: h.Name}
		if active != nil && active.host.Key == h.Key {
			out[i].State, out[i].Version = active.State(), active.Version()
			continue
		}
		if !look {
			continue
		}
		asked.Go(func() {
			ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
			defer cancel()
			l := g.newLink(h)
			defer l.cut()
			if errors.Is(l.ask(ctx), errUnpaired) {
				l.set(Unpaired, nil)
			}
			out[i].State, out[i].Version = l.State(), l.Version()
		})
	}
	asked.Wait()
	return out, nil
}
