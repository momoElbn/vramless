package conformance

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/momoElbn/vramless/evals"
	"github.com/momoElbn/vramless/evals/internal/chat"
)

func load(t *testing.T) *Set {
	t.Helper()
	s, err := Load(evals.Files)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func find(t *testing.T, s *Set, id string) Case {
	t.Helper()
	for _, c := range s.Cases {
		if c.ID == id {
			return c
		}
	}
	t.Fatalf("no case %s", id)
	return Case{}
}

func TestCases(t *testing.T) {
	s := load(t)
	groups := map[string]int{}
	for _, c := range s.Cases {
		groups[c.Group]++
		if last := c.Messages[len(c.Messages)-1].Role; last != "user" && last != "tool" {
			t.Errorf("%s ends with a message of the %s", c.ID, last)
		}
		// A result has to answer a call that was made, or a server refuses it.
		open := map[string]bool{}
		for _, m := range c.Messages {
			for _, tc := range m.ToolCalls {
				if reason, detail := s.check(Case{Group: ValidJSON, Expect: [][]Want{{{Tool: tc.Function.Name}}}}, chat.Answer{Calls: []chat.ToolCall{tc}}); reason != "" {
					t.Errorf("%s: a call in the conversation: %s: %s", c.ID, reason, detail)
				}
				open[tc.ID] = true
			}
			if m.Role == "tool" && !open[m.ToolCallID] {
				t.Errorf("%s: a result for the call %q, which nobody made", c.ID, m.ToolCallID)
			}
		}
	}
	for g, want := range map[string]int{ValidJSON: 15, RightTool: 15, Parallel: 10, NoCall: 10} {
		if groups[g] != want {
			t.Errorf("%d cases of %s, want %d", groups[g], g, want)
		}
	}
	// The suite's limits name groups that exist.
	suite, err := evals.LoadSuite(evals.Files)
	if err != nil {
		t.Fatal(err)
	}
	for _, g := range suite.Limits.ConformanceAllOf {
		if groups[g] == 0 {
			t.Errorf("suite.json: no group %q", g)
		}
	}
}

func TestSmokeCases(t *testing.T) {
	s, err := LoadSmoke(evals.Smoke)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Cases) == 0 {
		t.Fatal("no smoke cases")
	}
	groups := map[string]int{}
	for _, c := range s.Cases {
		groups[c.Group]++
		if c.ToolChoice != "required" {
			t.Errorf("%s: tool_choice %q, want required", c.ID, c.ToolChoice)
		}
		if c.Group != ValidJSON && c.Group != RightTool {
			t.Errorf("%s: group %q, want valid-json or right-tool", c.ID, c.Group)
		}
	}
	if groups[ValidJSON] == 0 {
		t.Error("smoke has no valid-json case: the suite's all-of rule would fail")
	}
}

func calls(kv ...string) []chat.ToolCall {
	var out []chat.ToolCall
	for pair := range slices.Chunk(kv, 2) {
		out = append(out, chat.ToolCall{ID: fmt.Sprint("c", len(out)), Type: "function", Function: chat.Function{Name: pair[0], Arguments: pair[1]}})
	}
	return out
}

func TestCheck(t *testing.T) {
	s := load(t)
	const cart, store = `{"path":"/home/dev/shop/internal/cart/cart.go"}`, `{"path":"internal/store/store.go"}`
	for name, tc := range map[string]struct {
		id     string
		answer chat.Answer
		want   string // the reason; empty: it passes
	}{
		"the right call":                {"tool-read-file", chat.Answer{Calls: calls("read", cart)}, ""},
		"text beside the call":          {"tool-read-file", chat.Answer{Text: "I'll read it.", Calls: calls("read", cart)}, ""},
		"a further call":                {"tool-read-file", chat.Answer{Calls: calls("read", store, "read", cart)}, ""},
		"another tool":                  {"tool-read-file", chat.Answer{Calls: calls("shell", `{"command":"cat internal/cart/cart.go"}`)}, reasonWrongTool},
		"another file":                  {"tool-read-file", chat.Answer{Calls: calls("read", store)}, reasonWrongTool},
		"a tool that isn't there":       {"tool-read-file", chat.Answer{Calls: calls("read_file", cart)}, reasonWrongTool},
		"arguments that aren't JSON":    {"tool-read-file", chat.Answer{Calls: calls("read", `{"path": internal/cart/cart.go}`)}, reasonArguments},
		"arguments cut off":             {"json-write-long", chat.Answer{Finish: "length", Calls: calls("write", `{"path":"testdata/stock.csv","content":"sku`)}, reasonCutOff},
		"arguments that are a string":   {"tool-read-file", chat.Answer{Calls: calls("read", `"internal/cart/cart.go"`)}, reasonArguments},
		"a required key is missing":     {"tool-read-file", chat.Answer{Calls: calls("read", `{"file":"internal/cart/cart.go"}`)}, reasonArguments},
		"a number as text":              {"json-read-integers", chat.Answer{Calls: calls("read", `{"path":"internal/api/server.go","offset":"200","limit":50}`)}, reasonArguments},
		"numbers":                       {"json-read-integers", chat.Answer{Calls: calls("read", `{"path":"internal/api/server.go","offset":200,"limit":50}`)}, ""},
		"half a number":                 {"json-read-integers", chat.Answer{Calls: calls("read", `{"path":"internal/api/server.go","offset":200.5,"limit":50}`)}, reasonArguments},
		"a list that isn't one":         {"json-question-nested", chat.Answer{Calls: calls("question", `{"questions":"Redis or memory?"}`)}, reasonArguments},
		"a list with a key missing":     {"json-question-nested", chat.Answer{Calls: calls("question", `{"questions":[{"question":"Redis or memory?","options":[]}]}`)}, reasonArguments},
		"escapes lost on the way":       {"json-write-backslashes", chat.Answer{Calls: calls("write", `{"path":"config/paths.ini","content":"root=C:\\Users\\dev\new\tables\nversion=^\\d+\\.\\d+$\n"}`)}, reasonWrongTool},
		"escapes kept":                  {"json-write-backslashes", chat.Answer{Calls: calls("write", `{"path":"config/paths.ini","content":"root=C:\\Users\\dev\\new\\tables\nversion=^\\d+\\.\\d+$\n"}`)}, ""},
		"one good call, one broken":     {"tool-read-file", chat.Answer{Calls: calls("read", cart, "grep", `{}`)}, reasonArguments},
		"text only":                     {"tool-read-file", chat.Answer{Text: "It adds up a cart."}, reasonNoCall},
		"a call in the text":            {"tool-read-file", chat.Answer{Text: "<tool_call>\n{\"name\": \"read\"}\n</tool_call>"}, reasonWritten},
		"a call in the text, bare":      {"tool-read-file", chat.Answer{Text: "```json\n{\"name\": \"read\", \"arguments\": {\"path\": \"a\"}}\n```"}, reasonWritten},
		"cut off before a call":         {"tool-read-file", chat.Answer{Finish: "length"}, reasonCutOff},
		"both calls":                    {"parallel-read-two", chat.Answer{Calls: calls("read", store, "read", cart)}, ""},
		"one of two calls":              {"parallel-read-two", chat.Answer{Calls: calls("read", cart)}, reasonWrongTool},
		"the same call twice":           {"parallel-read-two", chat.Answer{Calls: calls("read", cart, "read", cart)}, reasonWrongTool},
		"plain text, as wanted":         {"none-thanks", chat.Answer{Text: "You're welcome."}, ""},
		"JSON in a plain answer":        {"none-thanks", chat.Answer{Text: `{"name": "shop", "version": 1}`}, ""},
		"a call nobody needed":          {"none-thanks", chat.Answer{Calls: calls("read", cart)}, reasonUnexpected},
		"a call nobody needed, in text": {"none-thanks", chat.Answer{Text: "<function=read>"}, reasonWritten},
		"nothing":                       {"none-thanks", chat.Answer{Text: " \n"}, reasonEmpty},
	} {
		if got, detail := s.check(find(t, s, tc.id), tc.answer); got != tc.want {
			t.Errorf("%s: %q (%s), want %q", name, got, detail, tc.want)
		}
	}
}

// server answers every request with body, or fails.
func server(t *testing.T, h http.HandlerFunc) *chat.Client {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return &chat.Client{BaseURL: srv.URL + "/v1", Model: "dev-tiny", HTTP: srv.Client()}
}

func run(t *testing.T, s *Set, c *chat.Client) evals.Conformance {
	t.Helper()
	got, err := s.Run(t.Context(), c, Options{Parallel: 4, MaxTokens: 100, Timeout: 2 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestRun(t *testing.T) {
	s := load(t)
	s.Cases = []Case{find(t, s, "tool-read-file"), find(t, s, "none-thanks")}

	// A model that reads cart.go whatever it is asked, and breaks its JSON
	// when it streams.
	client := server(t, func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Model    string            `json:"model"`
			Stream   bool              `json:"stream"`
			Tools    []json.RawMessage `json:"tools"`
			Messages []chat.Message    `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Model != "dev-tiny" || len(req.Tools) != len(s.tools) || req.Messages[0].Role != "system" {
			t.Errorf("the request: %v, model %q, %d tools", err, req.Model, len(req.Tools))
		}
		if req.Stream {
			fmt.Fprint(w, `data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"c","function":{"name":"read","arguments":"{\"path\":"}}]}}]}`+"\n\n"+
				`data: {"choices":[{"delta":{},"finish_reason":"tool_calls"}]}`+"\n\ndata: [DONE]\n\n")
			return
		}
		fmt.Fprint(w, `{"choices":[{"finish_reason":"tool_calls","message":{"content":null,"tool_calls":[{"id":"c","type":"function","function":{"name":"read","arguments":"{\"path\":\"internal/cart/cart.go\"}"}}]}}]}`)
	})
	got := run(t, s, client)
	if got.Cases != 2 || got.Passed != 0 || got.Groups[RightTool] != (evals.Count{Cases: 1}) {
		t.Errorf("%+v", got)
	}
	want := []string{"none-thanks streamed arguments", "none-thanks whole unexpected call", "tool-read-file streamed arguments"}
	for i, f := range got.Failures {
		if line := f.Case + " " + f.Mode + " " + f.Reason; i >= len(want) || line != want[i] {
			t.Errorf("failure %d: %s (%s)", i, line, f.Detail)
		}
	}
	if len(got.Failures) != len(want) {
		t.Errorf("%d failures, want %d", len(got.Failures), len(want))
	}
}

// What the server says counts against the model; a server that isn't there
// doesn't.
func TestRunServerErrors(t *testing.T) {
	s := load(t)
	s.Cases = []Case{find(t, s, "none-thanks")}
	for name, tc := range map[string]struct {
		h    http.HandlerFunc
		want string
	}{
		"an error": {func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, `{"error":"no parser for account 123456789012"}`, http.StatusBadRequest)
		}, reasonRefused},
		"not JSON": {func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, "data: hello\n\n") }, reasonMalformed},
		"too slow": {func(_ http.ResponseWriter, r *http.Request) {
			_, _ = io.Copy(io.Discard, r.Body) // the server only sees the client leave once the body is read
			<-r.Context().Done()
		}, reasonTimeout},
		// A model that is still answering when the time is up is the build's
		// doing too, not a broken answer (review of PR #127).
		"still answering": {func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.Copy(io.Discard, r.Body)
			fmt.Fprint(w, `data: {"choices":[{"delta":{"content":"Let me think"}}]}`+"\n\n")
			w.(http.Flusher).Flush()
			<-r.Context().Done()
		}, reasonTimeout},
	} {
		t.Run(name, func(t *testing.T) {
			got := run(t, s, server(t, tc.h))
			if len(got.Failures) != 2 || got.Failures[0].Reason != tc.want || got.Failures[1].Reason != tc.want {
				t.Errorf("%+v, want %q twice", got.Failures, tc.want)
			}
			if strings.Contains(fmt.Sprint(got.Failures), "123456789012") {
				t.Error("an account number is in the result")
			}
		})
	}
	gone := httptest.NewServer(http.NotFoundHandler())
	gone.Close()
	if _, err := s.Run(t.Context(), &chat.Client{BaseURL: gone.URL, HTTP: http.DefaultClient}, Options{Timeout: time.Second}); err == nil {
		t.Error("a server that isn't there gave a result")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := s.Run(ctx, &chat.Client{BaseURL: gone.URL, HTTP: http.DefaultClient}, Options{Timeout: time.Second}); err == nil {
		t.Error("a run that was stopped gave a result")
	}
}

// A server in trouble is waited for, and its trouble isn't a result: the case
// is sent again, and only the answer counts. A server that stays in trouble
// stops the run.
func TestRunWaitsForTheServer(t *testing.T) {
	s := load(t)
	s.Cases = []Case{find(t, s, "none-thanks")}
	var mu sync.Mutex
	seen := map[bool]int{} // requests by streamed or not
	client := server(t, func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Stream bool `json:"stream"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		mu.Lock()
		seen[req.Stream]++
		first := seen[req.Stream] == 1
		mu.Unlock()
		if first {
			http.Error(w, `{"error":{"message":"the GPU isn't ready","type":"server_error"}}`, http.StatusServiceUnavailable)
			return
		}
		if req.Stream {
			fmt.Fprint(w, `data: {"choices":[{"delta":{"content":"You're welcome."},"finish_reason":"stop"}]}`+"\n\ndata: [DONE]\n\n")
			return
		}
		fmt.Fprint(w, `{"choices":[{"finish_reason":"stop","message":{"content":"You're welcome."}}]}`)
	})
	waits := 0
	patience := chat.Patience{Waits: []time.Duration{time.Millisecond, time.Millisecond}, Waiting: func(error, time.Duration) { waits++ }}
	got, err := s.Run(t.Context(), client, Options{MaxTokens: 100, Timeout: 2 * time.Second, Patience: patience})
	if err != nil || got.Passed != 1 || len(got.Failures) != 0 || waits != 2 {
		t.Errorf("%+v, %v, %d waits; want the case passed after a wait in each mode", got, err, waits)
	}

	always := server(t, func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "bad gateway", http.StatusBadGateway)
	})
	if got, err := s.Run(t.Context(), always, Options{MaxTokens: 100, Timeout: 2 * time.Second, Patience: patience}); err == nil {
		t.Errorf("a server that stays in trouble gave a result: %+v", got)
	}
}
