package app

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/momoElbn/vramless/internal/remote"
)

// heard is what opencode gets: its answer is read as it comes.
type heard struct {
	code   int
	header http.Header
	body   *bufio.Reader
}

// agentAsks is opencode's request for a model on another computer.
func (c *computer) agentAsks(t *testing.T, key, path, body string) heard {
	t.Helper()
	front := httptest.NewServer(c.s)
	t.Cleanup(front.Close)
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, front.URL+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Host = c.s.hostPort
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+key)
	resp, err := front.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = resp.Body.Close() })
	return heard{resp.StatusCode, resp.Header, bufio.NewReader(resp.Body)}
}

func (h heard) problem(t *testing.T) string {
	t.Helper()
	var v struct{ Error struct{ Message string } }
	data, _ := io.ReadAll(h.body)
	if err := json.Unmarshal(data, &v); err != nil {
		t.Fatalf("%d %s", h.code, data)
	}
	return v.Error.Message
}

func TestTheModelOfAnotherComputer(t *testing.T) {
	onPorts(t) // both are this computer: what listens here is neither's
	var size atomic.Int64
	size.Store(65536)
	more := make(chan string)
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/models":
			fmt.Fprint(w, `{"data":[{"id":"qwen4"}]}`)
		case "/props":
			fmt.Fprintf(w, `{"n_ctx":%d,"modalities":{"vision":true}}`, size.Load())
		case "/v1/chat/completions":
			body, _ := io.ReadAll(r.Body)
			for name := range r.Header {
				if !slices.Contains([]string{"Content-Type", "Content-Length", "User-Agent", "Accept-Encoding"}, name) {
					t.Errorf("the model server got the header %s", name)
				}
			}
			w.Header().Set("Content-Type", "text/event-stream")
			w.Header().Set("Set-Cookie", "a=b")
			fmt.Fprintf(w, "data: %s\n", body)
			_ = http.NewResponseController(w).Flush()
			fmt.Fprintf(w, "data: %s\n", <-more)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(model.Close)
	nobody := func(http.ResponseWriter, *http.Request) {}
	desktop, laptop := newComputer(t, nobody), newComputer(t, nobody)
	laptop.s.modelKey = "agent"
	id := pairUp(t, desktop, laptop)
	pairUp(t, laptop, desktop) // each uses the other: they don't ask each other forever
	desktop.ask(t, http.MethodPost, "/api/app/hosts/use", `{"id":""}`, nil)
	laptop.ask(t, http.MethodPost, "/api/app/hosts/use", `{"id":""}`, nil) // its own projects

	theirs := Prefs{Access: accessAsk, Local: &Local{URL: model.URL + "/v1", Models: []LocalModel{{ID: "qwen4", Name: "Qwen", Context: 4096}}}}
	if err := desktop.s.prefs.set(theirs); err != nil {
		t.Fatal(err)
	}
	var found []Local
	laptop.ask(t, http.MethodGet, "/api/app/local", "", &found)
	if len(found) != 1 || found[0].Computer != id || found[0].ComputerName != remote.ThisName() || found[0].Models[0].Context != 65536 || !found[0].Models[0].Images {
		t.Fatalf("found %+v", found)
	}

	// Before it is chosen, the key buys nothing.
	if got := laptop.agentAsks(t, "agent", modelPath+completions, "{}").problem(t); !strings.Contains(got, "no model of another computer") {
		t.Errorf("without a choice: %s", got)
	}
	mine := &ModelRef{ProviderID: localProvider, ID: "qwen4"}
	saved, _ := json.Marshal(Prefs{Projects: []string{t.TempDir()}, Access: accessAsk, Effort: "high", Model: mine, Local: &found[0]})
	laptop.ask(t, http.MethodPut, "/api/app/prefs", string(saved), nil)
	if p, _ := desktop.s.prefs.load(); len(p.Projects) != 0 {
		t.Error("the laptop's projects went to the desktop")
	}

	// The answer comes as it is written, without what isn't the model's.
	resp := laptop.agentAsks(t, "agent", modelPath+completions, `{"stream":true}`)
	if line, _ := resp.body.ReadString('\n'); line != "data: {\"stream\":true}\n" || resp.header.Get("Set-Cookie") != "" || resp.header.Get("Content-Type") != "text/event-stream" {
		t.Errorf("the first words: %q %v", line, resp.header)
	}
	more <- "end"
	if line, err := resp.body.ReadString('\n'); line != "data: end\n" {
		t.Errorf("the last words: %q, %v", line, err)
	}

	// Another key, another path.
	for key, path := range map[string]string{"session": modelPath + completions, "": modelPath + completions, "agent": modelPath + "/models"} {
		if resp := laptop.agentAsks(t, key, path, "{}"); resp.code != http.StatusUnauthorized && resp.code != http.StatusNotFound {
			t.Errorf("%q at %s: %d", key, path, resp.code)
		}
	}
	if code, _ := laptop.window(t, http.MethodGet, sharedServers, ""); code != http.StatusNotFound {
		t.Errorf("the window asked as a paired computer does: %d", code)
	}

	// The server there starts again with another context.
	size.Store(131072)
	var p Prefs
	laptop.ask(t, http.MethodPost, "/api/app/local", "", &p)
	if p.Local == nil || p.Local.Computer != id || p.Local.Models[0].Context != 131072 || p.Model == nil {
		t.Errorf("after the restart: %+v", p.Local)
	}
	model.Close()
	if got := laptop.agentAsks(t, "agent", modelPath+completions, "{}").problem(t); !strings.Contains(got, "model server on") {
		t.Errorf("with the model server off: %s", got)
	}
	laptop.ask(t, http.MethodPost, "/api/app/local", "", &p)
	if p.Local == nil {
		t.Error("a server that is off was forgotten")
	}

	// The desktop lets nobody in any more, then the two part.
	desktop.ask(t, http.MethodPut, "/api/app/host", `{"on":false}`, nil)
	if got := laptop.agentAsks(t, "agent", modelPath+completions, "{}").problem(t); !strings.Contains(got, "doesn't answer. It has to be on") && !strings.Contains(got, "doesn't let this computer in") { // before or after the line is cut
		t.Errorf("with the desktop closed: %s", got)
	}
	laptop.ask(t, http.MethodDelete, "/api/app/hosts", fmt.Sprintf(`{"id":%q}`, id), nil)
	if p, _ := laptop.s.prefs.load(); p.Local != nil || p.Model != nil || len(p.Projects) != 1 {
		t.Errorf("after they parted: %+v", p)
	}
}

// Only a model server of the host's own can be asked through it.
func TestOnlyItsOwnModelServers(t *testing.T) {
	onPorts(t) // not what runs on this computer, such as the other tests' servers
	s := testServer(t, serverConfig{PrefsDir: t.TempDir()})
	network := "http://192.168.1.20:8080/v1"
	if s.isOwnServer(network) {
		t.Error("a server of the network that nobody chose")
	}
	if err := s.prefs.set(Prefs{Access: accessAsk, Local: &Local{URL: network, Models: []LocalModel{{ID: "q", Context: 4096}}}}); err != nil {
		t.Fatal(err)
	}
	for address, want := range map[string]bool{network: true, "http://127.0.0.1:8080/v1": true, "http://localhost:1234/v1": true, "http://192.168.1.21:8080/v1": false,
		"": false, "http://127.0.0.1.example.com/v1": false, "http://127.0.0.1:8080/v1?x=1": false, "http://a@127.0.0.1/v1": false, "file:///etc/passwd": false} {
		if got := s.isOwnServer(address); got != want {
			t.Errorf("%q: %v", address, got)
		}
	}
	if err := s.prefs.set(Prefs{Access: accessAsk, Local: &Local{URL: network, Computer: "0123456789abcdef", Models: []LocalModel{{ID: "q", Context: 4096}}}}); err != nil {
		t.Fatal(err)
	}
	if s.isOwnServer(network) || len(slices.DeleteFunc(s.ownServers(t.Context()), func(l Local) bool { return l.URL != network })) != 0 {
		t.Error("a borrowed model was lent on")
	}
	r := httptest.NewRequestWithContext(remote.WithGuest(t.Context(), "x"), http.MethodPost, sharedChat+"?url=http://169.254.169.254/latest", strings.NewReader("{}"))
	w := httptest.NewRecorder()
	s.serveGuest(w, r)
	if w.Code != http.StatusConflict {
		t.Errorf("another address: %d", w.Code)
	}
}

func TestABorrowedModelInOpencode(t *testing.T) {
	t.Parallel()
	p := Prefs{Local: &Local{URL: "http://127.0.0.1:8080/v1", Computer: "0123456789abcdef", ComputerName: "Desktop", Models: []LocalModel{{ID: "q", Context: 65536}}}}
	got := withModels([]string{"PATH=/bin"}, p, door{url: "http://127.0.0.1:5000/api/model/v1", key: "secret"})
	if !slices.Contains(got, computerKeyVar+"=secret") || strings.Contains(got[len(got)-1], "secret") {
		t.Errorf("the key goes in its own variable: %q", got)
	}
	for _, want := range []string{`"baseURL":"http://127.0.0.1:5000/api/model/v1"`, `"apiKey":"{env:VRAMLESS_COMPUTER_KEY}"`, `"name":"Desktop"`} {
		if !strings.Contains(got[len(got)-1], want) {
			t.Errorf("no %s in %s", want, got[len(got)-1])
		}
	}
	here := p
	here.Local = &Local{URL: p.Local.URL, Models: p.Local.Models}
	if sameModels(p, here) {
		t.Error("the same address on two computers is the same server")
	}
	if (&Local{URL: p.Local.URL, Computer: "../x", Models: p.Local.Models}).check() == nil {
		t.Error("a computer without an id was taken")
	}
}

func TestFollowLeavesAnotherComputerForLater(t *testing.T) {
	t.Parallel()
	s := testServer(t, serverConfig{PrefsDir: t.TempDir()})
	if err := s.prefs.set(Prefs{Access: accessAsk, Local: &Local{URL: "http://127.0.0.1:1/v1", Computer: "0123456789abcdef", Models: []LocalModel{{ID: "q", Context: 4096}}}}); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	if p, changed, err := s.prefs.follow(t.Context(), nil); err != nil || changed || p.Local == nil || time.Since(start) > time.Second {
		t.Errorf("%+v %v %v", p.Local, changed, err)
	}
}
