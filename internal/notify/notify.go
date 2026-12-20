// Package notify sends desktop notifications when the gateway's GPU
// changes hands between the self-hosted model and the fallback. It is best
// effort: a failure never affects a request or the gateway.
package notify

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/momoElbn/vramless/internal/wake"
)

const (
	// GPUReadyTitle and GPUReadyMessage are the notification's text.
	GPUReadyTitle   = "Vramless"
	GPUReadyMessage = "GPU model is ready; new requests now use the GPU instead of the fallback."

	// ReclaimedTitle and ReclaimedMessage are the notification sent when
	// AWS takes the Spot GPU back and the fallback takes over.
	ReclaimedTitle   = "Vramless"
	ReclaimedMessage = "AWS reclaimed the GPU; new requests now use the fallback through %s until the replacement is ready."

	commandTimeout = 5 * time.Second
)

// ErrUnavailable means this system has no way to show the notification.
var ErrUnavailable = errors.New("desktop notifications are not available")

// Notifier shows a desktop notification.
type Notifier interface {
	Notify(ctx context.Context, title, body string) error
}

// RunFunc runs a program and returns its combined output; Exec in the
// binary. It is a variable for tests.
type RunFunc func(ctx context.Context, name string, args ...string) ([]byte, error)

// Exec runs the program with os/exec.
func Exec(ctx context.Context, name string, args ...string) ([]byte, error) {
	return exec.CommandContext(ctx, name, args...).CombinedOutput()
}

// New returns the notifier of goos: macOS's Notification Center through
// osascript, Linux's notify-send, or a no-op where there is no supported
// notification path. run is nil in the binary only.
func New(goos string, run RunFunc) Notifier {
	switch goos {
	case "darwin":
		if run == nil {
			// osascript posts as Script Editor, with its name and icon.
			// Use the Vramless helper when it can be installed, so the
			// notification is Vramless's own.
			if path, err := HelperExecutable(); err == nil {
				run = Exec
				return command{run: run, name: path, args: func(title, body string) []string {
					return []string{oneLine(body), oneLine(title)}
				}}
			}
			run = Exec
		}
		return command{run: run, name: "osascript", args: func(title, body string) []string {
			// The script takes the text as arguments, so no user-visible
			// text is ever parsed as AppleScript.
			return []string{
				"-e", "on run argv",
				"-e", "display notification (item 1 of argv) with title (item 2 of argv)",
				"-e", "end run",
				oneLine(body), oneLine(title),
			}
		}}
	case "linux":
		if run == nil {
			run = Exec
		}
		return command{run: run, name: "notify-send", args: func(title, body string) []string {
			return []string{"--app-name=Vramless", oneLine(title), oneLine(body)}
		}}
	default:
		return unavailable{}
	}
}

type command struct {
	run  RunFunc
	name string
	args func(title, body string) []string
}

func (c command) Notify(ctx context.Context, title, body string) error {
	ctx, cancel := context.WithTimeout(ctx, commandTimeout)
	defer cancel()
	out, err := c.run(ctx, c.name, c.args(title, body)...)
	if errors.Is(err, exec.ErrNotFound) {
		return ErrUnavailable
	}
	if err != nil {
		if msg := strings.TrimSpace(string(out)); msg != "" {
			return fmt.Errorf("%s: %w: %s", c.name, err, msg)
		}
		return fmt.Errorf("%s: %w", c.name, err)
	}
	return nil
}

type unavailable struct{}

func (unavailable) Notify(context.Context, string, string) error { return ErrUnavailable }

func oneLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

// ReclaimedBody is the reclaim notification's text, naming where the
// fallback runs. An empty provider means the generic "the fallback", for
// callers that don't know it.
func ReclaimedBody(provider string) string {
	if provider == "" {
		provider = "the fallback"
	}
	return fmt.Sprintf(ReclaimedMessage, provider)
}

// Handover watches the GPU's state and the gateway's fallback answers. It
// tells the user about the two changes of backend that matter:
//
//   - GPU -> fallback: AWS is reclaiming the Spot GPU (draining) and the
//     fallback starts answering. The next fallback answer confirms it and
//     notifies once per reclaim.
//   - fallback -> GPU: the replacement is READY. It notifies once per
//     handover.
//
// Fallback answers for overload and gpu_failed are deliberately ignored:
// the GPU was still ready then, so they don't make a later boot a handover.
type Handover struct {
	notifier Notifier
	log      *slog.Logger
	// fallbackProvider names where the fallback runs: Amazon Bedrock,
	// OpenRouter or the user's API, as serve resolved it.
	fallbackProvider string

	mu            sync.Mutex
	state         wake.State
	seenState     bool
	fallback      bool // the fallback answered while the GPU was unavailable
	notified      bool // this READY period already notified
	draining      bool // the GPU is DRAINING
	reclaimNotify bool // this DRAINING period already notified
}

// NewHandover returns a handover watcher. A nil logger is discarded.
// fallbackProvider names where the fallback runs: Amazon Bedrock,
// OpenRouter or the user's API. Empty means "the fallback".
func NewHandover(n Notifier, logger *slog.Logger, fallbackProvider ...string) *Handover {
	if n == nil {
		n = unavailable{}
	}
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	h := &Handover{notifier: n, log: logger}
	if len(fallbackProvider) > 0 {
		h.fallbackProvider = fallbackProvider[0]
	}
	return h
}

// FallbackUsed records a successful fallback answer. reason is the router's
// FallbackReason. The caller never calls it for a refusal that made the
// request wait for the GPU.
func (h *Handover) FallbackUsed(reason string) {
	var notifyReady, notifyReclaimed bool
	h.mu.Lock()
	switch reason {
	case "cold", "warming", "draining":
		h.fallback = true
		// The state subscription may have observed READY just before this
		// fallback answer finished. This is still a handover: the answer
		// came from the fallback, and the next request goes to the GPU.
		if h.seenState && h.state == wake.Ready && !h.notified {
			h.notified = true
			h.fallback = false
			notifyReady = true
		}
	}
	if reason == "draining" && h.draining && !h.reclaimNotify {
		h.reclaimNotify = true
		notifyReclaimed = true
	}
	h.mu.Unlock()
	if notifyReclaimed {
		go h.notifyReclaimed()
	}
	if notifyReady {
		go h.notify()
	}
}

// State observes a GPU state. Only a transition into READY after the
// fallback answered for an unavailable GPU notifies.
func (h *Handover) State(s wake.State) {
	notifyNow := false
	h.mu.Lock()
	switch s {
	case wake.Ready:
		notifyNow = h.seenState && h.state != wake.Ready && h.fallback && !h.notified
		h.fallback = false
		h.draining = false
		h.reclaimNotify = false
		if notifyNow {
			h.notified = true
		}
	case wake.Draining:
		h.draining = true
		// This reclaim opens a new ready period: the replacement
		// becoming ready is a handover back to the GPU, even though
		// the previous instance was ready before it left.
		h.notified = false
	default:
		h.draining = false
		if h.seenState && (h.state == wake.Ready || s == wake.Cold && h.state != wake.Cold) {
			h.fallback = false
		}
		h.reclaimNotify = false
		h.notified = false
	}
	h.state, h.seenState = s, true
	h.mu.Unlock()

	if notifyNow {
		go h.notify()
	}
}

func (h *Handover) notify() {
	h.log.Info("GPU model is ready; new requests use the GPU instead of the fallback")
	h.send(GPUReadyTitle, GPUReadyMessage)
}

func (h *Handover) notifyReclaimed() {
	h.log.Info("the GPU is being reclaimed; new requests use the fallback", slog.String("provider", h.fallbackProvider))
	h.send(ReclaimedTitle, ReclaimedBody(h.fallbackProvider))
}

func (h *Handover) send(title, body string) {
	if err := h.notifier.Notify(context.Background(), title, body); err != nil && !errors.Is(err, ErrUnavailable) {
		h.log.Warn("show the notification", slog.String("error", err.Error()))
	}
}

// Watch subscribes to src and follows its state until ctx ends. It reads the
// state after subscribing, so that a change between the two is not lost.
func (h *Handover) Watch(ctx context.Context, src wake.StateSource) {
	ch, stop := src.Subscribe()
	defer stop()
	h.State(src.State())
	for {
		select {
		case <-ctx.Done():
			return
		case s := <-ch:
			h.State(s)
		}
	}
}
