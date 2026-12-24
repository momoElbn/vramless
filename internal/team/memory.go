package team

import (
	"context"
	"fmt"
	"net/netip"
	"slices"
	"sync"
	"time"
)

// Memory is a Store in memory. It is what the tests run against, and it is
// the reference for the admission semantics the DynamoDB store follows: a
// join or a context change checks the capacity and reserves it under one lock,
// so two members can't take the last slot at once.
type Memory struct {
	mu sync.Mutex
	// members by UserID, in join order.
	members []Member
	index   map[string]int
	// usage by UserID, then by day.
	usage map[string]map[string]*Usage
	// heartbeatAfter is how long a heartbeat counts as active; zero means
	// the default.
	heartbeatAfter time.Duration
	now            func() time.Time
}

var _ Store = (*Memory)(nil)

// NewMemory returns an empty in-memory store. now defaults to time.Now;
// heartbeatAfter defaults to DefaultHeartbeatAfter.
func NewMemory() *Memory {
	return &Memory{
		index: map[string]int{},
		usage: map[string]map[string]*Usage{},
		now:   time.Now,
	}
}

// DefaultHeartbeatAfter is how long a member's heartbeat counts as active.
const DefaultHeartbeatAfter = 90 * time.Second

// SetHeartbeatAfter changes how long a heartbeat counts as active; for tests.
func (m *Memory) SetHeartbeatAfter(d time.Duration) { m.heartbeatAfter = d }

// SetNow changes the clock; for tests.
func (m *Memory) SetNow(f func() time.Time) { m.now = f }

func (m *Memory) after() time.Duration {
	if m.heartbeatAfter > 0 {
		return m.heartbeatAfter
	}
	return DefaultHeartbeatAfter
}

func (m *Memory) Join(_ context.Context, mem Member, cap Capacity) (Result, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.index[mem.UserID]; ok {
		return Result{}, fmt.Errorf("%w: %s", ErrExists, mem.UserID)
	}
	if !mem.Context.Valid() {
		return Result{}, fmt.Errorf("context %d: use 512K or 1M", int(mem.Context))
	}
	r := admit(m.snapshotLocked(), "", cap)
	if !admits(r, mem.Context) {
		return r, nil
	}
	mem.State = StateActive
	mem.Joined = m.now().UTC()
	mem.Heartbeat = mem.Joined
	m.index[mem.UserID] = len(m.members)
	m.members = append(m.members, mem)
	r.Admitted = true
	return r, nil
}

func (m *Memory) ChangeContext(_ context.Context, userID string, c Context, cap Capacity) (Result, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	i, ok := m.index[userID]
	if !ok {
		return Result{}, fmt.Errorf("%w: %s", ErrNotFound, userID)
	}
	if !c.Valid() {
		return Result{}, fmt.Errorf("context %d: use 512K or 1M", int(c))
	}
	// The member's own current reservation is not counted against them.
	r := admit(m.snapshotLocked(), userID, cap)
	if !admits(r, c) {
		return r, nil
	}
	m.members[i].Context = c
	return Result{Admitted: true, Fits512K: r.Fits512K, Fits1M: r.Fits1M}, nil
}

func (m *Memory) Leave(_ context.Context, userID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	i, ok := m.index[userID]
	if !ok {
		return fmt.Errorf("%w: %s", ErrNotFound, userID)
	}
	m.members = slices.Delete(m.members, i, i+1)
	delete(m.index, userID)
	for id, j := range m.index {
		if j > i {
			m.index[id] = j - 1
		}
	}
	return nil
}

func (m *Memory) GetMember(_ context.Context, userID string) (Member, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	i, ok := m.index[userID]
	if !ok {
		return Member{}, fmt.Errorf("%w: %s", ErrNotFound, userID)
	}
	return m.withState(m.members[i]), nil
}

func (m *Memory) ListMembers(_ context.Context) ([]Member, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]Member, len(m.members))
	for i, mem := range m.members {
		out[i] = m.withState(mem)
	}
	return out, nil
}

func (m *Memory) Heartbeat(_ context.Context, userID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	i, ok := m.index[userID]
	if !ok {
		return fmt.Errorf("%w: %s", ErrNotFound, userID)
	}
	m.members[i].Heartbeat = m.now().UTC()
	return nil
}

func (m *Memory) SetAddress(_ context.Context, userID string, addr netip.Addr) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	i, ok := m.index[userID]
	if !ok {
		return fmt.Errorf("%w: %s", ErrNotFound, userID)
	}
	m.members[i].Address = addr
	return nil
}

func (m *Memory) RecordUsage(_ context.Context, userID string, prompt, completion int) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	days, ok := m.usage[userID]
	if !ok {
		days = map[string]*Usage{}
		m.usage[userID] = days
	}
	day := Day(m.now())
	u, ok := days[day]
	if !ok {
		u = &Usage{UserID: userID, Day: day}
		days[day] = u
	}
	u.Requests++
	u.PromptTokens += prompt
	u.CompletionTokens += completion
	return nil
}

func (m *Memory) Usage(_ context.Context, day string) ([]Usage, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Usage
	for _, days := range m.usage {
		if u, ok := days[day]; ok {
			out = append(out, *u)
		}
	}
	slices.SortFunc(out, func(a, b Usage) int { return compareStrings(a.UserID, b.UserID) })
	return out, nil
}

func (m *Memory) Close() error { return nil }

// snapshotLocked returns the members with their state computed, for admit.
// The caller holds the lock.
func (m *Memory) snapshotLocked() []Member {
	out := make([]Member, len(m.members))
	for i, mem := range m.members {
		out[i] = m.withState(mem)
	}
	return out
}

// withState computes a member's state from its heartbeat.
func (m *Memory) withState(mem Member) Member {
	if m.now().Sub(mem.Heartbeat) > m.after() {
		mem.State = StateOffline
	} else {
		mem.State = StateActive
	}
	return mem
}

// admits reports whether a context fits in the result.
func admits(r Result, c Context) bool {
	switch c {
	case Context512K:
		return r.Fits512K
	case Context1M:
		return r.Fits1M
	}
	return false
}

func compareStrings(a, b string) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}
