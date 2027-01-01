package app

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/momoElbn/vramless/internal/remote"
)

func TestTrayText(t *testing.T) {
	t.Parallel()
	is := func(name string, here bool) remote.GuestState { return remote.GuestState{Name: name, Here: here} }
	for want, paired := range map[string][]remote.GuestState{
		"Your other computers can use this one": {is("laptop", false)},
		"laptop is connected":                   {is("old", false), is("laptop", true)},
		"laptop and work are connected":         {is("laptop", true), is("work", true)},
		"3 computers are connected":             {is("a", true), is("b", true), is("c", true)},
	} {
		if got := connectedText(paired); got != want {
			t.Errorf("%q, want %q", got, want)
		}
	}
}

// The icon is there while this computer lets others in, and says who is.
func TestTheTrayFollowsTheSwitch(t *testing.T) {
	t.Parallel()
	desktop, laptop := newComputer(t, func(http.ResponseWriter, *http.Request) {}), newComputer(t, func(http.ResponseWriter, *http.Request) {})
	var shown atomic.Pointer[string] // nil: no icon
	var tries atomic.Int32
	menus := make(chan TrayMenu, 4)
	ctx, cancel := context.WithCancel(t.Context())
	over := make(chan struct{})
	go func() {
		defer close(over)
		desktop.s.keepTray(ctx, func(ctx context.Context, m TrayMenu) error {
			if tries.Add(1) == 1 {
				return errors.New("no taskbar yet")
			}
			menus <- m
			defer shown.Store(nil)
			for {
				select {
				case text := <-m.Text:
					shown.Store(&text)
				case <-ctx.Done():
					return nil
				}
			}
		}, time.Millisecond)
	}()
	says := func(want string) func() bool {
		return func() bool { v := shown.Load(); return v == nil && want == "" || v != nil && *v == want }
	}
	time.Sleep(50 * time.Millisecond)
	if tries.Load() != 0 {
		t.Error("an icon while nobody may use this computer")
	}
	pairUp(t, desktop, laptop)
	soon(t, "it names the laptop", says(remote.ThisName()+" is connected")) // both have this computer's name
	(<-menus).Off()
	soon(t, "it is gone", says(""))
	var st remote.HostState
	desktop.ask(t, http.MethodGet, "/api/app/host", "", &st)
	if st.On || len(st.Paired) != 1 {
		t.Errorf("after Turn off: %+v", st)
	}
	desktop.ask(t, http.MethodPut, "/api/app/host", `{"on":true}`, nil)
	soon(t, "it is back", func() bool { return shown.Load() != nil })
	cancel()
	select {
	case <-over:
	case <-time.After(10 * time.Second):
		t.Fatal("the icon goes on after the app")
	}
}

// Open brings a window to the front, and starts one when there is none. Two
// clicks start one.
func TestTheTrayOpensOneWindow(t *testing.T) {
	t.Parallel()
	c := newComputer(t, func(http.ResponseWriter, *http.Request) {})
	var fronts, opened atomic.Int32
	c.s.front = func() { fronts.Add(1) }
	var w *joinedWindow
	c.s.openApp = func() error {
		opened.Add(1)
		w = c.s.windows.add(newWindowRequest(t))
		return nil
	}
	c.s.openWindow()
	if fronts.Load() != 1 || opened.Load() != 0 {
		t.Fatalf("with its own window: %d to the front, %d opened", fronts.Load(), opened.Load())
	}
	c.s.windowless.Store(true)
	c.s.openWindow()
	c.s.openWindow()
	if fronts.Load() != 1 || opened.Load() != 1 {
		t.Errorf("without one, two clicks: %d to the front, %d opened", fronts.Load(), opened.Load())
	}
	select {
	case <-w.front:
	default:
		t.Error("the other process's window wasn't brought to the front")
	}
	c.s.windows.drop(w)
	if c.s.windows.bringUp() {
		t.Error("a closed window came to the front")
	}
}

func newWindowRequest(t *testing.T) *http.Request {
	t.Helper()
	r, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "/api/app/window?pid=1&parent=2", nil)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// Without a window the server ends with the switch. A task that works then gets
// a window first, which keeps the server; without one nothing is turned off.
func TestTurnOffCutsNoTaskOff(t *testing.T) {
	t.Parallel()
	c := newComputer(t, func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"ses_1": 1}}) // at work
	})
	c.ask(t, http.MethodPut, "/api/app/host", `{"on":true}`, nil)
	c.s.opencode = &keeper{proc: &opencodeProc{url: c.opencode, password: "pw"}, log: discardLog()}
	c.s.windowless.Store(true)
	c.s.openApp = func() error { return errors.New("no screen") }
	c.s.turnOff()
	if !c.s.host.Letting() {
		t.Fatal("it was turned off under a working task")
	}
	c.s.openApp = func() error { c.s.windows.add(newWindowRequest(t)); return nil }
	c.s.turnOff()
	if c.s.host.Letting() || c.s.windows.count() != 1 {
		t.Errorf("still on: %t, windows: %d", c.s.host.Letting(), c.s.windows.count())
	}
}

// The front message reaches the window of another process.
func TestAJoinedWindowComesToTheFront(t *testing.T) {
	dir := t.TempDir()
	shelf := remote.NewShelf(dir)
	if err := shelf.Change(func(b *remote.Book) { b.On = true }); err != nil {
		t.Fatal(err)
	}
	menus := make(chan TrayMenu, 1)
	host := runOptions(t, dir, nil)
	host.Open, host.Headless, host.onlyHere = nil, true, true
	host.Tray = func(ctx context.Context, m TrayMenu) error { menus <- m; <-ctx.Done(); return nil }
	ran := make(chan error, 1)
	go func() { ran <- Run(context.WithoutCancel(t.Context()), host) }()
	m := <-menus

	front, closeIt := make(chan struct{}, 1), make(chan struct{})
	joined := make(chan error, 1)
	host.OpenApp = nil
	second := runOptions(t, dir, func(string) error { <-closeIt; return nil })
	second.Front = func() { front <- struct{}{} }
	go func() { joined <- Run(context.WithoutCancel(t.Context()), second) }()
	soon(t, "the window comes to the front", func() bool {
		m.Open()
		select {
		case <-front:
			return true
		case <-time.After(50 * time.Millisecond):
			return false
		}
	})
	m.Off() // the window keeps the server
	close(closeIt)
	for name, end := range map[string]chan error{"window": joined, "server": ran} {
		select {
		case err := <-end:
			if err != nil && !strings.Contains(err.Error(), "EOF") {
				t.Errorf("the %s: %v", name, err)
			}
		case <-time.After(15 * time.Second):
			t.Fatalf("the %s goes on", name)
		}
	}
}
