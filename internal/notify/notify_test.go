package notify_test

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/momoElbn/vramless/internal/notify"
	"github.com/momoElbn/vramless/internal/wake"
)

type recorder struct {
	mu     sync.Mutex
	titles []string
	bodies []string
	err    error
}

func (r *recorder) Notify(_ context.Context, title, body string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.titles = append(r.titles, title)
	r.bodies = append(r.bodies, body)
	return r.err
}

func (r *recorder) calls() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []string
	for i := range r.titles {
		out = append(out, r.titles[i]+": "+r.bodies[i])
	}
	return out
}

func quiet() *slog.Logger { return slog.New(slog.DiscardHandler) }

func TestCommandNotification(t *testing.T) {
	type call struct {
		name string
		args []string
	}
	var calls []call
	run := func(_ context.Context, name string, args ...string) ([]byte, error) {
		calls = append(calls, call{name, args})
		return nil, nil
	}
	mac := notify.New("darwin", run)
	if err := mac.Notify(t.Context(), "Vramless", notify.GPUReadyMessage); err != nil {
		t.Fatal(err)
	}
	if len(calls) != 1 || calls[0].name != "osascript" {
		t.Fatalf("calls = %+v", calls)
	}
	// The text is passed as AppleScript arguments: it is never parsed as
	// script syntax, so quotes and backslashes can't inject anything.
	args := strings.Join(calls[0].args, "\n")
	for _, want := range []string{"display notification (item 1 of argv) with title (item 2 of argv)",
		notify.GPUReadyMessage + "\nVramless"} {
		if !strings.Contains(args, want) {
			t.Errorf("args lack %q:\n%s", want, args)
		}
	}

	calls = nil
	linux := notify.New("linux", run)
	if err := linux.Notify(t.Context(), "Vramless", "line one\nline two"); err != nil {
		t.Fatal(err)
	}
	if got := calls[0].name; got != "notify-send" {
		t.Errorf("ran %q", got)
	}
	if got := calls[0].args[len(calls[0].args)-1]; got != "line one line two" {
		t.Errorf("body = %q", got)
	}
	if err := notify.New("windows", run).Notify(t.Context(), "Vramless", "ready"); !errors.Is(err, notify.ErrUnavailable) {
		t.Errorf("windows: %v", err)
	}
}

func TestCommandFailureAndTimeout(t *testing.T) {
	failed := notify.New("darwin", func(context.Context, string, ...string) ([]byte, error) {
		return []byte("not allowed"), errors.New("exit status 1")
	})
	err := failed.Notify(t.Context(), "t", "b")
	if err == nil || !strings.Contains(err.Error(), "not allowed") || !strings.Contains(err.Error(), "exit status 1") {
		t.Errorf("err = %v", err)
	}

	started := make(chan struct{})
	slow := notify.New("darwin", func(ctx context.Context, _ string, _ ...string) ([]byte, error) {
		close(started)
		<-ctx.Done()
		return nil, ctx.Err()
	})
	done := make(chan error, 1)
	go func() { done <- slow.Notify(context.Background(), "t", "b") }()
	<-started
	select {
	case err := <-done:
		if err == nil {
			t.Error("a timed-out notification succeeded")
		}
	case <-time.After(7 * time.Second):
		t.Fatal("the notification didn't time out")
	}
}

func TestHandoverNotifiesOnceAfterFallbackAndReady(t *testing.T) {
	fake := &recorder{}
	h := notify.NewHandover(fake, quiet())
	h.State(wake.Warming)
	h.State(wake.Ready) // no fallback answered: the configured fallback alone isn't enough
	if got := fake.calls(); len(got) != 0 {
		t.Fatalf("notifications = %v", got)
	}

	h.State(wake.Warming)
	h.FallbackUsed("warming")
	h.State(wake.Ready)
	h.State(wake.Ready) // every ready poll after it
	waitFor(t, func() bool { return len(fake.calls()) == 1 })
	want := notify.GPUReadyTitle + ": " + notify.GPUReadyMessage
	if got := fake.calls(); got[0] != want {
		t.Fatalf("notification = %q, want %q", got[0], want)
	}
}

func TestHandoverTracksTheRealSubscription(t *testing.T) {
	fake := &recorder{}
	h := notify.NewHandover(fake, quiet())
	src := wake.NewFake(wake.Cold)
	h.State(src.State()) // the watcher starts while the GPU is cold
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	go h.Watch(ctx, src)

	h.FallbackUsed("cold")
	src.Set(wake.Warming)
	src.Set(wake.Ready)
	waitFor(t, func() bool { return len(fake.calls()) == 1 })
	src.Set(wake.Ready)
	h.State(wake.Ready)
	time.Sleep(10 * time.Millisecond)
	if got := fake.calls(); len(got) != 1 {
		t.Fatalf("notifications after repeats = %v", got)
	}
}

func TestHandoverStartsAgainAfterALaterColdStart(t *testing.T) {
	fake := &recorder{}
	h := notify.NewHandover(fake, quiet())
	h.State(wake.Cold)
	h.FallbackUsed("cold")
	h.State(wake.Warming)
	h.State(wake.Ready)
	waitFor(t, func() bool { return len(fake.calls()) == 1 })

	// A reclaim: fallback answers while draining (reclaim notification),
	// then the replacement is ready (a fresh handover notification).
	h.State(wake.Draining)
	h.FallbackUsed("draining")
	waitFor(t, func() bool { return len(fake.calls()) == 2 })
	h.State(wake.Ready)
	waitFor(t, func() bool { return len(fake.calls()) == 3 })
}

func TestHandoverIgnoresFallbackForAReadyGPU(t *testing.T) {
	for _, reason := range []string{"overload", "gpu_failed"} {
		t.Run(reason, func(t *testing.T) {
			fake := &recorder{}
			h := notify.NewHandover(fake, quiet())
			h.State(wake.Ready)
			h.FallbackUsed(reason)
			h.State(wake.Warming)
			h.State(wake.Ready)
			if got := fake.calls(); len(got) != 0 {
				t.Fatalf("notifications = %v", got)
			}
		})
	}
}

func TestHandoverDoesNotGoStaleAcrossAStop(t *testing.T) {
	fake := &recorder{}
	h := notify.NewHandover(fake, quiet())
	h.State(wake.Warming)
	h.FallbackUsed("warming")
	h.State(wake.Cold)
	h.State(wake.Warming)
	h.State(wake.Ready)
	if got := fake.calls(); len(got) != 0 {
		t.Fatalf("notifications = %v", got)
	}
}

func TestHandoverIsFlaggedWhenFallbackEndsAfterReady(t *testing.T) {
	fake := &recorder{}
	h := notify.NewHandover(fake, quiet())
	h.State(wake.Warming)
	h.State(wake.Ready)
	// The fallback's answer began while the GPU was starting and finishes
	// after the gateway saw READY.
	h.FallbackUsed("warming")
	waitFor(t, func() bool { return len(fake.calls()) == 1 })
	if got := fake.calls(); len(got) != 1 {
		t.Fatalf("notifications = %v", got)
	}
}

func TestHandoverFailureIsBestEffort(t *testing.T) {
	fake := &recorder{err: errors.New("no notification daemon")}
	h := notify.NewHandover(fake, quiet())
	h.State(wake.Warming)
	h.FallbackUsed("warming")
	h.State(wake.Ready) // must not panic or retry
	waitFor(t, func() bool { return len(fake.calls()) == 1 })
	if got := fake.calls(); len(got) != 1 {
		t.Fatalf("calls = %v", got)
	}
}

func TestFallbackUsedNotifiesWhenReadyWasSeenFirst(t *testing.T) {
	fake := &recorder{}
	h := notify.NewHandover(fake, quiet())
	h.State(wake.Warming)
	h.State(wake.Ready)
	h.FallbackUsed("warming")
	waitFor(t, func() bool { return len(fake.calls()) == 1 })
}

func waitFor(t *testing.T, done func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for !done() && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if !done() {
		t.Fatal("timed out")
	}
}

func TestReclaimedNotificationNamesTheProvider(t *testing.T) {
	for _, tc := range []struct{ provider, want string }{
		{"Amazon Bedrock", "Amazon Bedrock"},
		{"OpenRouter", "OpenRouter"},
		{"your API", "your API"},
		{"", "the fallback"},
	} {
		t.Run(tc.provider, func(t *testing.T) {
			fake := &recorder{}
			h := notify.NewHandover(fake, quiet(), tc.provider)
			h.State(wake.Ready)
			h.State(wake.Draining)
			h.FallbackUsed("draining")
			waitFor(t, func() bool { return len(fake.calls()) == 1 })
			want := notify.ReclaimedTitle + ": AWS reclaimed the GPU; new requests now use the fallback through " + tc.want + " until the replacement is ready."
			if got := fake.calls()[0]; got != want {
				t.Fatalf("notification = %q, want %q", got, want)
			}
			// The next fallback answer during the same reclaim is silent.
			h.FallbackUsed("draining")
			time.Sleep(10 * time.Millisecond)
			if got := fake.calls(); len(got) != 1 {
				t.Fatalf("notifications = %v", got)
			}
		})
	}
}

func TestReclaimedNotificationWaitsForAFallbackAnswer(t *testing.T) {
	fake := &recorder{}
	h := notify.NewHandover(fake, quiet(), "Amazon Bedrock")
	h.State(wake.Ready)
	h.State(wake.Draining)
	time.Sleep(10 * time.Millisecond)
	if got := fake.calls(); len(got) != 0 {
		t.Fatalf("notified before the fallback answered: %v", got)
	}
}

func TestReclaimedNotificationNeverFollowsWaitOrCold(t *testing.T) {
	fake := &recorder{}
	h := notify.NewHandover(fake, quiet(), "Amazon Bedrock")
	h.State(wake.Draining)
	// A request under the wait policy is answered by the GPU, not the
	// fallback; the gateway never calls FallbackUsed for it.
	h.State(wake.Cold)
	h.State(wake.Warming)
	h.State(wake.Ready)
	if got := fake.calls(); len(got) != 0 {
		t.Fatalf("notifications = %v", got)
	}
}
