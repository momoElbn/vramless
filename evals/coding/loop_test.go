package coding

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/momoElbn/vramless/evals"
	"github.com/momoElbn/vramless/evals/internal/chat"
)

func TestLoopFixesTheFirstTask(t *testing.T) {
	image := sandbox(t)
	solution, err := evals.Files.ReadFile("coding/testdata/tasks/01-fix-discount/solution/pricing.go")
	if err != nil {
		t.Fatal(err)
	}
	args, err := json.Marshal(map[string]string{"path": "pricing.go", "content": string(solution)})
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	client := scripted(t, func(http.ResponseWriter, *http.Request) (string, []chat.ToolCall) {
		n++
		if n == 1 {
			return "", []chat.ToolCall{{ID: "c1", Type: "function", Function: chat.Function{Name: "write", Arguments: string(args)}}}
		}
		return "Fixed the discount.", nil
	})
	a := attempt(t, image, client, "01-fix-discount", evals.CodingSuite{Repeats: 1, MaxTurns: 8, MaxMinutes: 2})
	if !a.Passed || a.Ended != endedAnswer || a.ToolCalls != 1 || a.FailedToolCalls != 0 {
		t.Errorf("%+v", a)
	}
}

func TestLoopStopsAtTheTurnCap(t *testing.T) {
	image := sandbox(t)
	client := scripted(t, func(http.ResponseWriter, *http.Request) (string, []chat.ToolCall) {
		return "", []chat.ToolCall{{ID: "c1", Type: "function", Function: chat.Function{Name: "shell", Arguments: `{"command":"true"}`}}}
	})
	a := attempt(t, image, client, "01-fix-discount", evals.CodingSuite{Repeats: 1, MaxTurns: 3, MaxMinutes: 2})
	if a.Passed || a.Ended != endedTurns || a.Turns != 3 {
		t.Errorf("%+v", a)
	}
}

func TestLoopCountsAMalformedCall(t *testing.T) {
	image := sandbox(t)
	n := 0
	client := scripted(t, func(http.ResponseWriter, *http.Request) (string, []chat.ToolCall) {
		n++
		if n == 1 {
			return "", []chat.ToolCall{{ID: "c1", Type: "function", Function: chat.Function{Name: "read", Arguments: `{`}}}
		}
		return "I couldn't read it.", nil
	})
	a := attempt(t, image, client, "01-fix-discount", evals.CodingSuite{Repeats: 1, MaxTurns: 4, MaxMinutes: 2})
	if a.FailedToolCalls != 1 || a.ToolCalls != 1 {
		t.Errorf("%+v", a)
	}
}

func TestContainerHasNoNetworkAndIsRemoved(t *testing.T) {
	image := sandbox(t)
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	c, err := start(ctx, image, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	out, code, err := c.exec(ctx, command{argv: []string{"bash", "-c", "echo >/dev/tcp/1.1.1.1/53"}, timeout: 5 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	if code == 0 {
		t.Errorf("the container reached the network: %s", out)
	}
	if err := c.remove(); err != nil {
		t.Fatal(err)
	}
	left, err := exec.CommandContext(ctx, "docker", "ps", "-aq", "--filter", "label="+label).Output()
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(left)) != "" {
		t.Errorf("containers left: %s", left)
	}
}

func attempt(t *testing.T, image string, client *chat.Client, id string, suite evals.CodingSuite) evals.Attempt {
	t.Helper()
	tasks, err := Load(evals.Files)
	if err != nil {
		t.Fatal(err)
	}
	var task Task
	for _, candidate := range tasks {
		if candidate.ID == id {
			task = candidate
		}
	}
	if task.ID == "" {
		t.Fatalf("no task %s", id)
	}
	runner, err := NewRunner(evals.Files, Runner{Client: client, Image: image, Suite: suite, MaxTokens: 256, RequestTimeout: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	a, err := runner.Attempt(t.Context(), task, 1)
	if err != nil {
		t.Fatal(err)
	}
	left, err := exec.CommandContext(t.Context(), "docker", "ps", "-aq", "--filter", "name="+label).Output()
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(left)) != "" {
		t.Errorf("a container is still there: %s", left)
	}
	return a
}

func scripted(t *testing.T, next func(http.ResponseWriter, *http.Request) (string, []chat.ToolCall)) *chat.Client {
	t.Helper()
	var mu sync.Mutex
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, err := io.Copy(io.Discard, r.Body); err != nil {
			t.Errorf("read: %v", err)
		}
		mu.Lock()
		text, calls := next(w, r)
		mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		if len(calls) == 0 {
			fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%q},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n", text)
			return
		}
		type piece struct {
			Index    int           `json:"index"`
			ID       string        `json:"id"`
			Type     string        `json:"type"`
			Function chat.Function `json:"function"`
		}
		out := make([]piece, len(calls))
		for i, c := range calls {
			out[i] = piece{Index: i, ID: c.ID, Type: c.Type, Function: c.Function}
		}
		payload, err := json.Marshal(out)
		if err != nil {
			t.Errorf("calls: %v", err)
			return
		}
		fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"tool_calls\":%s},\"finish_reason\":\"tool_calls\"}]}\n\ndata: [DONE]\n\n", payload)
	}))
	t.Cleanup(srv.Close)
	return &chat.Client{BaseURL: srv.URL, HTTP: srv.Client(), Model: "script"}
}

// A server that fails, or an answer that breaks off, says nothing about the
// model: the attempt isn't scored, and the error says that a later try may
// work. A refusal (400) is the build's answer, and is scored.
func TestLoopLeavesServerTroubleUnscored(t *testing.T) {
	image := sandbox(t)
	const call = `data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"c1","type":"function","function":{"name":"shell","arguments":"{\"command\":\"true\"}"}}]},"finish_reason":"tool_calls"}]}` + "\n\ndata: [DONE]\n\n"
	for name, second := range map[string]func(http.ResponseWriter){
		"503": func(w http.ResponseWriter) {
			w.Header().Set("Retry-After", "5")
			http.Error(w, `{"error":{"message":"the GPU isn't ready","type":"server_error","code":"gpu_unavailable"}}`, http.StatusServiceUnavailable)
		},
		"broken stream": func(w http.ResponseWriter) {
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, `data: {"choices":[{"delta":{"content":"Let me"}}]}`+"\n\n")
		},
	} {
		t.Run(name, func(t *testing.T) {
			a, err := tryOnce(t, image, func(w http.ResponseWriter, n int) {
				if n == 1 {
					w.Header().Set("Content-Type", "text/event-stream")
					fmt.Fprint(w, call)
					return
				}
				second(w)
			})
			if err == nil || !chat.Retryable(err) {
				t.Errorf("err = %v, want one that can be tried again; attempt %+v", err, a)
			}
		})
	}
	t.Run("400", func(t *testing.T) {
		a, err := tryOnce(t, image, func(w http.ResponseWriter, n int) {
			http.Error(w, `{"error":{"message":"tools need --enable-auto-tool-choice"}}`, http.StatusBadRequest)
		})
		if err != nil || a.Passed || !strings.HasPrefix(a.Ended, endedRefused) {
			t.Errorf("%+v, %v; want a failed attempt that was refused", a, err)
		}
	})
}

// tryOnce makes one attempt at the first task against a server whose n-th
// request reply answers.
func tryOnce(t *testing.T, image string, reply func(w http.ResponseWriter, n int)) (evals.Attempt, error) {
	t.Helper()
	var mu sync.Mutex
	n := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		mu.Lock()
		n++
		i := n
		mu.Unlock()
		reply(w, i)
	}))
	t.Cleanup(srv.Close)
	tasks, err := Load(evals.Files)
	if err != nil {
		t.Fatal(err)
	}
	runner, err := NewRunner(evals.Files, Runner{Client: &chat.Client{BaseURL: srv.URL, HTTP: srv.Client(), Model: "script"}, Image: image,
		Suite: evals.CodingSuite{Repeats: 1, MaxTurns: 4, MaxMinutes: 2}, MaxTokens: 256, RequestTimeout: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	return runner.Attempt(t.Context(), tasks[0], 1)
}
