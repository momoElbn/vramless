package wake

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

func recv(t *testing.T, ch <-chan State) State {
	t.Helper()
	select {
	case s := <-ch:
		return s
	case <-time.After(time.Second):
		t.Fatal("no state received")
		return 0
	}
}

func TestStateString(t *testing.T) {
	for s, want := range map[State]string{Cold: "COLD", Warming: "WARMING", Ready: "READY", Draining: "DRAINING", State(9): "UNKNOWN"} {
		if s.String() != want {
			t.Errorf("%d.String() = %q, want %q", int(s), s.String(), want)
		}
	}
}

func TestFakeWakeAndSet(t *testing.T) {
	f := NewFake(Cold)
	ch, stop := f.Subscribe()
	defer stop()
	if err := f.Wake(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := recv(t, ch); got != Warming || f.State() != Warming {
		t.Fatalf("after Wake: published %v, state %v", got, f.State())
	}
	f.Set(Ready)
	if got := recv(t, ch); got != Ready {
		t.Fatalf("published %v, want READY", got)
	}
	// Waking a ready backend changes nothing but is counted.
	if err := f.Wake(t.Context()); err != nil || f.State() != Ready || f.Wakes() != 2 {
		t.Fatalf("Wake on READY: err %v, state %v, wakes %d", err, f.State(), f.Wakes())
	}
}

func TestFakeWakeErr(t *testing.T) {
	f := NewFake(Cold)
	f.WakeErr = errors.New("boom")
	if err := f.Wake(context.Background()); err == nil || f.State() != Cold {
		t.Fatalf("Wake = %v, state %v", err, f.State())
	}
}

func TestSlowSubscriberGetsLatest(t *testing.T) {
	var b Broadcaster
	ch, stop := b.Subscribe()
	defer stop()
	b.Publish(Warming)
	b.Publish(Ready)
	b.Publish(Draining)
	if got := recv(t, ch); got != Draining {
		t.Fatalf("got %v, want the latest, DRAINING", got)
	}
	select {
	case s := <-ch:
		t.Fatalf("extra state %v", s)
	default:
	}
}

func TestUnsubscribe(t *testing.T) {
	var b Broadcaster
	ch, stop := b.Subscribe()
	stop()
	stop() // twice is fine
	b.Publish(Ready)
	select {
	case s := <-ch:
		t.Fatalf("got %v after unsubscribing", s)
	default:
	}
}

func TestConcurrentPublish(t *testing.T) {
	f := NewFake(Cold)
	var wg sync.WaitGroup
	for i := range 50 {
		wg.Add(2)
		go func() { defer wg.Done(); f.Set(State(i % 4)) }()
		go func() { defer wg.Done(); _, stop := f.Subscribe(); stop() }()
	}
	wg.Wait()
}
