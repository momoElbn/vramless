package team

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/momoElbn/vramless/internal/awsx/awsfake"
)

// newTestDynamo returns a Dynamo store over the fake, with a fixed clock.
func newTestDynamo(t *testing.T) (*Dynamo, *awsfake.Cloud) {
	t.Helper()
	cloud := awsfake.New(testRegion)
	d := NewDynamo(cloud.Clients().DynamoDB, "vramless-dev-team")
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	d.SetNow(func() time.Time { return now })
	d.SetHeartbeatAfter(time.Minute)
	return d, cloud
}

const testRegion = "ca-central-1"

func TestDynamoJoinAndList(t *testing.T) {
	ctx := context.Background()
	d, _ := newTestDynamo(t)

	r, err := d.Join(ctx, Member{UserID: "u1", Username: "alice", Context: Context1M}, Capacity{Measured: false})
	if err != nil {
		t.Fatal(err)
	}
	if !r.Admitted {
		t.Fatal("unmeasured team admits everyone")
	}
	members, err := d.ListMembers(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(members) != 1 || members[0].UserID != "u1" || members[0].Username != "alice" || members[0].State != StateActive {
		t.Fatalf("members = %+v", members)
	}
	// A repeated join is refused, and lands nothing twice.
	if _, err := d.Join(ctx, Member{UserID: "u1", Context: Context1M}, Capacity{}); !errors.Is(err, ErrExists) {
		t.Errorf("re-join: %v, want ErrExists", err)
	}
	members, _ = d.ListMembers(ctx)
	if len(members) != 1 {
		t.Errorf("re-join landed a second member: %+v", members)
	}
}

func TestDynamoGetMemberMissing(t *testing.T) {
	ctx := context.Background()
	d, _ := newTestDynamo(t)
	if _, err := d.GetMember(ctx, "nobody"); !errors.Is(err, ErrNotFound) {
		t.Errorf("get missing: %v, want ErrNotFound", err)
	}
}

func TestDynamoCapacity(t *testing.T) {
	ctx := context.Background()
	d, _ := newTestDynamo(t)
	cap := Capacity{Units: 2, Measured: true}
	if _, err := d.Join(ctx, Member{UserID: "u1", Context: Context1M}, cap); err != nil {
		t.Fatal(err)
	}
	// The budget is full: another 1M is refused, and a 512K does not fit either.
	r, err := d.Join(ctx, Member{UserID: "u2", Context: Context1M}, cap)
	if err != nil {
		t.Fatal(err)
	}
	if r.Admitted || r.Fits1M {
		t.Errorf("full budget admitted a 1M: %+v", r)
	}
	if r.Fits512K {
		t.Errorf("full budget fits a 512K: %+v", r)
	}
	if _, err := d.GetMember(ctx, "u2"); !errors.Is(err, ErrNotFound) {
		t.Errorf("refused member exists: %v", err)
	}
}

func TestDynamoChangeContext(t *testing.T) {
	ctx := context.Background()
	d, _ := newTestDynamo(t)
	cap := Capacity{Units: 3, Measured: true}
	if _, err := d.Join(ctx, Member{UserID: "u1", Context: Context1M}, cap); err != nil {
		t.Fatal(err)
	}
	// u1 moves to 512K: it is the only member, so it fits.
	r, err := d.ChangeContext(ctx, "u1", Context512K, cap)
	if err != nil {
		t.Fatal(err)
	}
	if !r.Admitted {
		t.Fatalf("512K change: %+v", r)
	}
	m, _ := d.GetMember(ctx, "u1")
	if m.Context != Context512K {
		t.Errorf("context = %d, want 512K", m.Context)
	}
	// A missing member is refused.
	if _, err := d.ChangeContext(ctx, "nobody", Context1M, cap); !errors.Is(err, ErrNotFound) {
		t.Errorf("change missing: %v, want ErrNotFound", err)
	}
}

func TestDynamoLeave(t *testing.T) {
	ctx := context.Background()
	d, _ := newTestDynamo(t)
	if _, err := d.Join(ctx, Member{UserID: "u1", Context: Context1M}, Capacity{}); err != nil {
		t.Fatal(err)
	}
	if err := d.Leave(ctx, "u1"); err != nil {
		t.Fatal(err)
	}
	if _, err := d.GetMember(ctx, "u1"); !errors.Is(err, ErrNotFound) {
		t.Errorf("member still there: %v", err)
	}
}

func TestDynamoHeartbeatState(t *testing.T) {
	ctx := context.Background()
	cloud := awsfake.New(testRegion)
	d := NewDynamo(cloud.Clients().DynamoDB, "vramless-dev-team")
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	d.SetNow(func() time.Time { return now })
	d.SetHeartbeatAfter(time.Minute)

	if _, err := d.Join(ctx, Member{UserID: "u1", Context: Context1M}, Capacity{}); err != nil {
		t.Fatal(err)
	}
	m, _ := d.GetMember(ctx, "u1")
	if m.State != StateActive {
		t.Errorf("state = %s, want active", m.State)
	}
	// Move the clock past the heartbeat timeout: offline.
	now = now.Add(2 * time.Minute)
	m, _ = d.GetMember(ctx, "u1")
	if m.State != StateOffline {
		t.Errorf("state = %s, want offline", m.State)
	}
	// A heartbeat brings it back.
	_ = d.Heartbeat(ctx, "u1")
	m, _ = d.GetMember(ctx, "u1")
	if m.State != StateActive {
		t.Errorf("state after heartbeat = %s, want active", m.State)
	}
}

func TestDynamoUsage(t *testing.T) {
	ctx := context.Background()
	d, _ := newTestDynamo(t)
	_ = d.RecordUsage(ctx, "u1", 100, 50)
	_ = d.RecordUsage(ctx, "u1", 200, 25)
	_ = d.RecordUsage(ctx, "u2", 10, 5)

	usage, err := d.Usage(ctx, Day(time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)))
	if err != nil {
		t.Fatal(err)
	}
	if len(usage) != 2 {
		t.Fatalf("usage = %+v, want two", usage)
	}
	if usage[0].UserID != "u1" || usage[0].Requests != 2 || usage[0].PromptTokens != 300 || usage[0].CompletionTokens != 75 {
		t.Errorf("u1 = %+v", usage[0])
	}
	if usage[1].UserID != "u2" || usage[1].Requests != 1 {
		t.Errorf("u2 = %+v", usage[1])
	}
}

// The last heartbeat of a gateway whose member left must not make the member
// again.
func TestDynamoHeartbeatAfterLeave(t *testing.T) {
	ctx := context.Background()
	d, _ := newTestDynamo(t)
	if _, err := d.Join(ctx, Member{UserID: "u1", Context: Context1M}, Capacity{}); err != nil {
		t.Fatal(err)
	}
	if err := d.Leave(ctx, "u1"); err != nil {
		t.Fatal(err)
	}
	if err := d.Heartbeat(ctx, "u1"); !errors.Is(err, ErrNotFound) {
		t.Errorf("heartbeat after leave: %v, want ErrNotFound", err)
	}
	if members, err := d.ListMembers(ctx); err != nil || len(members) != 0 {
		t.Errorf("members = %+v, %v, want none", members, err)
	}
}
