package wake

import (
	"context"
	"sync"
	"sync/atomic"
)

// Fake is a StateSource for tests. Wake moves it from COLD to WARMING;
// tests move it on with Set.
type Fake struct {
	Broadcaster
	mu    sync.Mutex
	state State
	wakes atomic.Int64
	// WakeErr is returned by Wake when set before use.
	WakeErr error
}

var _ StateSource = (*Fake)(nil)

// NewFake returns a Fake in state s.
func NewFake(s State) *Fake { return &Fake{state: s} }

// State implements StateSource.
func (f *Fake) State() State {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.state
}

// Wake implements StateSource. It counts the call.
func (f *Fake) Wake(context.Context) error {
	f.wakes.Add(1)
	if f.WakeErr != nil {
		return f.WakeErr
	}
	f.mu.Lock()
	moved := f.state == Cold
	if moved {
		f.state = Warming
	}
	f.mu.Unlock()
	if moved {
		f.Publish(Warming)
	}
	return nil
}

// Set changes the state and tells subscribers.
func (f *Fake) Set(s State) {
	f.mu.Lock()
	f.state = s
	f.mu.Unlock()
	f.Publish(s)
}

// Wakes returns how many times Wake was called.
func (f *Fake) Wakes() int { return int(f.wakes.Load()) }
