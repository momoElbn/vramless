package app

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/momoElbn/vramless/internal/private"
	"github.com/momoElbn/vramless/internal/remote"
)

// engineSearch is what localModels asks of a port to learn whether an engine is there.
var engineSearch = []string{"/v1/models", "/props", "/health", "/server_info", "/v1/model", "/info", "/api/v0/models", "/api/ps"}

// computer is one of the two in these tests: a server with a fake opencode, and
// what its person sees.
type computer struct {
	s        *server
	shelf    *remote.Shelf
	dir      string
	opencode string // the fake one's address
	mu       sync.Mutex
	opened   []string // the pages in its browser
	asked    []string // what its opencode was asked
}

func (c *computer) pages() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string(nil), c.opened...)
}

func newComputer(t *testing.T, opencode http.HandlerFunc) *computer {
	t.Helper()
	c := &computer{dir: t.TempDir()}
	c.shelf = remote.NewShelf(c.dir)
	oc := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, pass, signed := r.BasicAuth()
		if !signed && slices.Contains(engineSearch, r.URL.Path) {
			http.NotFound(w, r) // a Vramless that runs on this computer looks for engines on every port
			return
		}
		if pass != "pw" {
			t.Errorf("opencode was asked without its password: %s", r.URL.Path)
		}
		c.mu.Lock()
		c.asked = append(c.asked, r.Method+" "+r.URL.Path)
		c.mu.Unlock()
		opencode(w, r)
	}))
	t.Cleanup(oc.Close)
	c.opencode = oc.URL
	ctx, cancel := context.WithCancel(context.WithoutCancel(t.Context()))
	host := remote.NewHost(c.shelf, "v0.7.0", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { c.s.serveGuest(w, r) }), discardLog())
	host.OnlyHere()
	guest := remote.NewGuest(ctx, c.shelf, discardLog())
	c.s = newServer(serverConfig{HostPort: testHostPort, Key: "k", Session: "session", OcURL: oc.URL, OcPassword: "pw", PrefsDir: c.dir, GPU: &fakeGPU{}, Version: "v0.7.0", Release: "v0.7.0",
		UI: fstest.MapFS{"index.html": {Data: []byte("page of " + c.dir)}}, Log: discardLog(), Host: host, Guest: guest, Life: ctx,
		OpenURL: func(u string) error {
			c.mu.Lock()
			defer c.mu.Unlock()
			c.opened = append(c.opened, u)
			return nil
		},
		Notify:     func(context.Context, string, string) error { return nil },
		PickFolder: func(context.Context) (string, error) { return c.dir, nil },
	})
	guest.OpenPage = c.s.openForHost
	done := make(chan struct{})
	go func() { defer close(done); host.Run(ctx) }()
	t.Cleanup(func() { cancel(); <-done })
	return c
}

// window makes one of the window's calls to its own server.
func (c *computer) window(t *testing.T, method, path, body string) (int, string) {
	t.Helper()
	r := httptest.NewRequestWithContext(t.Context(), method, "http://"+c.s.hostPort+path, strings.NewReader(body))
	r.AddCookie(&http.Cookie{Name: c.s.cookieName, Value: "session"}) //nolint:gosec // G124: a cookie of a request
	r.Header.Set("Origin", "http://"+c.s.hostPort)
	w := httptest.NewRecorder()
	c.s.ServeHTTP(w, r)
	return w.Code, w.Body.String()
}

func (c *computer) ask(t *testing.T, method, path, body string, out any) {
	t.Helper()
	code, text := c.window(t, method, path, body)
	if code >= 300 {
		t.Fatalf("%s %s: %d %s", method, path, code, text)
	}
	if out != nil {
		decodeJSON(t, text, out)
	}
}

func soon(t *testing.T, what string, is func() bool) {
	t.Helper()
	for end := time.Now().Add(15 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if is() {
			return
		}
	}
	t.Fatalf("not in time: %s", what)
}

type hostsAnswer struct {
	Active, State, Older string
	Hosts                []remote.Place
}

// pairUp lets laptop use desktop, by the calls the two windows make.
func pairUp(t *testing.T, desktop, laptop *computer) string {
	t.Helper()
	var st remote.HostState
	desktop.ask(t, http.MethodPut, "/api/app/host", `{"on":true}`, &st)
	if !st.On || len(st.Addresses) != 1 || st.Code == "" || st.Until == nil {
		t.Fatalf("after the switch: %+v", st)
	}
	var c struct{ ID, Name string }
	body, _ := json.Marshal(map[string]string{"address": st.Addresses[0], "code": st.Code})
	laptop.ask(t, http.MethodPost, "/api/app/hosts/pair", string(body), &c)
	laptop.ask(t, http.MethodPost, "/api/app/hosts/use", fmt.Sprintf(`{"id":%q}`, c.ID), nil)
	soon(t, "the laptop is connected", func() bool {
		var v hostsAnswer
		laptop.ask(t, http.MethodGet, "/api/app/hosts", "", &v)
		return v.Active == c.ID && v.State == remote.Connected
	})
	return c.ID
}

func TestTheWindowWorksOnAnotherComputer(t *testing.T) {
	t.Parallel()
	events := make(chan string, 4)
	desktop := newComputer(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/event":
			w.Header().Set("Content-Type", "text/event-stream")
			_ = http.NewResponseController(w).Flush()
			for {
				select {
				case e := <-events:
					fmt.Fprintf(w, "data: %s\n\n", e)
					_ = http.NewResponseController(w).Flush()
				case <-r.Context().Done():
					return
				}
			}
		case strings.HasSuffix(r.URL.Path, "/connect"): // the terminal, which goes on as a connection of its own
			if r.Header.Get("Upgrade") != "websocket" {
				t.Error("the terminal's upgrade was lost")
			}
			c, rw, err := http.NewResponseController(w).Hijack()
			if err != nil {
				t.Error(err)
				return
			}
			defer c.Close()
			_, _ = rw.WriteString("HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: websocket\r\n\r\n")
			_ = rw.Flush()
			for {
				line, err := rw.ReadString('\n')
				if err != nil {
					return
				}
				_, _ = rw.WriteString("shell: " + line)
				_ = rw.Flush()
			}
		default:
			body, _ := io.ReadAll(r.Body)
			fmt.Fprintf(w, `{"data":{"path":%q,"body":%q}}`, r.URL.Path, body) //nolint:gosec // G705: a test's answer
		}
	})
	laptop := newComputer(t, func(http.ResponseWriter, *http.Request) { t.Error("the laptop's own opencode was asked") })
	id := pairUp(t, desktop, laptop)

	// The page and what belongs to the screen stay the laptop's.
	if _, page := laptop.window(t, http.MethodGet, "/", ""); page != "page of "+laptop.dir {
		t.Errorf("the page is %q", page)
	}
	laptop.ask(t, http.MethodPost, "/api/app/open", `{"url":"https://example.com/"}`, nil)
	if got := laptop.pages(); len(got) != 1 || len(desktop.pages()) != 0 {
		t.Errorf("a link opened on %v and %v", got, desktop.pages())
	}
	laptop.ask(t, http.MethodPost, "/api/app/notify", `{"title":"x"}`, nil)
	if code, _ := laptop.window(t, http.MethodPost, "/api/app/folder", ""); code != http.StatusNotImplemented {
		t.Errorf("the laptop's folder dialog, for the desktop's folders: %d", code)
	}

	// Projects, preferences and folders are the desktop's.
	project := t.TempDir()
	saved, _ := json.Marshal(Prefs{Projects: []string{project}, Access: accessAsk, Effort: "high"})
	laptop.ask(t, http.MethodPut, "/api/app/prefs", string(saved), nil)
	if p, _ := desktop.s.prefs.load(); len(p.Projects) != 1 {
		t.Errorf("the desktop's projects: %v", p.Projects)
	}
	if _, err := os.Stat(filepath.Join(laptop.dir, "app.json")); err == nil {
		t.Error("the desktop's preferences were written on the laptop")
	}
	if err := os.MkdirAll(filepath.Join(project, "code", ".git"), 0o700); err != nil {
		t.Fatal(err)
	}
	var f folders
	laptop.ask(t, http.MethodGet, "/api/app/folders?dir="+url.QueryEscape(project), "", &f)
	if len(f.Folders) != 1 || f.Folders[0].Name != "code" || !f.Folders[0].Git || f.Parent != filepath.Dir(f.Dir) {
		t.Errorf("folders: %+v", f)
	}

	// A task: its message, its events as they come, and an approval.
	if _, body := laptop.window(t, http.MethodPost, "/api/oc/session/ses_1/prompt", `{"text":"fix it"}`); !strings.Contains(body, "fix it") {
		t.Errorf("the prompt: %s", body)
	}
	if _, body := laptop.window(t, http.MethodPost, "/api/oc/session/ses_1/permission/per_1/reply", `{"decision":"once"}`); !strings.Contains(body, "once") {
		t.Errorf("the approval: %s", body)
	}
	if code, _ := laptop.window(t, http.MethodGet, "/api/oc/credential", ""); code != http.StatusNotFound {
		t.Errorf("a call that isn't on the list: %d", code)
	}
	front := httptest.NewUnstartedServer(laptop.s)
	front.Start()
	defer front.Close()
	laptop.s.hostPort = front.Listener.Addr().String()
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, front.URL+"/api/oc/event", nil)
	req.AddCookie(&http.Cookie{Name: laptop.s.cookieName, Value: "session"}) //nolint:gosec // G124: a cookie of a request
	resp, err := front.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	events <- "one"
	stream := bufio.NewReader(resp.Body)
	if line, err := stream.ReadString('\n'); line != "data: one\n" {
		t.Errorf("the first event: %q %v", line, err)
	}

	// The terminal.
	req, _ = http.NewRequestWithContext(t.Context(), http.MethodGet, front.URL+"/api/oc/pty/pty_1/connect", nil)
	req.AddCookie(&http.Cookie{Name: laptop.s.cookieName, Value: "session"}) //nolint:gosec // G124: a cookie of a request
	req.Header.Set("Connection", "Upgrade")
	req.Header.Set("Upgrade", "websocket")
	shell, err := front.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer shell.Body.Close()
	rw, ok := shell.Body.(io.ReadWriteCloser)
	if shell.StatusCode != http.StatusSwitchingProtocols || !ok {
		t.Fatalf("the terminal: %s", shell.Status)
	}
	fmt.Fprintln(rw, "ls")
	if line, _ := bufio.NewReader(rw).ReadString('\n'); line != "shell: ls\n" {
		t.Errorf("the terminal said %q", line)
	}

	// Removing the laptop at the desktop ends all of it at once.
	var st remote.HostState
	desktop.ask(t, http.MethodGet, "/api/app/host", "", &st)
	if len(st.Paired) != 1 || !st.Paired[0].Here {
		t.Fatalf("the desktop lists %+v", st.Paired)
	}
	desktop.ask(t, http.MethodPut, "/api/app/host", fmt.Sprintf(`{"remove":%q}`, st.Paired[0].ID), &st)
	if len(st.Paired) != 0 {
		t.Errorf("still paired: %+v", st.Paired)
	}
	ended := make(chan struct{})
	go func() { _, _ = io.ReadAll(stream); _, _ = io.ReadAll(rw); close(ended) }()
	select {
	case <-ended:
	case <-time.After(10 * time.Second):
		t.Error("the events or the terminal went on")
	}
	soon(t, "the laptop hears that it was removed", func() bool {
		var v hostsAnswer
		laptop.ask(t, http.MethodGet, "/api/app/hosts", "", &v)
		return v.State == remote.Unpaired
	})
	// The person goes back to the laptop's own projects.
	laptop.ask(t, http.MethodDelete, "/api/app/hosts", fmt.Sprintf(`{"id":%q}`, id), nil)
	var own Prefs
	laptop.ask(t, http.MethodGet, "/api/app/prefs", "", &own)
	if len(own.Projects) != 0 {
		t.Errorf("the laptop's projects: %v", own.Projects)
	}
}

// A paired computer uses the host. It can't let others in, or do what belongs
// to the host's screen.
func TestAPairedComputerCantLetOthersIn(t *testing.T) {
	t.Parallel()
	desktop := newComputer(t, func(http.ResponseWriter, *http.Request) {})
	ask := func(method, path, body string) (int, string) {
		r := httptest.NewRequestWithContext(remote.WithGuest(t.Context(), "laptop"), method, "https://vramless"+path, strings.NewReader(body))
		w := httptest.NewRecorder()
		desktop.s.serveGuest(w, r)
		return w.Code, w.Body.String()
	}
	for _, c := range [][3]string{
		{http.MethodPut, "/api/app/host", `{"on":true}`}, {http.MethodPut, "/api/app/host", `{"code":true}`}, {http.MethodGet, "/api/app/host", ""},
		{http.MethodPost, "/api/app/hosts/pair", `{}`}, {http.MethodPost, "/api/app/hosts/use", `{}`}, {http.MethodGet, "/api/app/hosts", ""},
		{http.MethodPost, "/api/app/update", `{}`}, {http.MethodPost, "/api/app/command", ""}, {http.MethodPost, "/api/app/open", `{"url":"https://example.com"}`},
		{http.MethodPost, "/api/app/notify", `{"title":"x"}`}, {http.MethodPost, "/api/app/folder", ""}, {http.MethodPost, "/api/app/erase", ""},
	} {
		if code, body := ask(c[0], c[1], c[2]); code != http.StatusForbidden {
			t.Errorf("%s %s: %d %s", c[0], c[1], code, body)
		}
	}
	// These belong to the window's own process alone.
	for _, path := range []string{"/", "/?key=k", "/index.html", "/api/app/window", "/api/app/end", "/api/other"} {
		if code, _ := ask(http.MethodGet, path, ""); code != http.StatusNotFound {
			t.Errorf("GET %s: %d", path, code)
		}
	}
	// A sign-in whose page comes back to the host has to be done there.
	for path, body := range map[string]string{"/api/app/aws": `{}`, "/api/app/openrouter": "", "/api/app/accounts/connect": `{"id":"claude","how":"login"}`, "/api/app/skills": `{"show":"/x/SKILL.md"}`} {
		if code, text := ask(http.MethodPost, path, body); code != http.StatusConflict || !strings.Contains(text, "itself, in Vramless there") {
			t.Errorf("%s: %d %s", path, code, text)
		}
	}
	if len(desktop.pages()) != 0 {
		t.Errorf("the host's browser opened %v", desktop.pages())
	}
}

// GitHub's sign-in takes a code, so it works from anywhere: its page opens on
// the computer the person is at, and only a sign-in's does.
func TestStartingAtLoginIsAChoice(t *testing.T) {
	c := newComputer(t, func(http.ResponseWriter, *http.Request) {})
	type answer struct {
		On      bool
		AtLogin *bool `json:"at_login"`
	}
	put := func(body string) answer {
		t.Helper()
		var v answer
		c.ask(t, http.MethodPut, "/api/app/host", body, &v)
		return v
	}
	if v := put(`{"on":true}`); !v.On || v.AtLogin != nil {
		t.Errorf("where the system can't: %+v", v)
	}
	put(`{"on":false}`)

	var calls []bool
	starts, asked, refuse := false, 0, error(nil)
	c.s.atLogin = func(_ context.Context, on bool) error {
		calls = append(calls, on)
		if refuse == nil {
			starts = on
		}
		return refuse
	}
	c.s.byLogin = func(context.Context) bool { asked++; return starts }
	if code, body := c.window(t, http.MethodPut, "/api/app/host", `{"at_login":true}`); code != http.StatusConflict || len(calls) != 0 {
		t.Errorf("while nobody is let in: %d %s, %v", code, body, calls)
	}
	if v := put(`{"on":true}`); !v.On || v.AtLogin == nil || *v.AtLogin || len(calls) != 0 {
		t.Errorf("letting others in: %+v, the system was told %v", v, calls)
	}
	if v := put(`{"at_login":true}`); !*v.AtLogin || !v.On {
		t.Errorf("the second switch: %+v", v)
	}
	before := asked
	for range 3 {
		c.ask(t, http.MethodGet, "/api/app/host", "", nil)
	}
	if asked != before {
		t.Errorf("the system was asked %d times more", asked-before)
	}
	refuse = errors.New("access is denied")
	if code, body := c.window(t, http.MethodPut, "/api/app/host", `{"at_login":false}`); code != http.StatusConflict || !strings.Contains(body, "access is denied") {
		t.Errorf("a refusal: %d %s", code, body)
	}
	var v answer
	if c.ask(t, http.MethodGet, "/api/app/host", "", &v); !*v.AtLogin {
		t.Error("after a refusal it says off, and it is on")
	}
	refuse = nil
	if v := put(`{"on":false}`); v.On || *v.AtLogin || starts {
		t.Errorf("turning the first off ends both: %+v", v)
	}
}

func TestASignInsPageOpensWhereThePersonIs(t *testing.T) {
	t.Parallel()
	desktop := newComputer(t, func(http.ResponseWriter, *http.Request) {})
	desktop.s.has = func(context.Context, string) bool { return true }
	desktop.s.follow = func(_ context.Context, line func(string), _ string, _ ...string) error {
		line("First copy your one-time code: ABCD-1234")
		return nil
	}
	laptop := newComputer(t, func(http.ResponseWriter, *http.Request) {})
	pairUp(t, desktop, laptop)
	laptop.s.openForHost("https://example.com/unasked")
	if got := laptop.pages(); len(got) != 0 {
		t.Fatalf("the host opened a page on its own: %v", got)
	}
	laptop.ask(t, http.MethodPost, "/api/app/github/connect", "", nil)
	soon(t, "the page is open", func() bool { return len(laptop.pages()) == 1 })
	if got := laptop.pages()[0]; got != ghDevicePage || len(desktop.pages()) != 0 {
		t.Errorf("opened %q here and %v there", got, desktop.pages())
	}
	for _, page := range []string{"http://example.com", "file:///etc/passwd", "https://a:b@example.com/", "javascript:alert(1)"} {
		laptop.s.openForHost(page)
	}
	laptop.s.openForHost("https://example.com/one-more") // a sign-in has one page
	if got := laptop.pages(); len(got) != 1 {
		t.Errorf("opened %v", got)
	}
}

// The page of one computer, after another window chose another one, still has
// the first one's projects and settings: nothing of it reaches the second.
func TestAPageIsForItsOwnComputer(t *testing.T) {
	t.Parallel()
	desktop, laptop := newComputer(t, func(http.ResponseWriter, *http.Request) {}), newComputer(t, func(http.ResponseWriter, *http.Request) {})
	id := pairUp(t, desktop, laptop)
	from := func(page, method, path, body string) (int, string) {
		r := httptest.NewRequestWithContext(t.Context(), method, "http://"+laptop.s.hostPort+path, strings.NewReader(body))
		r.AddCookie(&http.Cookie{Name: laptop.s.cookieName, Value: "session"}) //nolint:gosec // G124: a cookie of a request
		r.Header.Set("X-Vramless-Computer", page)
		w := httptest.NewRecorder()
		laptop.s.ServeHTTP(w, r)
		return w.Code, w.Body.String()
	}
	if code, body := from(id, http.MethodGet, "/api/app/prefs", ""); code != http.StatusOK {
		t.Errorf("the desktop's page: %d %s", code, body)
	}
	if code, body := from("here", http.MethodPost, "/api/app/setup/remove", `{}`); code != http.StatusConflict || !strings.Contains(body, `"moved":true`) {
		t.Errorf("the laptop's page while the desktop is shown: %d %s", code, body)
	}
	if code, _ := from(id, http.MethodPost, "/api/app/hosts/use", `{}`); code != http.StatusBadRequest {
		t.Errorf("a switch to nowhere: %d", code)
	}
	if code, _ := from(id, http.MethodPost, "/api/app/hosts/use", `{"id":""}`); code != http.StatusNoContent {
		t.Errorf("back to the laptop: %d", code)
	}
	if code, body := from(id, http.MethodPut, "/api/app/prefs", `{"access":"full"}`); code != http.StatusConflict || !strings.Contains(body, `"moved":true`) {
		t.Errorf("the desktop's settings for the laptop: %d %s", code, body)
	}
	if p, _ := laptop.s.prefs.load(); p.Access == accessFull {
		t.Error("the laptop took the desktop's settings")
	}
}

func TestTheOlderSideIsNamed(t *testing.T) {
	t.Parallel()
	desktop, laptop := newComputer(t, func(http.ResponseWriter, *http.Request) {}), newComputer(t, func(http.ResponseWriter, *http.Request) {})
	pairUp(t, desktop, laptop)
	for release, want := range map[string]string{"v0.7.0": "", "v0.6.0": "here", "v0.8.0": "there", "": ""} {
		laptop.s.release = release
		var v hostsAnswer
		laptop.ask(t, http.MethodGet, "/api/app/hosts", "", &v)
		if v.Older != want {
			t.Errorf("%q with a host of v0.7.0: older is %q, want %q", release, v.Older, want)
		}
		// Each one in the list says it too, also those that the window doesn't show.
		var all struct {
			Version string
			Hosts   []struct{ Version, Older string }
		}
		laptop.ask(t, http.MethodGet, "/api/app/hosts?look", "", &all)
		if all.Version != release || len(all.Hosts) != 1 || all.Hosts[0].Older != want || all.Hosts[0].Version != "v0.7.0" {
			t.Errorf("%q with a host of v0.7.0: %+v, want older %q", release, all, want)
		}
	}
}

func TestFolders(t *testing.T) {
	t.Parallel()
	c := newComputer(t, func(http.ResponseWriter, *http.Request) {})
	dir := t.TempDir()
	for _, name := range []string{"b", "A", ".hidden"} {
		if err := os.Mkdir(filepath.Join(dir, name), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "file"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	var f folders
	c.ask(t, http.MethodGet, "/api/app/folders?dir="+url.QueryEscape(dir), "", &f)
	if len(f.Folders) != 2 || f.Folders[0].Name != "A" || f.Folders[1].Path != filepath.Join(dir, "b") {
		t.Errorf("%+v", f)
	}
	c.ask(t, http.MethodGet, "/api/app/folders", "", &f)
	if f.Dir != filepath.Clean(homeDir()) {
		t.Errorf("it starts in %s", f.Dir)
	}
	for _, bad := range []string{"relative", filepath.Join(dir, "gone")} {
		if code, _ := c.window(t, http.MethodGet, "/api/app/folders?dir="+url.QueryEscape(bad), ""); code < 400 {
			t.Errorf("%s: %d", bad, code)
		}
	}
}

// ---- one server on a computer

func opencodeStarted(t *testing.T, dir string) {
	t.Helper()
	soon(t, "opencode started", func() bool { _, err := os.Stat(filepath.Join(dir, "pass")); return err == nil })
}

// A computer that lets others in goes on after its window closed. The next
// window shows the same server, and closing it ends nothing.
func TestOneServerForAllWindows(t *testing.T) {
	dir := t.TempDir()
	shelf := remote.NewShelf(dir)
	if err := shelf.Change(func(b *remote.Book) { b.On = true }); err != nil {
		t.Fatal(err)
	}
	first := make(chan string, 1)
	ran := make(chan error, 1)
	o := runOptions(t, dir, func(url string) error { first <- url; return nil })
	o.onlyHere = true
	go func() { ran <- Run(context.WithoutCancel(t.Context()), o) }()
	at := <-first
	if err := private.Check(runningFile(dir)); err != nil {
		t.Error(err)
	}

	open := func(during func()) string {
		var shown string
		second := runOptions(t, dir, func(url string) error { shown = url; during(); return nil })
		second.FindOpencode = func(context.Context) (Opencode, error) {
			t.Error("a second opencode was started")
			return Opencode{}, io.EOF
		}
		if err := Run(t.Context(), second); err != nil {
			t.Errorf("the second window: %v", err)
		}
		return shown
	}
	if shown := open(func() {}); shown != at {
		t.Errorf("the second window shows %s, not %s", shown, at)
	}

	// The switch off, and the last window closed: the server ends.
	open(func() {
		if err := shelf.Change(func(b *remote.Book) { b.On = false }); err != nil {
			t.Error(err)
		}
		select {
		case err := <-ran:
			t.Errorf("the server ended under an open window: %v", err)
		case <-time.After(1500 * time.Millisecond):
		}
	})
	select {
	case err := <-ran:
		if err != nil {
			t.Error(err)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("the server goes on for nobody")
	}
	if _, err := os.Stat(runningFile(dir)); err == nil {
		t.Error("running.json is still there")
	}
	if _, err := os.Stat(filepath.Join(dir, "exited")); err != nil {
		t.Error("opencode is still there")
	}
}

// `vramless host` has no window, opens a code for another process, and makes
// room for a newer version.
func TestAServerWithoutAWindow(t *testing.T) {
	dir := t.TempDir()
	o := runOptions(t, dir, nil)
	o.Open, o.Headless, o.LetIn, o.onlyHere, o.Version = nil, true, true, true, "v0.6.0"
	ran := make(chan error, 1)
	go func() { ran <- Run(context.WithoutCancel(t.Context()), o) }()
	var there *Running
	soon(t, "it runs", func() (ok bool) { there, ok = FindRunning(t.Context(), dir); return ok })
	v, err := there.Code(t.Context())
	if err != nil || len(v.Code) != 19 || !v.On {
		t.Fatalf("a code: %+v %v", v, err)
	}
	// A second one has nothing to do.
	var said bytes.Buffer
	o2 := o
	o2.Out = &said
	if err := Run(t.Context(), o2); err != nil || !strings.Contains(said.String(), "runs already") {
		t.Errorf("a second host: %q %v", said.String(), err)
	}
	// The fake opencode answers nothing: it isn't known whether a task works, so
	// the newer app joins it instead of ending it.
	opencodeStarted(t, dir)
	soon(t, "the app knows opencode", func() bool {
		resp, err := there.call(t.Context(), http.MethodGet, "/api/app/programs")
		if err != nil {
			return false
		}
		defer resp.Body.Close()
		var all []struct{ Name, State string }
		_ = json.NewDecoder(resp.Body).Decode(&all)
		return slices.ContainsFunc(all, func(p struct{ Name, State string }) bool { return p.Name == "opencode" && p.State == "ready" })
	})
	if there.end(t.Context()) {
		t.Fatal("it made room while a task may work")
	}
	joined := false
	newer := runOptions(t, dir, func(string) error { joined = true; return nil })
	if err := Run(t.Context(), newer); err != nil || !joined {
		t.Errorf("a newer app while a task may work: %v", err)
	}
	select {
	case err := <-ran:
		t.Fatalf("the server ended: %v", err)
	default:
	}
	if err := remote.NewShelf(dir).Change(func(b *remote.Book) {}); err != nil {
		t.Fatal(err)
	}
	stop, _ := http.NewRequestWithContext(t.Context(), http.MethodPut, there.URL+"/api/app/host", strings.NewReader(`{"on":false}`))
	resp, err := there.client.Do(stop)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	select {
	case err := <-ran:
		if err != nil {
			t.Error(err)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("it lets nobody in, and goes on")
	}
}

func TestAStaleRunningFileIsIgnored(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	// Another program took the port: it answers, and doesn't know the key.
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusUnauthorized) }))
	defer other.Close()
	for _, r := range []Running{{URL: other.URL, Key: "k"}, {URL: "http://127.0.0.1:1", Key: "k"}, {URL: "http://example.com", Key: "k"}, {URL: other.URL}} {
		if err := r.write(dir); err != nil {
			t.Fatal(err)
		}
		if _, ok := FindRunning(t.Context(), dir); ok {
			t.Errorf("%+v was taken for Vramless", r)
		}
	}
}

// running.json stays after a crash. Another program that has the port since
// isn't shown in the window, and doesn't get the key.
func TestAnotherProgramAtTheOldPort(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.String(), "the-key") {
			t.Errorf("it got the key: %s", r.URL)
		}
		w.WriteHeader(http.StatusSeeOther)
	}))
	defer other.Close()
	if err := (Running{PID: 1, URL: other.URL, Key: "the-key"}).write(dir); err != nil {
		t.Fatal(err)
	}
	if _, ok := FindRunning(t.Context(), dir); ok {
		t.Error("it was taken for Vramless")
	}
}
