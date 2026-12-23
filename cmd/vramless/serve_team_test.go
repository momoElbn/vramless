package main

import (
	"context"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/momoElbn/vramless/internal/awsx"
	"github.com/momoElbn/vramless/internal/awsx/awsfake"
	"github.com/momoElbn/vramless/internal/meter"
	"github.com/momoElbn/vramless/internal/team"
)

// discardLogger is a logger that throws away everything, for the team gateway
// tests, which only care about what the store and the notifier saw.
func discardLogger() *slog.Logger { return slog.New(slog.DiscardHandler) }

// recordRecorder is an api.Recorder that keeps every row it is given.
type recordRecorder struct {
	mu    sync.Mutex
	rows  []meter.Request
	err   error
	calls int
}

func (r *recordRecorder) Record(_ context.Context, req meter.Request) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls++
	r.rows = append(r.rows, req)
	return r.err
}

func TestTeamMeterRecordsToTeamAndLocal(t *testing.T) {
	store := team.NewMemory()
	if _, err := store.Join(t.Context(), team.Member{UserID: "u1", Username: "alice", Context: team.Context512K}, team.Capacity{Measured: false}); err != nil {
		t.Fatal(err)
	}
	inner := &recordRecorder{}
	m := &teamMeter{inner: inner, store: store, user: "u1", logger: discardLogger()}

	err := m.Record(t.Context(), meter.Request{PromptTokens: 100, CompletionTokens: 40})
	if err != nil {
		t.Fatalf("Record: %v", err)
	}
	if inner.calls != 1 || len(inner.rows) != 1 || inner.rows[0].PromptTokens != 100 {
		t.Errorf("the local recorder got %d calls, %+v", inner.calls, inner.rows)
	}
	usage, err := store.Usage(t.Context(), team.Day(time.Now()))
	if err != nil {
		t.Fatal(err)
	}
	if len(usage) != 1 || usage[0].UserID != "u1" || usage[0].Requests != 1 || usage[0].PromptTokens != 100 || usage[0].CompletionTokens != 40 {
		t.Errorf("team usage = %+v, want one row for u1 with 100 in and 40 out", usage)
	}
}

// TestTeamMeterTeamFailureDoesNotFailRequest: the team write is best effort.
func TestTeamMeterTeamFailureDoesNotFailRequest(t *testing.T) {
	inner := &recordRecorder{}
	m := &teamMeter{inner: inner, store: &failingStore{}, user: "u1", logger: discardLogger()}
	// The inner record succeeds and the team record fails: Record returns the
	// inner result, the request is not failed by the team.
	if err := m.Record(t.Context(), meter.Request{PromptTokens: 1, CompletionTokens: 1}); err != nil {
		t.Errorf("Record = %v, want the inner result (nil)", err)
	}
	if inner.calls != 1 {
		t.Errorf("the local recorder got %d calls, want 1", inner.calls)
	}
}

// failingStore is a team.Store whose RecordUsage and Heartbeat fail; the rest
// are unused here.
type failingStore struct{ team.Store }

func (failingStore) RecordUsage(context.Context, string, int, int) error { return errFake }
func (failingStore) Heartbeat(context.Context, string) error             { return errFake }

var errFake = &fakeError{}

type fakeError struct{}

func (e *fakeError) Error() string { return "fake failure" }

// TestTeamHeartbeatKeepsMemberActive: a heartbeat inside the offline window
// leaves the member active; without one past the window, offline.
func TestTeamHeartbeatKeepsMemberActive(t *testing.T) {
	store := team.NewMemory()
	var mu sync.Mutex
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	store.SetNow(func() time.Time { mu.Lock(); defer mu.Unlock(); return now })
	if _, err := store.Join(t.Context(), team.Member{UserID: "u1", Username: "alice", Context: team.Context512K}, team.Capacity{Measured: false}); err != nil {
		t.Fatal(err)
	}
	// Move past the offline window: the member reads as offline.
	mu.Lock()
	now = now.Add(team.DefaultHeartbeatAfter + time.Second)
	mu.Unlock()
	if state := memberState(t, store, "u1"); state != team.StateOffline {
		t.Fatalf("state = %s, want offline before the heartbeat", state)
	}
	// The gateway's heartbeat brings the member back.
	beat(t.Context(), store, "u1", discardLogger())
	if state := memberState(t, store, "u1"); state != team.StateActive {
		t.Errorf("state = %s, want active after the heartbeat", state)
	}
}

// TestRunTeamHeartbeatRunsUntilContextEnds: the loop beats and stops with ctx.
func TestRunTeamHeartbeatRunsUntilContextEnds(t *testing.T) {
	store := team.NewMemory()
	if _, err := store.Join(t.Context(), team.Member{UserID: "u1", Username: "alice", Context: team.Context512K}, team.Capacity{Measured: false}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { runTeamHeartbeat(ctx, store, "u1", discardLogger(), 5*time.Millisecond); close(done) }()
	time.Sleep(30 * time.Millisecond)
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("runTeamHeartbeat did not stop with the context")
	}
	if state := memberState(t, store, "u1"); state != team.StateActive {
		t.Errorf("state = %s, want active", state)
	}
}

func memberState(t *testing.T, store team.Store, user string) team.State {
	t.Helper()
	members, err := store.ListMembers(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range members {
		if m.UserID == user {
			return m.State
		}
	}
	t.Fatalf("member %s not found", user)
	return ""
}

// fakeNotifier records the notifications it is asked to show.
type fakeNotifier struct {
	mu   sync.Mutex
	sent []string
	err  error
}

func (n *fakeNotifier) Notify(_ context.Context, title, body string) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.sent = append(n.sent, title+": "+body)
	return n.err
}

func (n *fakeNotifier) count() int {
	n.mu.Lock()
	defer n.mu.Unlock()
	return len(n.sent)
}

// TestTeamInviteNotifiesOncePerTeam: a team stack in the account's state
// bucket is invited once; the stack this gateway serves and solo stacks are
// not.
func TestTeamInviteNotifiesOncePerTeam(t *testing.T) {
	cloud := awsfake.New(testRegion)
	stateBucket := awsx.StateBucketName(awsfake.Account, testRegion)
	cloud.Update(func() {
		cloud.Buckets[stateBucket] = map[string]awsfake.Object{
			"team-a/stack.tfvars.json": {Data: []byte(`{"stack":"team-a","team":true}`)},
			"team-b/stack.tfvars.json": {Data: []byte(`{"stack":"team-b","team":true}`)},
			"solo/stack.tfvars.json":   {Data: []byte(`{"stack":"solo","team":false}`)},
		}
	})
	notifier := &fakeNotifier{}
	ti := newTeamInvite(cloud.Clients(), awsfake.Account, testRegion, "my-gateway", notifier, discardLogger())

	ti.check(t.Context())
	if got := notifier.count(); got != 2 {
		t.Errorf("notified %d times, want 2 (team-a and team-b): %v", got, notifier.sent)
	}
	joined := strings.Join(notifier.sent, "\n")
	for _, want := range []string{"team-a", "team-b"} {
		if !strings.Contains(joined, want) {
			t.Errorf("the notification lacks %q:\n%s", want, joined)
		}
	}
	if strings.Contains(joined, "solo") || strings.Contains(joined, "my-gateway") {
		t.Errorf("invited a solo stack or this gateway:\n%s", joined)
	}
	// A second check does not notify the same teams again.
	ti.check(t.Context())
	if got := notifier.count(); got != 2 {
		t.Errorf("notified %d times after the second check, want still 2", got)
	}
}

// TestTeamInviteSkipsTheServedStack: the stack this gateway serves is never
// invited, even when it is a team.
func TestTeamInviteSkipsTheServedStack(t *testing.T) {
	cloud := awsfake.New(testRegion)
	stateBucket := awsx.StateBucketName(awsfake.Account, testRegion)
	cloud.Update(func() {
		cloud.Buckets[stateBucket] = map[string]awsfake.Object{
			"my-gateway/stack.tfvars.json": {Data: []byte(`{"stack":"my-gateway","team":true}`)},
		}
	})
	notifier := &fakeNotifier{}
	ti := newTeamInvite(cloud.Clients(), awsfake.Account, testRegion, "my-gateway", notifier, discardLogger())
	ti.check(t.Context())
	if got := notifier.count(); got != 0 {
		t.Errorf("notified %d times, want 0: %v", got, notifier.sent)
	}
}

// TestTeamInviteNoStateBucket: a missing state bucket simply means no team.
func TestTeamInviteNoStateBucket(t *testing.T) {
	cloud := awsfake.New(testRegion) // no buckets at all
	notifier := &fakeNotifier{}
	ti := newTeamInvite(cloud.Clients(), awsfake.Account, testRegion, "my-gateway", notifier, discardLogger())
	ti.check(t.Context()) // must not panic or notify
	if got := notifier.count(); got != 0 {
		t.Errorf("notified %d times, want 0", got)
	}
}
