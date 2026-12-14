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
	// Subscribe returns a channel that gets every new state, in order, and
	// a function that ends the subscription. A reader that falls more than
	// SubscribeBuffer changes behind loses the oldest ones, never the
	// latest.
	Subscribe() (<-chan State, func())
}

// SubscribeBuffer is how many unread state changes a subscription keeps.
// Changes are minutes apart, so a reader only falls behind in tests.
const SubscribeBuffer = 16

// Broadcaster sends state changes to subscribers. Implementations of
// StateSource embed it. Its zero value is ready to use.
type Broadcaster struct {
	mu   sync.Mutex
	subs map[chan State]struct{}
}

// Subscribe implements StateSource.Subscribe.
func (b *Broadcaster) Subscribe() (<-chan State, func()) {
	ch := make(chan State, SubscribeBuffer)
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

// Publish sends s to every subscriber. When a subscriber's buffer is full,
// its oldest unread state is dropped to make room.
func (b *Broadcaster) Publish(s State) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for ch := range b.subs {
		select {
		case ch <- s:
		default:
			select {
			case <-ch: // drop the oldest
			default:
			}
			ch <- s // there is room now: only Publish sends, under mu
		}
	}
}

// Static is a StateSource whose state never changes and whose Wake does
// nothing. `vramless serve --backend-url` uses Static(Ready): that backend
// is started and stopped by hand.
type Static State

var _ StateSource = Static(Ready)

// State implements StateSource.
func (s Static) State() State { return State(s) }

// Wake implements StateSource. It does nothing.
func (Static) Wake(context.Context) error { return nil }

// Subscribe implements StateSource. The state never changes, so the
// channel never receives.
func (Static) Subscribe() (<-chan State, func()) { return make(chan State), func() {} }
