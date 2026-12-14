package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/momoElbn/vramless/internal/backend"
	"github.com/momoElbn/vramless/internal/backend/mock"
)

const streamReq = `{"model":"vramless/test","stream":true,"messages":[{"role":"user","content":"hi"}]}`

// SSE events reach the client byte-for-byte and in order, whatever their
// line endings and however the upstream splits its writes.
func TestStreamByteForByte(t *testing.T) {
	parts := []string{
		": upstream comment\n\n",
		"id: 1\nevent: message\ndata: {\"id\":\"c1\",\"object\":\"chat.completion.chunk\",\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"content\":\"\"}}]}\n\n",
		"data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":\"h\\u00e9llo \\\"q\\\" \\n 👋\"}}]}\r\n\r\n",
		"data: {\"choices\":[{\"index\":0,", // one event cut across writes
		"\"delta\":{\"content\":\" world\"}}]}\n",
		"\n",
		"data: line one\ndata: line two\n\n",
		"data: {\"choices\":[],\"usage\":{\"prompt_tokens\":3,\"completion_tokens\":2,\"total_tokens\":5}}\r\r",
		"data: [DONE]\n\n",
	}
	up := newUpstream(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
		writeSlowly(w, parts...)
	})
	gw := newGateway(t, up.backend(t))

	r := post(t, gw.URL+"/v1/chat/completions", streamReq)
	if r.status != http.StatusOK {
		t.Fatalf("status %d: %s", r.status, r.body)
	}
	if want := strings.Join(parts, ""); r.body != want {
		t.Errorf("stream changed on the way:\n got %q\nwant %q", r.body, want)
	}
	if ct := r.header.Get("Content-Type"); ct != "text/event-stream; charset=utf-8" {
		t.Errorf("Content-Type = %q", ct)
	}
	if cc := r.header.Get("Cache-Control"); cc != "no-cache" {
		t.Errorf("Cache-Control = %q", cc)
	}
}

// The mock's events arrive exactly as the mock produces them.
func TestStreamMockEventsInOrder(t *testing.T) {
	cfg := mock.Config{Tokens: []string{"a", "b", "c", "d"}}
	gw := newGateway(t, mock.New(cfg))
	got := post(t, gw.URL+"/v1/chat/completions", streamReq).body

	// The same answer read straight from a second mock.
	req, err := parseRequest(backend.PathChatCompletions, []byte(streamReq))
	if err != nil {
		t.Fatal(err)
	}
	s, err := mock.New(cfg).Chat(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	var want strings.Builder
	for {
		ev, err := s.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		want.Write(ev)
	}
	if got != want.String() {
		t.Errorf("events:\n got %q\nwant %q", got, want.String())
	}
	if !strings.Contains(got, `"usage"`) {
		t.Error("no usage chunk: include_usage wasn't injected")
	}
}

// timedBackend records when its stream hands out each part.
type timedBackend struct {
	backend.Backend
	sent chan time.Time
}

func (b timedBackend) Chat(ctx context.Context, req *backend.Request) (backend.Stream, error) {
	s, err := b.Backend.Chat(ctx, req)
	if err != nil {
		return nil, err
	}
	return timedStream{s, b.sent}, nil
}

type timedStream struct {
	backend.Stream
	sent chan time.Time
}

func (s timedStream) Next() ([]byte, error) {
	p, err := s.Stream.Next()
	if err == nil {
		select {
		case s.sent <- time.Now():
		default:
		}
	}
	return p, err
}

// The first event is flushed to the client right away, though the next one
// is seconds away.
func TestFirstEventFlushedQuickly(t *testing.T) {
	sent := make(chan time.Time, 1)
	b := timedBackend{mock.New(mock.Config{Latency: 20 * time.Millisecond, TokenRate: 0.2}), sent}
	gw := newGateway(t, b)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ev := openStream(ctx, t, gw.URL+"/v1/chat/completions", streamReq)
	received := time.Now()
	if !strings.Contains(ev, `"role":"assistant"`) {
		t.Errorf("first event = %q", ev)
	}
	if d := received.Sub(<-sent); d > 50*time.Millisecond {
		t.Errorf("first event reached the client %v after the backend sent it, want under 50ms", d)
	}
}

// A client that goes away cancels the backend request within 1s.
func TestClientDisconnectCancelsBackend(t *testing.T) {
	m := mock.New(mock.Config{TokenRate: 1, Tokens: strings.Split(strings.Repeat("x", 60), "")})
	gw := newGateway(t, m)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	openStream(ctx, t, gw.URL+"/v1/chat/completions", streamReq)
	cancel()
	start := time.Now()
	select {
	case <-m.Canceled():
		t.Logf("backend cancelled %v after the client left", time.Since(start))
	case <-time.After(time.Second):
		t.Fatal("backend request still running 1s after the client left")
	}
}

// The same through the vllm backend: the upstream HTTP request ends.
func TestClientDisconnectCancelsUpstream(t *testing.T) {
	upstreamDone := make(chan struct{})
	up := newUpstream(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		writeSlowly(w, "data: {\"choices\":[]}\n\n")
		<-r.Context().Done()
		close(upstreamDone)
	})
	gw := newGateway(t, up.backend(t))

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	openStream(ctx, t, gw.URL+"/v1/chat/completions", streamReq)
	cancel()
	select {
	case <-upstreamDone:
	case <-time.After(time.Second):
		t.Fatal("upstream request still open 1s after the client left")
	}
}

// A client that leaves while the backend is still connecting.
func TestClientDisconnectBeforeAnswer(t *testing.T) {
	entered := make(chan struct{})
	b := fakeBackend{chat: func(ctx context.Context, _ *backend.Request) (backend.Stream, error) {
		close(entered)
		<-ctx.Done()
		return nil, ctx.Err()
	}}
	gw := newGateway(t, b)
	ctx, cancel := context.WithCancel(context.Background())
	errc := make(chan error, 1)
	go func() {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, gw.URL+"/v1/chat/completions", strings.NewReader(streamReq))
		if err != nil {
			errc <- err
			return
		}
		authorize(req)
		resp, err := http.DefaultClient.Do(req)
		if err == nil {
			_ = resp.Body.Close()
		}
		errc <- err
	}()
	<-entered
	cancel()
	if err := <-errc; !errors.Is(err, context.Canceled) {
		t.Errorf("request = %v, want context.Canceled", err)
	}
}

// Tool-call deltas pass through untouched, and the tools in the request
// reach the backend untouched.
func TestToolCallDeltasUntouched(t *testing.T) {
	const reqBody = `{"model":"vramless/test","stream":true,` +
		`"messages":[{"role":"user","content":"read the readme"}],` +
		`"tools":[{"type":"function","function":{"name":"read","description":"Read a file","parameters":{"type":"object","properties":{"filePath":{"type":"string"}},"required":["filePath"]}}},` +
		`{"type":"function","function":{"name":"glob","parameters":{"type":"object","properties":{"pattern":{"type":"string"}}}}}],` +
		`"tool_choice":"auto","parallel_tool_calls":true}`
	head := `data: {"id":"chatcmpl-9","object":"chat.completion.chunk","created":1765650000,"model":"vramless/test","choices":[{"index":0,`
	events := []string{
		head + `"delta":{"role":"assistant","content":""},"logprobs":null,"finish_reason":null}]}` + "\n\n",
		head + `"delta":{"tool_calls":[{"id":"chatcmpl-tool-a1","type":"function","index":0,"function":{"name":"read","arguments":""}}]},"logprobs":null,"finish_reason":null}]}` + "\n\n",
		head + `"delta":{"tool_calls":[{"index":0,"function":{"arguments":"{\"filePath\": \"REA"}}]},"logprobs":null,"finish_reason":null}]}` + "\n\n",
		head + `"delta":{"tool_calls":[{"index":0,"function":{"arguments":"DME.md\"}"}}]},"logprobs":null,"finish_reason":null}]}` + "\n\n",
		head + `"delta":{"tool_calls":[{"id":"chatcmpl-tool-b2","type":"function","index":1,"function":{"name":"glob","arguments":"{\"pattern\": "}}]},"logprobs":null,"finish_reason":null}]}` + "\n\n",
		head + `"delta":{"tool_calls":[{"index":1,"function":{"arguments":"\"**/*.go\"}"}}]},"logprobs":null,"finish_reason":null}]}` + "\n\n",
		head + `"delta":{},"logprobs":null,"finish_reason":"tool_calls","stop_reason":null}]}` + "\n\n",
		`data: {"id":"chatcmpl-9","object":"chat.completion.chunk","created":1765650000,"model":"vramless/test","choices":[],"usage":{"prompt_tokens":40,"total_tokens":60,"completion_tokens":20}}` + "\n\n",
		"data: [DONE]\n\n",
	}
	up := newUpstream(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		writeSlowly(w, events...)
	})
	gw := newGateway(t, up.backend(t))

	got := post(t, gw.URL+"/v1/chat/completions", reqBody).body
	if want := strings.Join(events, ""); got != want {
		t.Fatalf("tool-call stream changed:\n got %q\nwant %q", got, want)
	}
	wantReq := strings.TrimSuffix(reqBody, "}") + `,"stream_options":{"include_usage":true}}`
	if sent := up.lastBody(t); string(sent) != wantReq {
		t.Errorf("request reached the backend as\n%s\nwant\n%s", sent, wantReq)
	}

	// The client can rebuild both calls from the deltas.
	type call struct{ id, name, args string }
	calls := map[int]*call{}
	for _, ev := range strings.SplitAfter(got, "\n\n") {
		data, ok := backend.EventData([]byte(ev))
		if !ok || string(data) == "[DONE]" {
			continue
		}
		var chunk struct {
			Choices []struct {
				Delta struct {
					ToolCalls []struct {
						Index    int    `json:"index"`
						ID       string `json:"id"`
						Function struct {
							Name      string `json:"name"`
							Arguments string `json:"arguments"`
						} `json:"function"`
					} `json:"tool_calls"`
				} `json:"delta"`
			} `json:"choices"`
		}
		if err := json.Unmarshal(data, &chunk); err != nil {
			t.Fatalf("event %q: %v", ev, err)
		}
		for _, c := range chunk.Choices {
			for _, tc := range c.Delta.ToolCalls {
				if calls[tc.Index] == nil {
					calls[tc.Index] = &call{}
				}
				calls[tc.Index].id += tc.ID
				calls[tc.Index].name += tc.Function.Name
				calls[tc.Index].args += tc.Function.Arguments
			}
		}
	}
	want := map[int]call{
		0: {"chatcmpl-tool-a1", "read", `{"filePath": "README.md"}`},
		1: {"chatcmpl-tool-b2", "glob", `{"pattern": "**/*.go"}`},
	}
	for i, w := range want {
		if calls[i] == nil || *calls[i] != w {
			t.Errorf("tool call %d = %+v, want %+v", i, calls[i], w)
		}
		if calls[i] != nil && !json.Valid([]byte(calls[i].args)) {
			t.Errorf("tool call %d arguments aren't JSON: %s", i, calls[i].args)
		}
	}
}

// A non-streamed answer passes through unchanged, and so does its request.
func TestNonStreamedPassThrough(t *testing.T) {
	const reqBody = `{"model":"vramless/test", "messages":[{"role":"user","content":"hi"}], "tools":[], "response_format":{"type":"json_object"}}`
	answer := "{\n  \"id\": \"chatcmpl-1\", \"object\": \"chat.completion\",\n  \"choices\": [{\"index\": 0, \"message\": {\"role\": \"assistant\", \"content\": \"h\\u00e9 👋\", \"tool_calls\": [{\"id\": \"t1\", \"type\": \"function\", \"function\": {\"name\": \"read\", \"arguments\": \"{\\\"filePath\\\": \\\"a\\\"}\"}}]}, \"finish_reason\": \"tool_calls\"}],\n  \"usage\": {\"prompt_tokens\": 5, \"completion_tokens\": 7, \"total_tokens\": 12},\n  \"x\": 1.50e2\n}\n"
	up := newUpstream(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		writeSlowly(w, answer[:40], answer[40:])
	})
	gw := newGateway(t, up.backend(t))

	r := post(t, gw.URL+"/v1/chat/completions", reqBody)
	if r.body != answer {
		t.Errorf("answer changed:\n got %q\nwant %q", r.body, answer)
	}
	if r.status != http.StatusOK || r.header.Get("Content-Type") != "application/json" {
		t.Errorf("status %d, Content-Type %q", r.status, r.header.Get("Content-Type"))
	}
	if sent := up.lastBody(t); string(sent) != reqBody {
		t.Errorf("request reached the backend as %q, want it unchanged", sent)
	}
}

func TestCompletionsEndpoint(t *testing.T) {
	up := newUpstream(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/completions" {
			t.Errorf("upstream path = %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		writeSlowly(w, "data: {\"choices\":[{\"text\":\"x\"}]}\n\n", "data: [DONE]\n\n")
	})
	gw := newGateway(t, up.backend(t))
	got := post(t, gw.URL+"/v1/completions", `{"model":"m","prompt":"p","stream":true}`).body
	if got != "data: {\"choices\":[{\"text\":\"x\"}]}\n\ndata: [DONE]\n\n" {
		t.Errorf("body = %q", got)
	}
	if sent := up.lastBody(t); string(sent) != `{"model":"m","prompt":"p","stream":true,"stream_options":{"include_usage":true}}` {
		t.Errorf("upstream body = %s", sent)
	}
}

// Nothing follows [DONE], even if the backend keeps sending.
func TestNothingAfterDone(t *testing.T) {
	s := &fakeStream{contentType: backend.ContentTypeEventStream, parts: [][]byte{
		[]byte("data: {}\n\n"), []byte("data: [DONE]\n\n"), []byte("data: late\n\n"),
	}}
	gw := newGateway(t, streaming(s))
	if got := post(t, gw.URL+"/v1/chat/completions", streamReq).body; got != "data: {}\n\ndata: [DONE]\n\n" {
		t.Errorf("body = %q", got)
	}
}

// errorEvent decodes the error event that ends a broken stream.
func errorEvent(t *testing.T, ev string) apiError {
	t.Helper()
	data, ok := backend.EventData([]byte(ev))
	if !ok {
		t.Fatalf("last event %q has no data", ev)
	}
	var body errorBody
	if err := json.Unmarshal(data, &body); err != nil || body.Error.Message == "" {
		t.Fatalf("last event %q isn't an OpenAI error: %v", ev, err)
	}
	return body.Error
}

// A stream that breaks after the first token ends with an error event and
// no [DONE].
func TestStreamBreaksMidAnswer(t *testing.T) {
	gw := newGateway(t, mock.New(mock.Config{Tokens: []string{"a", "b", "c"}, Fail: true, FailAfter: 2}))
	r := post(t, gw.URL+"/v1/chat/completions", streamReq)
	if r.status != http.StatusOK {
		t.Fatalf("status = %d", r.status)
	}
	got := r.body
	events := strings.SplitAfter(got, "\n\n")
	events = events[:len(events)-1] // the empty string after the last event
	if len(events) != 3 {
		t.Fatalf("got %d events, want 2 tokens and an error: %q", len(events), events)
	}
	e := errorEvent(t, events[2])
	if e.Code == nil || *e.Code != codeStreamBroken || !strings.Contains(e.Message, "broken") {
		t.Errorf("error event = %+v", e)
	}
	if strings.Contains(got, "[DONE]") {
		t.Error("[DONE] sent after an error")
	}
}

// A stream that ends without [DONE] is broken, not finished.
func TestStreamEndsWithoutDone(t *testing.T) {
	up := newUpstream(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		writeSlowly(w, "data: {\"choices\":[]}\n\n")
	})
	gw := newGateway(t, up.backend(t))
	events := strings.SplitAfter(post(t, gw.URL+"/v1/chat/completions", streamReq).body, "\n\n")
	if len(events) != 3 || events[0] != "data: {\"choices\":[]}\n\n" {
		t.Fatalf("events = %q", events)
	}
	if e := errorEvent(t, events[1]); !strings.Contains(e.Message, "before [DONE]") {
		t.Errorf("error event = %+v", e)
	}
}

// A stream that breaks before its first event gets a proper error status.
func TestStreamBreaksBeforeFirstEvent(t *testing.T) {
	gw := newGateway(t, mock.New(mock.Config{Fail: true}))
	e := decodeError(t, post(t, gw.URL+"/v1/chat/completions", streamReq), http.StatusBadGateway)
	if *e.Code != codeBackend || e.Type != "server_error" {
		t.Errorf("error = %+v", e)
	}
}

func TestEmptyAnswer(t *testing.T) {
	gw := newGateway(t, streaming(&fakeStream{contentType: "application/json"}))
	decodeError(t, post(t, gw.URL+"/v1/chat/completions", `{"model":"m"}`), http.StatusBadGateway)
}

// A non-streamed answer that breaks is cut off rather than ended cleanly,
// so that the client can't take it for a whole answer.
func TestNonStreamedBreakCutsConnection(t *testing.T) {
	s := &fakeStream{contentType: "application/json", parts: [][]byte{[]byte(`{"id":"x",`)}, err: errors.New("connection reset")}
	gw := newGateway(t, streaming(s))
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, gw.URL+"/v1/chat/completions", strings.NewReader(`{"model":"m"}`))
	if err != nil {
		t.Fatal(err)
	}
	authorize(req)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	if _, err := io.ReadAll(resp.Body); err == nil {
		t.Error("read the cut answer without an error")
	}
}

func TestDefaultContentType(t *testing.T) {
	gw := newGateway(t, streaming(&fakeStream{parts: [][]byte{[]byte(`{}`)}}))
	r := post(t, gw.URL+"/v1/chat/completions", `{"model":"m"}`)
	if r.body != "{}" || r.header.Get("Content-Type") != "application/json" {
		t.Errorf("body %q, Content-Type %q", r.body, r.header.Get("Content-Type"))
	}
}
