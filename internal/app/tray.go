package app

import (
	"context"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/momoElbn/vramless/internal/remote"
)

// ---- the icon in the tray, or in the menu bar of a Mac (D74): while this
// computer lets others in, or watches a pull request, it says so on the screen,
// with or without a window.

// TrayMenu is what the icon shows and does.
type TrayMenu struct {
	Text <-chan string // what the app runs for: once at the start, then at each change
	Open func()        // the window
	Off  func()        // lets no others in and watches nothing any more
}

// trayText says what the app runs for.
func trayText(letting bool, paired []remote.GuestState, pulls []watched) string {
	var out []string
	if letting {
		out = append(out, connectedText(paired))
	}
	switch len(pulls) {
	case 0:
	case 1:
		out = append(out, fmt.Sprintf("Watching pull request #%d", pulls[0].N))
	default:
		out = append(out, fmt.Sprintf("Watching %d pull requests", len(pulls)))
	}
	return strings.Join(out, ". ")
}

func connectedText(paired []remote.GuestState) string {
	var here []string
	for _, p := range paired {
		if p.Here {
			here = append(here, p.Name)
		}
	}
	switch len(here) {
	case 0:
		return "Your other computers can use this one"
	case 1:
		return here[0] + " is connected"
	case 2:
		return here[0] + " and " + here[1] + " are connected"
	}
	return strconv.Itoa(len(here)) + " computers are connected"
}

// stayed reports whether the app goes on without a window.
func (s *server) stayed() bool { return s.host != nil && s.host.Letting() || s.watching() }

// keepTray shows the icon while this computer lets others in or watches. show returns when
// its context is done, or with an error: right after the sign-in there may be no
// tray yet, and some Linux desktops have none.
func (s *server) keepTray(ctx context.Context, show func(context.Context, TrayMenu) error, pause time.Duration) {
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for tries := 0; tries < 10; {
		for !s.stayed() {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
			}
		}
		err := s.oneTray(ctx, show, tick.C)
		if ctx.Err() != nil {
			return
		}
		if err == nil {
			continue
		}
		if tries++; tries == 1 {
			s.log.Warn("no tray icon", slog.String("error", err.Error()))
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(pause):
		}
	}
}

func (s *server) oneTray(ctx context.Context, show func(context.Context, TrayMenu) error, tick <-chan time.Time) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	text, ended, last := make(chan string, 1), make(chan error, 1), ""
	go func() { ended <- show(ctx, TrayMenu{Text: text, Open: s.openWindow, Off: s.turnOff}) }()
	for {
		if !s.stayed() {
			cancel()
			<-ended //nolint:errcheck // it was asked to end
			return nil
		}
		if v, err := s.host.State(); err == nil {
			if now := trayText(s.host.Letting(), v.Paired, s.watches.all()); now != last && now != "" {
				select {
				case <-text: // one that wasn't shown yet
				default:
				}
				text <- now
				last = now
			}
		}
		select {
		case err := <-ended:
			return err
		case <-tick:
		}
	}
}

// openWindow brings the app's window to the front, or opens one.
func (s *server) openWindow() {
	if !s.windowless.Load() && s.front != nil {
		s.front()
		return
	}
	if s.windows.bringUp() || s.openApp == nil {
		return
	}
	s.opening.Lock()
	defer s.opening.Unlock()
	if s.windows.count() > 0 { // a second click, while the first one's window came
		return
	}
	if err := s.openApp(); err != nil {
		s.log.Warn("the window didn't open", slog.String("error", err.Error()))
		return
	}
	for range 100 { // until it is there
		if s.windows.count() > 0 || s.life.Err() != nil {
			return
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// turnOff is the settings' switch, and ends the watching. Without a window the server then ends, and
// would cut off a task that works: the window opens first, and keeps it.
func (s *server) turnOff() {
	if s.windowless.Load() && s.windows.count() == 0 && s.opencode != nil && !s.opencode.Idle(s.life) {
		if s.openWindow(); s.windows.count() == 0 {
			return
		}
	}
	s.stopWatching()
	if !s.host.Letting() {
		return
	}
	if _, err := s.letIn(s.life, false); err != nil {
		s.log.Warn("other computers can still use this one", slog.String("error", err.Error()))
	}
}
