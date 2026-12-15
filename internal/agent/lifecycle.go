package agent

import (
	"sync"
	"time"
)

// State is what /healthz reports.
type State string

// The agent's states.
const (
	Starting State = "starting" // vLLM doesn't answer yet, or no longer does
	Ready    State = "ready"
	Draining State = "draining" // Spot notice, or the group is being set to 0
)

// Why the agent turns the instance off.
const (
	reasonIdle        = "idle_timeout"
	reasonMaxUptime   = "max_uptime"
	reasonBootTimeout = "boot_timeout"
)

// unhealthyAfter is how many health checks in a row must fail before a ready
// vLLM counts as gone, so one slow answer doesn't turn requests away.
const unhealthyAfter = 3

// scaleDownRetry spaces out the calls when turning the instance off fails.
const scaleDownRetry = 10 * time.Second

// lifecycle holds what decides the agent's state and when the instance is
// turned off. Every method is safe for concurrent use.
type lifecycle struct {
	now func() time.Time

	launch      time.Time // when the instance was launched
	start       time.Time // when this agent started
	idleTimeout time.Duration
	maxUptime   time.Duration
	bootTimeout time.Duration
	grace       time.Duration // how long a scale-down may take to stop us

	mu           sync.Mutex
	healthy      bool
	failures     int
	firstReady   time.Time // zero until vLLM answered once
	lastActivity time.Time // when the last counted request ended
	inflight     int
	spot         bool
	stoppedAt    time.Time // when we decided to set the group to 0, else zero
	notBefore    time.Time // no claim before this, after a failed call
}

func (l *lifecycle) state() State {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.stateLocked()
}

func (l *lifecycle) stateLocked() State {
	switch {
	case l.spot || !l.stoppedAt.IsZero():
		return Draining
	case l.healthy:
		return Ready
	default:
		return Starting
	}
}

// snapshot returns the state and the number of requests in flight.
func (l *lifecycle) snapshot() (State, int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.stateLocked(), l.inflight
}

// setHealth records one health check of vLLM. It reports whether this one
// made vLLM ready for the first time.
func (l *lifecycle) setHealth(ok bool) (first bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !ok {
		if l.failures++; l.failures >= unhealthyAfter {
			l.healthy = false
		}
		return false
	}
	l.failures, l.healthy = 0, true
	if l.firstReady.IsZero() {
		l.firstReady = l.now()
		return true
	}
	return false
}

// admit lets a request in when the agent is ready. release must be called
// when it ends; it is nil when the request is refused. activity says whether
// the request restarts the idle clock.
func (l *lifecycle) admit(activity bool) (release func(), state State) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if state = l.stateLocked(); state != Ready {
		return nil, state
	}
	l.inflight++
	return func() {
		l.mu.Lock()
		defer l.mu.Unlock()
		l.inflight--
		if activity {
			l.lastActivity = l.now()
		}
	}, state
}

// spotNotice moves the agent to draining for good.
func (l *lifecycle) spotNotice() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.spot = true
}

// claimScaleDown decides whether the instance should be turned off now. When
// it should, the agent is draining from this moment, so no request slips in
// between the decision and the call, and no second caller gets a claim.
//
// After a Spot notice it never claims: the group must stay at 1 so that it
// launches a replacement.
func (l *lifecycle) claimScaleDown() (reason string, ok bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	if l.spot || now.Before(l.notBefore) {
		return "", false
	}
	if !l.stoppedAt.IsZero() {
		if now.Sub(l.stoppedAt) < l.grace {
			return "", false
		}
		// Still running long after asking for 0: something set the group
		// back to 1 first. Serve again, and count idleness from now.
		l.stoppedAt, l.lastActivity = time.Time{}, now
	}
	switch {
	case now.Sub(l.launch) >= l.maxUptime:
		reason = reasonMaxUptime
	case l.firstReady.IsZero():
		// The idle clock doesn't run while booting, which includes the
		// first mirror of the weights; a boot that never ends does.
		if now.Sub(l.start) < l.bootTimeout {
			return "", false
		}
		reason = reasonBootTimeout
	case l.inflight == 0 && now.Sub(l.idleSinceLocked()) >= l.idleTimeout:
		reason = reasonIdle
	default:
		return "", false
	}
	l.stoppedAt = now
	return reason, true
}

// releaseClaim is called when turning the instance off failed, so that it is
// tried again shortly.
func (l *lifecycle) releaseClaim() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.stoppedAt, l.notBefore = time.Time{}, l.now().Add(scaleDownRetry)
}

func (l *lifecycle) idleSinceLocked() time.Time {
	if l.lastActivity.After(l.firstReady) {
		return l.lastActivity
	}
	return l.firstReady
}

// idle is how long the agent has had nothing to do: zero while a request is
// in flight and before vLLM was first ready.
func (l *lifecycle) idle() time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.firstReady.IsZero() || l.inflight > 0 {
		return 0
	}
	return l.now().Sub(l.idleSinceLocked())
}

func (l *lifecycle) spotNoticed() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.spot
}
