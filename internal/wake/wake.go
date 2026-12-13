// Package wake tracks whether the GPU backend can take requests (PLAN.md,
// Phase 3; step ② of the flow view) and wakes it. Solo mode gets an
// Auto Scaling group implementation in Phase 8 and cluster mode a
// Kubernetes one in Phase 15; the fake here is for tests.
package wake

import (
	"context"
	"sync"
)

// State is the GPU backend's state.
type State int

// States.
const (
	Cold     State = iota // no instance: requests follow the cold policy
	Warming               // waking: requests follow the cold policy
	Ready                 // requests go to the GPU
	Draining              // being reclaimed: new requests follow the cold policy
)

func (s State) String() string {
	switch s {
	case Cold:
		return "COLD"
	case Warming:
		return "WARMING"
	case Ready:
		return "READY"
	case Draining:
		return "DRAINING"
	default:
		return "UNKNOWN"
	}
}

// StateSource reports the backend's state and wakes it.
type StateSource interface {
	// State returns the current state.
	State() State
	// Wake asks for the backend to start. It returns once the request is
	// made, not when the backend is ready. Callers make sure there is only
	// one Wake per cold period.
	Wake(ctx context.Context) error
	// Subscribe returns a channel that gets the latest state after every
	// change, and a function that ends the subscription. A slow reader
	// misses intermediate states but always sees the latest one.
	Subscribe() (<-chan State, func())
}

// Broadcaster sends state changes to subscribers. Implementations of
// StateSource embed it. Its zero value is ready to use.
type Broadcaster struct {
	mu   sync.Mutex
	subs map[chan State]struct{}
}

// Subscribe implements StateSource.Subscribe.
func (b *Broadcaster) Subscribe() (<-chan State, func()) {
	ch := make(chan State, 1)
	b.mu.Lock()
	if b.subs == nil {
		b.subs = make(map[chan State]struct{})
	}
	b.subs[ch] = struct{}{}
	b.mu.Unlock()
	var once sync.Once
	return ch, func() {
		once.Do(func() {
			b.mu.Lock()
			delete(b.subs, ch)
			b.mu.Unlock()
		})
	}
}

// Publish sends s to every subscriber, replacing a state it hasn't read.
func (b *Broadcaster) Publish(s State) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for ch := range b.subs {
		select {
		case <-ch: // drop the unread state
		default:
		}
		ch <- s // the buffer is free and only Publish sends, under mu
	}
}
