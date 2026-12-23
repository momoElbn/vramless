package team

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestParseContext(t *testing.T) {
	for _, tc := range []struct {
		in   string
		want Context
	}{
		{"512k", Context512K},
		{"512K", Context512K},
		{"1m", Context1M},
		{"1M", Context1M},
		{"1048576", Context1M},
	} {
		got, err := ParseContext(tc.in)
		if err != nil {
			t.Errorf("ParseContext(%q): %v", tc.in, err)
			continue
		}
		if got != tc.want {
			t.Errorf("ParseContext(%q) = %d, want %d", tc.in, got, tc.want)
		}
	}
	for _, in := range []string{"", "256k", "abc", "0"} {
		if _, err := ParseContext(in); err == nil {
			t.Errorf("ParseContext(%q): want an error", in)
		}
	}
}

func TestContextUnits(t *testing.T) {
	if Context512K.Units() != 1 || Context1M.Units() != 2 {
		t.Errorf("units: 512K = %d, 1M = %d, want 1 and 2", Context512K.Units(), Context1M.Units())
	}
}

func TestMemoryJoinAndList(t *testing.T) {
	ctx := context.Background()
	s := NewMemory()
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	s.SetNow(func() time.Time { return now })

	r, err := s.Join(ctx, Member{UserID: "u1", Username: "alice", Context: Context1M}, Capacity{Measured: false})
	if err != nil {
		t.Fatal(err)
	}
	if !r.Admitted {
		t.Fatal("an unmeasured team admits everyone")
	}
	members, err := s.ListMembers(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(members) != 1 || members[0].UserID != "u1" || members[0].State != StateActive {
		t.Fatalf("members = %+v", members)
	}

	// A second member joins; order is preserved.
	if _, err := s.Join(ctx, Member{UserID: "u2", Username: "bob", Context: Context512K}, Capacity{}); err != nil {
		t.Fatal(err)
	}
	members, _ = s.ListMembers(ctx)
	if len(members) != 2 || members[0].UserID != "u1" || members[1].UserID != "u2" {
		t.Fatalf("members = %+v", members)
	}

	// Joining twice is refused.
	if _, err := s.Join(ctx, Member{UserID: "u1", Context: Context1M}, Capacity{}); !errors.Is(err, ErrExists) {
		t.Errorf("re-join: %v, want ErrExists", err)
	}
}

func TestMemoryHeartbeatState(t *testing.T) {
	ctx := context.Background()
	s := NewMemory()
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	s.SetNow(func() time.Time { return now })
	s.SetHeartbeatAfter(time.Minute)

	if _, err := s.Join(ctx, Member{UserID: "u1", Username: "alice", Context: Context1M}, Capacity{}); err != nil {
		t.Fatal(err)
	}
	// Just before the heartbeat goes stale: active.
	now = now.Add(59 * time.Second)
	m, err := s.GetMember(ctx, "u1")
	if err != nil {
		t.Fatal(err)
	}
	if m.State != StateActive {
		t.Errorf("state = %s, want active", m.State)
	}
	// After a heartbeat: active again, for another timeout.
	_ = s.Heartbeat(ctx, "u1")
	now = now.Add(59 * time.Second) // within a minute of the new heartbeat
	m, _ = s.GetMember(ctx, "u1")
	if m.State != StateActive {
		t.Errorf("state after heartbeat = %s, want active", m.State)
	}
	now = now.Add(2 * time.Minute) // past the timeout since the heartbeat
	m, _ = s.GetMember(ctx, "u1")
	if m.State != StateOffline {
		t.Errorf("state past the timeout = %s, want offline", m.State)
	}
	// Without one, offline past the timeout.
	s2 := NewMemory()
	s2.SetNow(func() time.Time { return now })
	s2.SetHeartbeatAfter(time.Minute)
	_, _ = s2.Join(ctx, Member{UserID: "u1", Context: Context1M}, Capacity{})
	now = now.Add(2 * time.Minute)
	m, _ = s2.GetMember(ctx, "u1")
	if m.State != StateOffline {
		t.Errorf("state = %s, want offline", m.State)
	}
}

func TestMemoryCapacityEnforcement(t *testing.T) {
	ctx := context.Background()
	s := NewMemory()
	// A budget of 4 units: two 1M sessions, or four 512K, or a mix.
	cap := Capacity{Units: 4, Measured: true}

	r, err := s.Join(ctx, Member{UserID: "u1", Context: Context1M}, cap)
	if err != nil {
		t.Fatal(err)
	}
	if !r.Admitted || !r.Fits1M {
		t.Fatalf("first 1M: %+v", r)
	}
	// Two 1M fill the budget.
	if _, err := s.Join(ctx, Member{UserID: "u2", Context: Context1M}, cap); err != nil {
		t.Fatal(err)
	}
	// A third 1M does not fit, and neither does a 512K (2 + 2 + 1 > 4).
	r, err = s.Join(ctx, Member{UserID: "u3", Context: Context1M}, cap)
	if err != nil {
		t.Fatal(err)
	}
	if r.Admitted {
		t.Error("a third 1M was admitted into a full budget")
	}
	if r.Fits1M || r.Fits512K {
		t.Errorf("a full budget fits something: %+v", r)
	}
	// The refused member was not made.
	if _, err := s.GetMember(ctx, "u3"); !errors.Is(err, ErrNotFound) {
		t.Errorf("refused member exists: %v", err)
	}
}

func TestMemoryOffers512KWhen1MDoesntFit(t *testing.T) {
	ctx := context.Background()
	s := NewMemory()
	cap := Capacity{Units: 3, Measured: true}
	// One 1M (2 units) leaves 1 unit: a 512K fits, another 1M does not.
	if _, err := s.Join(ctx, Member{UserID: "u1", Context: Context1M}, cap); err != nil {
		t.Fatal(err)
	}
	r, err := s.Join(ctx, Member{UserID: "u2", Context: Context1M}, cap)
	if err != nil {
		t.Fatal(err)
	}
	if r.Admitted || r.Fits1M {
		t.Errorf("second 1M admitted: %+v", r)
	}
	if !r.Fits512K {
		t.Errorf("a 512K should fit with one unit left: %+v", r)
	}
}

func TestMemoryChangeContext(t *testing.T) {
	ctx := context.Background()
	s := NewMemory()
	cap := Capacity{Units: 2, Measured: true}
	if _, err := s.Join(ctx, Member{UserID: "u1", Context: Context1M}, cap); err != nil {
		t.Fatal(err)
	}
	// Down to 512K frees a unit.
	r, err := s.ChangeContext(ctx, "u1", Context512K, cap)
	if err != nil {
		t.Fatal(err)
	}
	if !r.Admitted {
		t.Fatalf("512K change: %+v", r)
	}
	m, _ := s.GetMember(ctx, "u1")
	if m.Context != Context512K {
		t.Errorf("context = %d, want 512K", m.Context)
	}
	// Back up to 1M fits (it is the only member).
	if _, err := s.ChangeContext(ctx, "u1", Context1M, cap); err != nil {
		t.Fatal(err)
	}
	// With the budget full from another angle: a member cannot grow past it.
	s2 := NewMemory()
	cap2 := Capacity{Units: 2, Measured: true}
	_, _ = s2.Join(ctx, Member{UserID: "a", Context: Context1M}, cap2)
	r, err = s2.ChangeContext(ctx, "a", Context1M, cap2) // already 1M, still fits
	if err != nil || !r.Admitted {
		t.Errorf("same context: %+v %v", r, err)
	}
}

func TestMemoryChangeContextRefusedKeepsOld(t *testing.T) {
	ctx := context.Background()
	s := NewMemory()
	cap := Capacity{Units: 3, Measured: true}
	_, _ = s.Join(ctx, Member{UserID: "u1", Context: Context512K}, cap)
	_, _ = s.Join(ctx, Member{UserID: "u2", Context: Context1M}, cap) // budget now full
	// u1 moving 512K -> 1M releases its own 512K, but u2's 1M (2 units) plus
	// a 1M (2) is 4, over the 3-unit budget: refused, u1 keeps 512K.
	r, err := s.ChangeContext(ctx, "u1", Context1M, cap)
	if err != nil {
		t.Fatal(err)
	}
	if r.Admitted {
		t.Error("a 1M change was admitted into a budget that cannot hold it")
	}
	m, _ := s.GetMember(ctx, "u1")
	if m.Context != Context512K {
		t.Errorf("context = %d, want the old 512K kept", m.Context)
	}
	// u2 leaving frees the 1M, so u1 can then move up.
	if err := s.Leave(ctx, "u2"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ChangeContext(ctx, "u1", Context1M, cap); err != nil {
		t.Fatal(err)
	}
	m, _ = s.GetMember(ctx, "u1")
	if m.Context != Context1M {
		t.Errorf("context = %d, want 1M after the room freed up", m.Context)
	}
}

func TestMemoryLeaveReleasesReservation(t *testing.T) {
	ctx := context.Background()
	s := NewMemory()
	cap := Capacity{Units: 2, Measured: true}
	_, _ = s.Join(ctx, Member{UserID: "u1", Context: Context1M}, cap)
	if err := s.Leave(ctx, "u1"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetMember(ctx, "u1"); !errors.Is(err, ErrNotFound) {
		t.Errorf("member still there: %v", err)
	}
	// The freed 1M slot admits someone else.
	if _, err := s.Join(ctx, Member{UserID: "u2", Context: Context1M}, cap); err != nil {
		t.Fatal(err)
	}
	if err := s.Leave(ctx, "nobody"); !errors.Is(err, ErrNotFound) {
		t.Errorf("leave a missing member: %v, want ErrNotFound", err)
	}
}

func TestMemoryUsage(t *testing.T) {
	ctx := context.Background()
	s := NewMemory()
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	s.SetNow(func() time.Time { return now })

	_ = s.RecordUsage(ctx, "u1", 100, 50)
	_ = s.RecordUsage(ctx, "u1", 200, 25)
	_ = s.RecordUsage(ctx, "u2", 10, 5)

	day := Day(now)
	usage, err := s.Usage(ctx, day)
	if err != nil {
		t.Fatal(err)
	}
	if len(usage) != 2 {
		t.Fatalf("usage = %+v, want two members", usage)
	}
	// Sorted by UserID.
	if usage[0].UserID != "u1" || usage[1].UserID != "u2" {
		t.Fatalf("usage order = %+v", usage)
	}
	if usage[0].Requests != 2 || usage[0].PromptTokens != 300 || usage[0].CompletionTokens != 75 {
		t.Errorf("u1 usage = %+v", usage[0])
	}
	// A different day is empty.
	empty, err := s.Usage(ctx, "2026-01-01")
	if err != nil {
		t.Fatal(err)
	}
	if len(empty) != 0 {
		t.Errorf("other day = %+v, want none", empty)
	}
}

func TestAdmitUnmeasuredAllowsAll(t *testing.T) {
	members := []Member{{State: StateActive, Context: Context1M}}
	r := admit(members, "", Capacity{Measured: false})
	if !r.Fits512K || !r.Fits1M {
		t.Errorf("unmeasured admits nothing: %+v", r)
	}
}
