package chat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"
)

func call(id, name, args string) ToolCall {
	return ToolCall{ID: id, Type: "function", Function: Function{Name: name, Arguments: args}}
}

func sse(events ...string) string {
	return "data: " + strings.Join(events, "\n\ndata: ") + "\n\n"
}

func TestReadStream(t *testing.T) {
	const (
		first  = `{"choices":[{"delta":{"tool_calls":[{"index":0,"id":"a","function":{"name":"read","arguments":""}}]}}]}`
		piece1 = `{"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"arguments":"{\"path\":"}}]}}]}`
		piece2 = `{"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"arguments":"\"é\"}"}}]}}]}`
		second = `{"choices":[{"delta":{"tool_calls":[{"index":1,"id":"b","function":{"name":"glob","arguments":"{}"}}]}}]}`
		finish = `{"choices":[{"delta":{},"finish_reason":"tool_calls"}]}`
		usage  = `{"choices":[],"usage":{"prompt_tokens":40,"completion_tokens":12}}`
		done   = `[DONE]`
	)
	at := time.Now()
	still := func() time.Time { return at }
	got, err := readStream(strings.NewReader(": a comment\n\n"+sse(`{"choices":[{"delta":{"role":"assistant","content":"I'll "}}]}`,
		`{"choices":[{"delta":{"content":"look."}}]}`, first, piece1, piece2, second, finish, usage, done)), at, still)
	want := Answer{Text: "I'll look.", Calls: []ToolCall{call("a", "read", `{"path":"é"}`), call("b", "glob", "{}")},
		Finish: "tool_calls", PromptTokens: 40, OutputTokens: 12}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, %v\nwant %+v", got, err, want)
	}

	for name, tc := range map[string]struct {
		body string
		want error
	}{
		"it stops early":         {sse(first, piece1), ErrBroken},
		"nothing":                {"", ErrBroken},
		"an error inside":        {sse(first, `{"error":{"message":"out of memory"}}`, done), ErrMalformed},
		"not JSON":               {sse("hello", done), ErrMalformed},
		"a call without its ID":  {sse(`{"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"name":"read","arguments":"{}"}}]}}]}`, done), ErrMalformed},
		"a call that skips ones": {sse(`{"choices":[{"delta":{"tool_calls":[{"index":3,"id":"a","function":{"name":"read"}}]}}]}`, done), ErrMalformed},
	} {
		if _, err := readStream(strings.NewReader(tc.body), at, still); !errors.Is(err, tc.want) {
			t.Errorf("%s: err = %v, want %v", name, err, tc.want)
		}
	}
}

// A model that thinks for 2 s, then writes 40 tokens in 1 s.
func TestStreamTimes(t *testing.T) {
	piece := func(field string, tokens int) string {
		return fmt.Sprintf(`{"choices":[{"delta":{%q:"x"}}],"usage":{"prompt_tokens":9,"completion_tokens":%d}}`, field, tokens)
	}
	for _, field := range []string{"reasoning", "reasoning_content", "content"} {
		start := time.Now()
		clock := []time.Duration{2 * time.Second, 2500 * time.Millisecond, 3 * time.Second}
		now := func() time.Time {
			d := clock[0]
			clock = clock[1:]
			return start.Add(d)
		}
		a, err := readStream(strings.NewReader(sse(`{"choices":[{"delta":{"role":"assistant","content":""}}]}`,
			piece(field, 5), piece("content", 25), piece("content", 45), `{"choices":[{"delta":{},"finish_reason":"stop"}]}`, "[DONE]")), start, now)
		if err != nil || a.TTFT != 2*time.Second || a.TokensPerS != 40 {
			t.Errorf("%s: first token after %v, %v tokens/s, %v", field, a.TTFT, a.TokensPerS, err)
		}
	}
}

// The gateway may answer from its fallback while the GPU is cold.
func TestCompleteRefusesAnotherBackend(t *testing.T) {
	backend := ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("X-Vramless-Backend", backend)
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"Hi."}}]}`))
	}))
	defer srv.Close()
	c := Client{BaseURL: srv.URL, HTTP: srv.Client()}
	for b, ok := range map[string]bool{"": true, "gpu": true, "bedrock": false, "openrouter": false, "api": false} {
		backend = b
		if _, err := c.Complete(t.Context(), Request{}); errors.Is(err, ErrBackend) == ok {
			t.Errorf("answered by %q: err = %v", b, err)
		}
	}
}

func TestComplete(t *testing.T) {
	var sent map[string]any
	answer, status := `{"choices":[{"finish_reason":"stop","message":{"content":"Hi."}}],"usage":{"prompt_tokens":3,"completion_tokens":2}}`, http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sent = map[string]any{"path": r.URL.Path, "auth": r.Header.Get("Authorization")}
		_ = json.NewDecoder(r.Body).Decode(&sent)
		w.WriteHeader(status)
		_, _ = w.Write([]byte(answer))
	}))
	defer srv.Close()
	c := Client{BaseURL: srv.URL + "/v1", Model: "m", HTTP: srv.Client()}

	got, err := c.Complete(t.Context(), Request{Messages: []Message{{Role: "user", Content: "Hi"}}, MaxTokens: 5})
	if want := (Answer{Text: "Hi.", Finish: "stop", PromptTokens: 3, OutputTokens: 2}); err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, %v", got, err)
	}
	if sent["path"] != "/v1/chat/completions" || sent["auth"] != "" || sent["max_completion_tokens"] != 5.0 {
		t.Errorf("sent %v", sent)
	}
	// What isn't asked for isn't sent: a server may treat it differently.
	for _, k := range []string{"tools", "tool_choice", "stream", "temperature"} {
		if v, ok := sent[k]; ok {
			t.Errorf("sent %s: %v", k, v)
		}
	}

	c.Key = "k"
	zero := 0.0
	if _, err := c.Complete(t.Context(), Request{Tools: []json.RawMessage{[]byte(`{"type":"function"}`)}, ToolChoice: "required", Temperature: &zero}); err != nil {
		t.Error(err)
	}
	if sent["auth"] != "Bearer k" || sent["tool_choice"] != "required" || sent["temperature"] != 0.0 || len(sent["tools"].([]any)) != 1 {
		t.Errorf("sent %v", sent)
	}

	answer = `{"choices":[]}`
	if _, err := c.Complete(t.Context(), Request{}); !errors.Is(err, ErrMalformed) {
		t.Errorf("no choice: err = %v", err)
	}
	answer, status = "no such model\n", http.StatusNotFound
	var refused *StatusError
	if _, err := c.Complete(t.Context(), Request{}); !errors.As(err, &refused) || refused.Code != 404 || refused.Body != "no such model" {
		t.Errorf("a refusal: err = %v", err)
	}
}

// A server's or a network's trouble can be tried again; an answer the build
// gave can't, because trying again would hide what it does.
func TestRetryable(t *testing.T) {
	const piece = `{"choices":[{"delta":{"content":"Hello"}}]}`
	at := time.Now()
	still := func() time.Time { return at }
	stream := func(body string) error {
		_, err := readStream(strings.NewReader(body), at, still)
		return err
	}
	for name, tc := range map[string]struct {
		err       error
		retryable bool
	}{
		"503, the GPU isn't there":     {&StatusError{Code: 503}, true},
		"502":                          {&StatusError{Code: 502}, true},
		"429":                          {&StatusError{Code: 429}, true},
		"408":                          {&StatusError{Code: 408}, true},
		"400, a refusal":               {&StatusError{Code: 400}, false},
		"404":                          {&StatusError{Code: 404}, false},
		"cut off before [DONE]":        {stream(sse(piece)), true},
		"the gateway's broken stream":  {stream(sse(piece, `{"error":{"message":"the backend's answer broke: EOF","type":"server_error","code":"stream_broken"}}`)), true},
		"an engine error of 500":       {stream(sse(piece, `{"error":{"object":"error","message":"engine dead","type":"InternalServerError","code":500}}`)), true},
		"an engine error of 400":       {stream(sse(piece, `{"error":{"object":"error","message":"bad tool call","type":"BadRequestError","code":400}}`)), false},
		"a piece that isn't JSON":      {stream(sse(`{"choices":`)), false},
		"a call without an ID":         {stream(sse(`{"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"name":"read","arguments":"{}"}}]}}]}`, `[DONE]`)), false},
		"another backend":              {fmt.Errorf("chat: %w", ErrBackend), false},
		"a timeout of the request":     {fmt.Errorf("chat: %w", context.DeadlineExceeded), false},
		"the run was stopped":          {fmt.Errorf("chat: %w", context.Canceled), false},
		"nothing answers at that port": {noAnswer(t), true},
	} {
		if got := Retryable(tc.err); got != tc.retryable {
			t.Errorf("%s: Retryable(%v) = %v, want %v", name, tc.err, got, tc.retryable)
		}
	}
}

// noAnswer is the error of a request to a port nobody listens on.
func noAnswer(t *testing.T) error {
	t.Helper()
	srv := httptest.NewServer(http.NotFoundHandler())
	url := srv.URL
	srv.Close()
	c := &Client{BaseURL: url + "/v1", Model: "m", HTTP: &http.Client{}}
	_, err := c.Complete(t.Context(), Request{Messages: []Message{{Role: "user", Content: "hi"}}})
	if err == nil {
		t.Fatal("a closed server answered")
	}
	return err
}

func TestPatience(t *testing.T) {
	trouble := &StatusError{Code: http.StatusServiceUnavailable}
	refusal := &StatusError{Code: http.StatusBadRequest}
	for name, tc := range map[string]struct {
		errs  []error // what each try returns; nil after the last
		waits int
		tries int
		want  error
	}{
		"the server comes back":   {[]error{trouble, trouble}, 3, 3, nil},
		"a refusal isn't retried": {[]error{refusal}, 3, 1, refusal},
		"the waits run out":       {[]error{trouble, trouble, trouble, trouble}, 2, 3, trouble},
		"it works at once":        {nil, 3, 1, nil},
	} {
		var told []time.Duration
		p := Patience{Waits: make([]time.Duration, tc.waits), Waiting: func(err error, wait time.Duration) {
			if !Retryable(err) {
				t.Errorf("%s: told of a wait after %v", name, err)
			}
			told = append(told, wait)
		}}
		for i := range p.Waits {
			p.Waits[i] = time.Duration(i+1) * time.Millisecond
		}
		tries := 0
		err := p.Do(t.Context(), func() error {
			tries++
			if tries <= len(tc.errs) {
				return tc.errs[tries-1]
			}
			return nil
		})
		if !errors.Is(err, tc.want) || tries != tc.tries || len(told) != tc.tries-1 {
			t.Errorf("%s: %d tries, told of %v, err %v; want %d tries, err %v", name, tries, told, err, tc.tries, tc.want)
		}
	}
}

func TestPatienceStopsWithTheRun(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	p := Patience{Waits: []time.Duration{time.Hour}, Waiting: func(error, time.Duration) { cancel() }}
	start := time.Now()
	err := p.Do(ctx, func() error { return &StatusError{Code: http.StatusBadGateway} })
	if !errors.Is(err, context.Canceled) || time.Since(start) > time.Minute {
		t.Errorf("err = %v after %v, want the run's end at once", err, time.Since(start))
	}
}

// After a wait for the GPU, the gateway has sent its headers already and names
// the backend in a trailer (internal/api: committed). The fallback's answer is
// still another model's (review of PR #127).
func TestCompleteReadsTheBackendTrailer(t *testing.T) {
	backend := ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct{ Stream bool }
		_ = json.NewDecoder(r.Body).Decode(&req)
		// As the gateway's keepalive does, which only a streamed request gets;
		// a whole answer is read the same way.
		w.WriteHeader(http.StatusOK)
		if req.Stream {
			_, _ = w.Write([]byte(": waiting for the GPU\n\n"))
		}
		w.(http.Flusher).Flush()
		w.Header().Set(http.TrailerPrefix+"X-Vramless-Backend", backend)
		if req.Stream {
			_, _ = w.Write([]byte(sse(`{"choices":[{"delta":{"content":"Hi."},"finish_reason":"stop"}]}`, `[DONE]`)))
			return
		}
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"Hi."}}]}`))
	}))
	defer srv.Close()
	c := Client{BaseURL: srv.URL, HTTP: srv.Client()}
	for _, stream := range []bool{true, false} {
		for b, ok := range map[string]bool{"gpu": true, "bedrock": false, "openrouter": false} {
			backend = b
			if _, err := c.Complete(t.Context(), Request{Stream: stream}); errors.Is(err, ErrBackend) == ok {
				t.Errorf("stream %v, answered by %q: err = %v", stream, b, err)
			}
		}
	}
}

// A model still answering when the request's time is up is the build's doing,
// as a timeout before the answer is: it isn't tried again (review of PR #127).
func TestCompleteTimeoutWhileStreaming(t *testing.T) {
	stop := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(sse(`{"choices":[{"delta":{"content":"Let me think"}}]}`)))
		w.(http.Flusher).Flush()
		select { // a model that goes on and on
		case <-r.Context().Done():
		case <-stop:
		}
	}))
	defer srv.Close()
	defer close(stop)
	c := Client{BaseURL: srv.URL, HTTP: srv.Client()}
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	_, err := c.Complete(ctx, Request{Stream: true})
	if !errors.Is(err, context.DeadlineExceeded) || Retryable(err) {
		t.Errorf("err = %v: want the timeout, not retryable", err)
	}
}

// A whole answer cut off on the way, as the gateway cuts one when the GPU's
// answer breaks (internal/api/relay.go), is the server's trouble (review of
// PR #127).
func TestCompleteDroppedWholeAnswer(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"Hel`))
		w.(http.Flusher).Flush()
		panic(http.ErrAbortHandler)
	}))
	defer srv.Close()
	c := Client{BaseURL: srv.URL, HTTP: srv.Client()}
	_, err := c.Complete(t.Context(), Request{})
	if !errors.Is(err, ErrBroken) || !Retryable(err) {
		t.Errorf("err = %v: want ErrBroken, retryable", err)
	}
}

// A server that keeps the body open after [DONE] doesn't hold the answer up
// for the whole request time.
func TestCompleteDoesNotWaitAfterTheEnd(t *testing.T) {
	stop := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(sse(`{"choices":[{"delta":{"content":"Hi."},"finish_reason":"stop"}]}`, `[DONE]`)))
		w.(http.Flusher).Flush()
		select {
		case <-r.Context().Done():
		case <-stop:
		}
	}))
	defer srv.Close()
	defer close(stop)
	c := Client{BaseURL: srv.URL, HTTP: srv.Client()}
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	start := time.Now()
	a, err := c.Complete(ctx, Request{Stream: true})
	if err != nil || a.Text != "Hi." {
		t.Errorf("got %+v, %v", a, err)
	}
	if took := time.Since(start); took > drainLimit+2*time.Second {
		t.Errorf("took %s, want about %s at most", took, drainLimit)
	}
}
