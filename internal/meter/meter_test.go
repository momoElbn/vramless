package meter

import (
	"context"
	"database/sql"
	"net/url"
	"path/filepath"
	"testing"
	"time"

	"github.com/momoElbn/vramless/internal/private"
)

func openTemp(t *testing.T) (*SQLite, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "state", "usage.db")
	s, err := OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s, path
}

var t0 = time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)

func TestRecordAndReadRequests(t *testing.T) {
	s, _ := openTemp(t)
	ctx := t.Context()
	want := []Request{
		{TS: t0, Stack: "dev", Model: "m", Backend: BackendGPU, PromptTokens: 100, CompletionTokens: 20,
			TTFT: 150 * time.Millisecond, Duration: 2 * time.Second, Status: 200, SessionID: "s-1", ColdWait: 3 * time.Second},
		{TS: t0.Add(30 * time.Second), Stack: "dev", Model: "m", Backend: BackendBedrock, PromptTokens: 9000, CompletionTokens: 40,
			CacheReadTokens: 8000, CacheWriteTokens: 500, Duration: time.Second, Status: 200, SessionID: "s-1", FallbackReason: "cold",
			FrontierModel: "glm-5"},
		// OpenRouter refused this one: the GPU answered it.
		{TS: t0.Add(45 * time.Second), Stack: "dev", Model: "m", Backend: BackendGPU, Duration: time.Second, Status: 200,
			SessionID: "s-1", FallbackRefused: "credits"},
		// A failed request has no first token: TTFT comes back as zero.
		{TS: t0.Add(time.Minute), Stack: "dev", Model: "", Backend: BackendNone, Duration: 4 * time.Millisecond,
			Status: 400, SessionID: "s-1"},
	}
	// Written out of order: they come back by time.
	for _, i := range []int{3, 2, 1, 0} {
		if err := s.Record(ctx, want[i]); err != nil {
			t.Fatal(err)
		}
	}
	got, err := s.Requests(ctx, Filter{})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != len(want) {
		t.Fatalf("got %d rows, want %d: %+v", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("row %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestRequestFilter(t *testing.T) {
	s, _ := openTemp(t)
	ctx := t.Context()
	for i, stack := range []string{"dev", "prod", "dev", "dev"} {
		r := Request{TS: t0.Add(time.Duration(i) * time.Hour), Stack: stack, Model: "m", Backend: BackendGPU, Status: 200, SessionID: "s"}
		if err := s.Record(ctx, r); err != nil {
			t.Fatal(err)
		}
	}
	cases := []struct {
		name string
		f    Filter
		want int
	}{
		{"all", Filter{}, 4},
		{"stack", Filter{Stack: "dev"}, 3},
		{"since is inclusive", Filter{Since: t0.Add(2 * time.Hour)}, 2},
		{"until is exclusive", Filter{Until: t0.Add(2 * time.Hour)}, 2},
		{"stack and span", Filter{Stack: "dev", Since: t0.Add(time.Hour), Until: t0.Add(3 * time.Hour)}, 1},
	}
	for _, c := range cases {
		got, err := s.Requests(ctx, c.f)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if len(got) != c.want {
			t.Errorf("%s: %d rows, want %d", c.name, len(got), c.want)
		}
	}
}

func TestUptime(t *testing.T) {
	s, _ := openTemp(t)
	ctx := t.Context()
	rows := []Uptime{
		{Stack: "dev", InstanceID: "i-old", Type: "g7e.2xlarge", AZ: "ca-central-1a", Start: t0, End: t0.Add(time.Hour), SpotPrice: 1.5},
		{Stack: "dev", InstanceID: "i-running", Type: "g7e.2xlarge", AZ: "ca-central-1a", Start: t0.Add(5 * time.Hour)}, // End and price unknown
		{Stack: "prod", InstanceID: "i-other", Type: "c7i.xlarge", AZ: "ca-central-1b", Start: t0.Add(5 * time.Hour), End: t0.Add(6 * time.Hour)},
	}
	for _, u := range rows {
		if err := s.AddUptime(ctx, u); err != nil {
			t.Fatal(err)
		}
	}
	got, err := s.Uptimes(ctx, Filter{Stack: "dev"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0] != rows[0] || got[1] != rows[1] {
		t.Fatalf("got %+v, want %+v", got, rows[:2])
	}

	// A row overlaps the span if it ran at any time inside it.
	span, err := s.Uptimes(ctx, Filter{Stack: "dev", Since: t0.Add(2 * time.Hour), Until: t0.Add(4 * time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	if len(span) != 0 {
		t.Errorf("rows outside the span: %+v", span)
	}
	span, err = s.Uptimes(ctx, Filter{Stack: "dev", Since: t0.Add(30 * time.Minute), Until: t0.Add(6 * time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	if len(span) != 2 {
		t.Errorf("got %d rows overlapping the span, want 2: %+v", len(span), span)
	}

	if err := s.AddUptime(ctx, Uptime{Stack: "dev", Start: t0}); err == nil {
		t.Error("an uptime row without an instance ID was accepted")
	}
}

func TestOpenCreatesPrivateFile(t *testing.T) {
	_, path := openTemp(t)
	for _, p := range []string{path, filepath.Dir(path)} {
		if err := private.Check(p); err != nil {
			t.Error(err)
		}
	}
}

func TestReopenKeepsRowsAndRefusesNewerSchema(t *testing.T) {
	s, path := openTemp(t)
	if err := s.Record(t.Context(), Request{TS: t0, Stack: "dev", Backend: BackendGPU, Status: 200}); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	s2, err := OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	got, err := s2.Requests(t.Context(), Filter{})
	if err != nil || len(got) != 1 {
		t.Fatalf("after reopening: %v, %v", got, err)
	}
	if err := s2.Close(); err != nil {
		t.Fatal(err)
	}

	// A database from a future version is not touched.
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(t.Context(), "PRAGMA user_version = 99"); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenSQLite(path); err == nil {
		t.Error("a database with a newer schema was opened")
	}
}

// A database from before the prompt cache columns (schema 1) gets them,
// with zeros in its rows.
func TestMigrateFromSchema1(t *testing.T) {
	path := filepath.Join(t.TempDir(), "usage.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	for _, stmt := range append(migrations[0], "PRAGMA user_version = 1",
		`INSERT INTO requests (ts, stack, model, backend, prompt_tokens, completion_tokens, duration_ms, status, session_id, cold_wait_ms)
		 VALUES (1, 'dev', 'm', 'bedrock', 10, 2, 5, 200, 's', 0)`) {
		if _, err := db.ExecContext(t.Context(), stmt); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	s, err := OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	got, err := s.Requests(t.Context(), Filter{})
	if err != nil || len(got) != 1 || got[0].PromptTokens != 10 || got[0].CacheReadTokens != 0 {
		t.Fatalf("after migrating: %+v, %v", got, err)
	}
	if err := s.Record(t.Context(), Request{TS: t0, Stack: "dev", Backend: BackendOpenRouter, PromptTokens: 5, CacheReadTokens: 3,
		Status: 200, FallbackRefused: "busy", FrontierModel: "kimi-k3.1"}); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Requests(t.Context(), Filter{}); len(got) != 2 || got[0].FallbackRefused != "" || got[1].FallbackRefused != "busy" ||
		got[0].FrontierModel != "" || got[1].FrontierModel != "kimi-k3.1" {
		t.Fatalf("after recording: %+v", got)
	}
}

func TestTotalsCountEveryFrontierBackend(t *testing.T) {
	var tot Totals
	for _, r := range []Request{
		{Backend: BackendBedrock, PromptTokens: 10, Status: 200, FallbackReason: "cold"},
		{Backend: BackendOpenRouter, PromptTokens: 20, Status: 200, FallbackReason: "overload"},
		{Backend: BackendAPI, PromptTokens: 30, Status: 200, FallbackReason: "cold"},
		{Backend: BackendGPU, Status: 200, FallbackRefused: "credits"},
	} {
		tot.add(r)
	}
	if tot.FrontierRequests != 3 || tot.FrontierPromptTokens != 60 || tot.FallbackReasons["cold"] != 2 || tot.FallbackRefusals["credits"] != 1 {
		t.Errorf("totals = %+v", tot)
	}
	if !Frontier(BackendAPI) || Frontier(BackendGPU) || Frontier(BackendNone) {
		t.Error("Frontier names the wrong backends")
	}
}

// Two stores on one file, as when `vramless cost` reads while the gateway
// writes.
func TestConcurrentStores(t *testing.T) {
	s, path := openTemp(t)
	reader, err := OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = reader.Close() })

	ctx := context.Background()
	done := make(chan error, 1)
	go func() {
		for i := range 200 {
			if err := s.Record(ctx, Request{TS: t0.Add(time.Duration(i) * time.Second), Stack: "dev", Backend: BackendGPU, Status: 200}); err != nil {
				done <- err
				return
			}
		}
		done <- nil
	}()
	for range 50 {
		if _, err := reader.Requests(ctx, Filter{}); err != nil {
			t.Fatal(err)
		}
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	got, err := reader.Requests(ctx, Filter{})
	if err != nil || len(got) != 200 {
		t.Fatalf("got %d rows, %v", len(got), err)
	}
}

func TestSyncUptime(t *testing.T) {
	s, _ := openTemp(t)
	ctx := t.Context()
	run := func(id string, start time.Time) Uptime {
		return Uptime{InstanceID: id, Type: "c7i.xlarge", AZ: "ca-central-1a", Start: start}
	}
	ends := map[string]time.Time{}
	endOf := func(id string) time.Time { return ends[id] }
	sync := func(now time.Time, running ...Uptime) map[string]Uptime {
		t.Helper()
		if err := SyncUptime(ctx, s, "dev", running, now, endOf); err != nil {
			t.Fatal(err)
		}
		rows, err := s.Uptimes(ctx, Filter{Stack: "dev"})
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]Uptime{}
		for _, r := range rows {
			if _, dup := out[r.InstanceID]; dup {
				t.Fatalf("two rows for %s", r.InstanceID)
			}
			out[r.InstanceID] = r
		}
		return out
	}

	got := sync(t0.Add(time.Minute), run("i-1", t0))
	if r := got["i-1"]; r.Stack != "dev" || !r.Start.Equal(t0) || !r.End.IsZero() {
		t.Fatalf("new instance: %+v", r)
	}
	// Still running: nothing changes.
	got = sync(t0.Add(2*time.Minute), run("i-1", t0))
	if !got["i-1"].End.IsZero() {
		t.Fatalf("ended while running: %+v", got["i-1"])
	}
	// Replaced: the group says when the first one went.
	ends["i-1"] = t0.Add(time.Hour)
	got = sync(t0.Add(3*time.Hour), run("i-2", t0.Add(2*time.Hour)))
	if !got["i-1"].End.Equal(t0.Add(time.Hour)) || !got["i-2"].End.IsZero() {
		t.Fatalf("after a replacement: %+v", got)
	}
	// Gone, and nobody knows when: now.
	got = sync(t0.Add(4 * time.Hour))
	if !got["i-2"].End.Equal(t0.Add(4 * time.Hour)) {
		t.Fatalf("end = %s", got["i-2"].End)
	}
	// An ended row stays as it is.
	got = sync(t0.Add(5*time.Hour), run("i-2", t0.Add(2*time.Hour)))
	if len(got) != 2 || !got["i-2"].End.Equal(t0.Add(4*time.Hour)) {
		t.Fatalf("an ended instance was reopened: %+v", got)
	}
	// Another stack's rows are left alone.
	if err := s.AddUptime(ctx, Uptime{Stack: "prod", InstanceID: "i-9", Start: t0}); err != nil {
		t.Fatal(err)
	}
	sync(t0.Add(6 * time.Hour))
	other, err := s.Uptimes(ctx, Filter{Stack: "prod"})
	if err != nil || len(other) != 1 || !other[0].End.IsZero() {
		t.Errorf("prod = %+v, %v", other, err)
	}
}

func TestSQLiteDSN(t *testing.T) {
	q := url.Values{"_pragma": {"busy_timeout(5000)"}}
	for _, tc := range []struct{ path, want string }{
		{`C:\Users\me\.vramless\usage.db`, "file:///C:/Users/me/.vramless/usage.db?_pragma=busy_timeout%285000%29"},
		{"C:/Users/me/usage.db", "file:///C:/Users/me/usage.db?_pragma=busy_timeout%285000%29"},
		{"/home/me/.vramless/usage.db", "file:///home/me/.vramless/usage.db?_pragma=busy_timeout%285000%29"},
	} {
		if got := sqliteDSN(tc.path, q); got != tc.want {
			t.Errorf("sqliteDSN(%q) = %q, want %q", tc.path, got, tc.want)
		}
	}
}
