package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/momoElbn/vramless/internal/backend"
)

// script is a fake model: each turn answers with the next tool call, and the
// first request is throttled once.
type script struct {
	turns     []string // tool call as name|arguments, "" for the final answer
	n         int
	throttled bool
	sawTools  bool
}

func (s *script) chat(_ context.Context, req *backend.Request) (backend.Stream, error) {
	if !s.throttled {
		s.throttled = true
		return nil, &backend.HTTPError{StatusCode: 429, Body: []byte(`{"error":{"message":"Too many requests"}}`)}
	}
	var body struct {
		Tools     json.RawMessage `json:"tools"`
		MaxTokens int             `json:"max_tokens"`
	}
	if err := json.Unmarshal(req.Body, &body); err != nil {
		return nil, err
	}
	s.sawTools = len(body.Tools) > 0 && body.MaxTokens == 512
	turn := s.turns[s.n]
	s.n++
	var events []string
	if turn == "" {
		events = append(events, `{"choices":[{"delta":{"content":"Fixed: Average divided by len-1."}}]}`,
			`{"choices":[{"delta":{},"finish_reason":"stop"}]}`)
	} else {
		name, args, _ := strings.Cut(turn, "|")
		a, _ := json.Marshal(args)
		events = append(events,
			fmt.Sprintf(`{"choices":[{"delta":{"tool_calls":[{"index":0,"id":"c%d","function":{"name":%q,"arguments":""}}]}}]}`, s.n, name),
			fmt.Sprintf(`{"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"arguments":%s}}]}}]}`, a),
			`{"choices":[{"delta":{},"finish_reason":"tool_calls"}]}`)
	}
	events = append(events, `{"choices":[],"usage":{"prompt_tokens":100,"completion_tokens":10}}`, "[DONE]")
	return &fakeStream{events: events}, nil
}

type fakeStream struct{ events []string }

func (f *fakeStream) ContentType() string { return backend.ContentTypeEventStream }
func (f *fakeStream) Close() error        { return nil }
func (f *fakeStream) Next() ([]byte, error) {
	if len(f.events) == 0 {
		return nil, io.EOF
	}
	e := f.events[0]
	f.events = f.events[1:]
	return []byte("data: " + e + "\n\n"), nil
}

type clock struct{ t time.Time }

func (c *clock) now() time.Time        { return c.t }
func (c *clock) sleep(d time.Duration) { c.t = c.t.Add(d) }
func newClock() *clock                 { return &clock{t: time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)} }
func (c *clock) player(s *script) player {
	return player{pool: []route{{name: "m@p", chat: s.chat}}, sleep: c.sleep, now: c.now, maxWait: time.Minute, maxAttempts: 10}
}

func TestSessionFixesTheBug(t *testing.T) {
	s := &script{turns: []string{
		`list|{"path":""}`,
		`read|{"path":"calc/calc.go"}`,
		`edit|{"path":"calc/calc.go","old_string":"len(xs)-1","new_string":"len(xs)"}`,
		`bash|{"command":"go test ./..."}`,
		"",
	}}
	c := newClock()
	p := c.player(s)
	got := p.session(context.Background(), 12, 512, 100, time.Second)
	if got.Ended != "done" || !got.Solved || got.Turns != 5 {
		t.Fatalf("session = %+v, want done and solved in 5 turns", got)
	}
	first := got.Calls[0]
	if first.Attempts != 2 || first.Throttled != 1 || first.WaitS != 2 || first.Status != "ok" {
		t.Errorf("first call = %+v, want one throttle and a 2 s backoff", first)
	}
	if got.Calls[2].Tools[0] != "edit" || got.InTok != 500 || !s.sawTools {
		t.Errorf("calls = %+v, input tokens %d, tools sent %v", got.Calls, got.InTok, s.sawTools)
	}
}

func TestSessionGivesUpWhenThrottled(t *testing.T) {
	c := newClock()
	p := player{
		pool: []route{{name: "m@p", chat: func(context.Context, *backend.Request) (backend.Stream, error) {
			return nil, &backend.HTTPError{StatusCode: 429, RetryAfter: "20"}
		}}},
		sleep: c.sleep, now: c.now, maxWait: time.Minute, maxAttempts: 10,
	}
	got := p.session(context.Background(), 12, 512, 100, time.Second)
	if got.Ended != "gave_up" || got.Calls[0].Attempts != 4 || got.Calls[0].WaitS != 60 {
		t.Fatalf("session = %+v, want gave_up after 3 waits of 20 s", got)
	}
}

func TestSessionStopsOnAnError(t *testing.T) {
	c := newClock()
	p := player{
		pool: []route{{name: "m@p", chat: func(context.Context, *backend.Request) (backend.Stream, error) {
			return nil, &backend.HTTPError{StatusCode: 403, Body: []byte("not available for account 123456789012")}
		}}},
		sleep: c.sleep, now: c.now, maxWait: time.Minute, maxAttempts: 10,
	}
	got := p.session(context.Background(), 12, 512, 100, time.Second)
	if got.Ended != "error" || strings.Contains(got.Calls[0].Error, "123456789012") {
		t.Fatalf("session = %+v, want error with the account redacted", got)
	}
}

func TestRepoTools(t *testing.T) {
	r := newRepo()
	for _, c := range []struct{ name, args, want string }{
		{"list", `{"path":""}`, "README.md\ncalc/\ngo.mod\nmain.go"},
		{"list", `{"path":"calc"}`, "calc.go\ncalc_test.go"},
		{"grep", `{"pattern":"len(xs)-1"}`, "calc/calc.go:15:\t" + buggy},
		{"read", `{"path":"nope.go"}`, "error: no such file: nope.go"},
		{"edit", `{"path":"calc/calc.go","old_string":"xs","new_string":"ys"}`, "error: old_string occurs"},
	} {
		if got := r.run(c.name, c.args); !strings.HasPrefix(got, c.want) {
			t.Errorf("%s %s = %q, want %q", c.name, c.args, got, c.want)
		}
	}
	if !strings.Contains(r.run("bash", `{"command":"go test ./..."}`), "FAIL") {
		t.Error("go test passes before the fix")
	}
	r.run("edit", `{"path":"./calc/calc.go","old_string":"len(xs)-1","new_string":"len(xs)"}`)
	if !r.fixed() || strings.Contains(r.run("bash", `{"command":"go test ./..."}`), "FAIL") {
		t.Error("go test still fails after the fix")
	}
}

func TestSystemPromptIsPadded(t *testing.T) {
	if n := len(systemPrompt(2000)); n < 8000 || n > 9000 {
		t.Errorf("a 2000-token prompt is %d characters", n)
	}
}

func TestBackoff(t *testing.T) {
	var got []time.Duration
	for n := 1; n <= 6; n++ {
		got = append(got, backoff(n))
	}
	want := []time.Duration{2 * time.Second, 4 * time.Second, 8 * time.Second, 16 * time.Second, 30 * time.Second, 30 * time.Second}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("backoff = %v, want %v", got, want)
		}
	}
}

func TestPoolMovesOnWithoutWaiting(t *testing.T) {
	refuse := func(context.Context, *backend.Request) (backend.Stream, error) {
		return nil, &backend.HTTPError{StatusCode: 429}
	}
	s := &script{turns: []string{""}, throttled: true}
	c := newClock()
	p := player{
		pool:  []route{{name: "a@us", chat: refuse}, {name: "a@global", chat: refuse}, {name: "b@global", chat: s.chat}},
		sleep: c.sleep, now: c.now, maxWait: time.Minute, maxAttempts: 10,
	}
	got := p.session(context.Background(), 12, 512, 100, time.Second)
	call := got.Calls[0]
	if got.Ended != "done" || call.Profile != "b@global" || call.WaitS != 0 || len(call.Refused) != 2 {
		t.Fatalf("call = %+v, want b@global after two refusals and no wait", call)
	}
	if p.cur != 2 {
		t.Errorf("the session moved back to route %d, want it to stay on 2", p.cur)
	}
}

func TestPoolBacksOffOnceAllRefuse(t *testing.T) {
	refuse := func(context.Context, *backend.Request) (backend.Stream, error) {
		return nil, &backend.HTTPError{StatusCode: 429}
	}
	c := newClock()
	p := player{pool: []route{{name: "a", chat: refuse}, {name: "b", chat: refuse}}, sleep: c.sleep, now: c.now, maxWait: 10 * time.Second, maxAttempts: 50}
	got := p.session(context.Background(), 12, 512, 100, time.Second)
	call := got.Calls[0]
	// a, b, wait 2 s, a, b, wait 4 s, a, b: the next 8 s wait would pass 10 s.
	if got.Ended != "gave_up" || call.Attempts != 6 || call.WaitS != 6 {
		t.Fatalf("call = %+v, want 6 attempts and 6 s of waiting", call)
	}
}
