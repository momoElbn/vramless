package mock

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/momoElbn/vramless/internal/backend"
)

func chatReq(stream bool, body string) *backend.Request {
	return &backend.Request{Path: backend.PathChatCompletions, Model: "m", Stream: stream, Body: []byte(body)}
}

// readAll returns every part of s until io.EOF or an error.
func readAll(s backend.Stream) ([]string, error) {
	var parts []string
	for {
		p, err := s.Next()
		if errors.Is(err, io.EOF) {
			return parts, nil
		}
		if err != nil {
			return parts, err
		}
		parts = append(parts, string(p))
	}
}

type chunk struct {
	Object  string `json:"object"`
	Model   string `json:"model"`
	Choices []struct {
		Delta struct {
			Role    string `json:"role"`
			Content string `json:"content"`
		} `json:"delta"`
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
		Text         string  `json:"text"`
		FinishReason *string `json:"finish_reason"`
	} `json:"choices"`
	Usage *struct {
		PromptTokens     int `json:"prompt_tokens"`
		CompletionTokens int `json:"completion_tokens"`
		TotalTokens      int `json:"total_tokens"`
	} `json:"usage"`
}

func decodeEvent(t *testing.T, ev string) chunk {
	t.Helper()
	data, ok := backend.EventData([]byte(ev))
	if !ok {
		t.Fatalf("event %q has no data", ev)
	}
	var c chunk
	if err := json.Unmarshal(data, &c); err != nil {
		t.Fatalf("event %q: %v", ev, err)
	}
	return c
}

func TestStreamedChat(t *testing.T) {
	b := New(Config{Tokens: []string{"a", "b"}})
	s, err := b.Chat(context.Background(), chatReq(true, `{"model":"m","stream":true,"stream_options":{"include_usage":true}}`))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if s.ContentType() != backend.ContentTypeEventStream {
		t.Errorf("ContentType = %q", s.ContentType())
	}
	events, err := readAll(s)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 5 {
		t.Fatalf("got %d events, want 2 tokens + finish + usage + [DONE]: %q", len(events), events)
	}
	first := decodeEvent(t, events[0])
	if first.Object != "chat.completion.chunk" || first.Model != "m" ||
		first.Choices[0].Delta.Role != "assistant" || first.Choices[0].Delta.Content != "a" {
		t.Errorf("first chunk = %+v", first)
	}
	if c := decodeEvent(t, events[1]); c.Choices[0].Delta.Role != "" || c.Choices[0].Delta.Content != "b" {
		t.Errorf("second chunk = %+v", c)
	}
	if c := decodeEvent(t, events[2]); c.Choices[0].FinishReason == nil || *c.Choices[0].FinishReason != "stop" {
		t.Errorf("finish chunk = %+v", c)
	}
	if c := decodeEvent(t, events[3]); c.Usage == nil || c.Usage.CompletionTokens != 2 || len(c.Choices) != 0 {
		t.Errorf("usage chunk = %+v", c)
	}
	if !backend.IsDone([]byte(events[4])) {
		t.Errorf("last event = %q, want [DONE]", events[4])
	}
}

func TestStreamedWithoutUsage(t *testing.T) {
	s, err := New(Config{}).Chat(context.Background(), chatReq(true, `{"stream":true}`))
	if err != nil {
		t.Fatal(err)
	}
	events, err := readAll(s)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != len(DefaultTokens)+2 {
		t.Errorf("got %d events, want tokens + finish + [DONE]", len(events))
	}
	for _, ev := range events {
		if strings.Contains(ev, `"usage"`) {
			t.Errorf("event %q has usage, but the request didn't ask for it", ev)
		}
	}
}

func TestStreamedCompletion(t *testing.T) {
	req := &backend.Request{Path: backend.PathCompletions, Model: "m", Stream: true, Body: []byte(`{}`)}
	s, err := New(Config{Tokens: []string{"x"}}).Chat(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	events, err := readAll(s)
	if err != nil {
		t.Fatal(err)
	}
	if c := decodeEvent(t, events[0]); c.Object != "text_completion" || c.Choices[0].Text != "x" {
		t.Errorf("first chunk = %+v", c)
	}
}

func TestNonStreamed(t *testing.T) {
	for _, tt := range []struct {
		path, object string
	}{
		{backend.PathChatCompletions, "chat.completion"},
		{backend.PathCompletions, "text_completion"},
	} {
		req := &backend.Request{Path: tt.path, Model: "m", Body: []byte(`{"model":"m"}`)}
		s, err := New(Config{Tokens: []string{"x", "y"}}).Chat(context.Background(), req)
		if err != nil {
			t.Fatal(err)
		}
		if s.ContentType() != "application/json" {
			t.Errorf("ContentType = %q", s.ContentType())
		}
		parts, err := readAll(s)
		if err != nil || len(parts) != 1 {
			t.Fatalf("%s: parts = %q, %v", tt.path, parts, err)
		}
		var c chunk
		if err := json.Unmarshal([]byte(parts[0]), &c); err != nil {
			t.Fatal(err)
		}
		if c.Object != tt.object || c.Choices[0].Message.Content+c.Choices[0].Text != "xy" || c.Usage == nil {
			t.Errorf("%s: answer = %s", tt.path, parts[0])
		}
	}
}

func TestFailAfter(t *testing.T) {
	for _, n := range []int{0, 2, 10} {
		s, err := New(Config{Tokens: []string{"a", "b", "c"}, Fail: true, FailAfter: n}).Chat(context.Background(), chatReq(true, `{}`))
		if err != nil {
			t.Fatal(err)
		}
		events, err := readAll(s)
		if !errors.Is(err, ErrBroken) {
			t.Errorf("FailAfter %d: err = %v, want ErrBroken", n, err)
		}
		if want := min(n, 3); len(events) != want {
			t.Errorf("FailAfter %d: got %d events before the break, want %d", n, len(events), want)
		}
	}
	s, err := New(Config{Fail: true}).Chat(context.Background(), chatReq(false, `{}`))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Next(); !errors.Is(err, ErrBroken) {
		t.Errorf("non-streamed Next = %v, want ErrBroken", err)
	}
}

func TestLatencyAndRate(t *testing.T) {
	b := New(Config{Latency: 50 * time.Millisecond, TokenRate: 20, Tokens: []string{"a", "b", "c"}})
	start := time.Now()
	s, err := b.Chat(context.Background(), chatReq(true, `{}`))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Next(); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(start); d < 50*time.Millisecond {
		t.Errorf("first token after %v, want at least the 50ms latency", d)
	}
	if _, err := readAll(s); err != nil {
		t.Fatal(err)
	}
	// Two more tokens at 20/s: at least 100ms after the first.
	if d := time.Since(start); d < 150*time.Millisecond {
		t.Errorf("last token after %v, want at least 150ms", d)
	}
}

func TestCancel(t *testing.T) {
	b := New(Config{Latency: time.Hour})
	ctx, cancel := context.WithCancel(context.Background())
	s, err := b.Chat(ctx, chatReq(true, `{}`))
	if err != nil {
		t.Fatal(err)
	}
	errc := make(chan error, 1)
	go func() {
		_, err := s.Next()
		errc <- err
	}()
	cancel()
	select {
	case err := <-errc:
		if !errors.Is(err, context.Canceled) {
			t.Errorf("Next = %v, want context.Canceled", err)
		}
	case <-time.After(time.Second):
		t.Fatal("Next didn't return after cancel")
	}
	select {
	case <-b.Canceled():
	case <-time.After(time.Second):
		t.Fatal("Canceled not closed")
	}
	if _, err := b.Chat(ctx, chatReq(true, `{}`)); !errors.Is(err, context.Canceled) {
		t.Errorf("Chat on a cancelled context = %v", err)
	}
}

// Cancelling the context after the stream is closed is the normal end of a
// request, not a client going away.
func TestCancelAfterClose(t *testing.T) {
	b := New(Config{})
	ctx, cancel := context.WithCancel(context.Background())
	s, err := b.Chat(ctx, chatReq(true, `{}`))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := readAll(s); err != nil {
		t.Fatal(err)
	}
	_ = s.Close()
	cancel()
	select {
	case <-b.Canceled():
		t.Error("Canceled closed after a normal end")
	case <-time.After(50 * time.Millisecond):
	}
}

func TestRequestsAndHealth(t *testing.T) {
	boom := errors.New("down")
	b := New(Config{HealthErr: boom})
	if err := b.Health(context.Background()); !errors.Is(err, boom) {
		t.Errorf("Health = %v", err)
	}
	req := chatReq(false, `{"model":"m"}`)
	if _, err := b.Chat(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	req.Body[2] = 'X' // the mock keeps its own copy
	got := b.Requests()
	if len(got) != 1 || string(got[0].Body) != `{"model":"m"}` || got[0].Model != "m" {
		t.Errorf("Requests = %+v", got)
	}
}
