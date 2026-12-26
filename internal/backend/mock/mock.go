// Package mock is a Backend for tests: it answers every request with a
// generated OpenAI-compatible answer, with a configurable latency, token
// rate and failure.
package mock

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"time"

	"github.com/momoElbn/vramless/internal/backend"
)

// ErrBroken is the error of a stream that Config.Fail breaks.
var ErrBroken = errors.New("mock: stream broken")

// DefaultTokens is the answer when Config.Tokens is empty.
var DefaultTokens = []string{"Hello", " from", " the", " mock", " backend", "."}

// Config sets how the mock answers.
type Config struct {
	// Latency is the wait before the first token.
	Latency time.Duration
	// TokenRate is the tokens per second after the first one. Zero sends
	// them back to back.
	TokenRate float64
	// Tokens is the answer, one token per streamed event. Empty means
	// DefaultTokens.
	Tokens []string
	// Fail breaks the answer after FailAfter tokens, like a backend that
	// dies mid-answer: Next returns ErrBroken. FailAfter 0 breaks it before
	// the first token; FailAfter len(Tokens) or more breaks it after the
	// last token, before the finish event. A non-streamed answer breaks
	// before any of it.
	Fail      bool
	FailAfter int
	// HealthErr is what Health returns.
	HealthErr error
}

// Backend is the mock backend. It is safe for concurrent use.
type Backend struct {
	cfg Config

	mu       sync.Mutex
	requests []backend.Request

	cancelOnce sync.Once
	canceled   chan struct{}
}

var _ backend.Backend = (*Backend)(nil)

// New returns a mock backend.
func New(cfg Config) *Backend {
	if len(cfg.Tokens) == 0 {
		cfg.Tokens = DefaultTokens
	}
	return &Backend{cfg: cfg, canceled: make(chan struct{})}
}

// Requests returns a copy of every request received so far, in order.
func (b *Backend) Requests() []backend.Request {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]backend.Request, len(b.requests))
	for i, r := range b.requests {
		r.Body = append([]byte(nil), r.Body...)
		out[i] = r
	}
	return out
}

// Canceled is closed the first time a request's context is cancelled
// before its stream is closed: the client went away mid-answer.
func (b *Backend) Canceled() <-chan struct{} { return b.canceled }

// Health returns Config.HealthErr.
func (b *Backend) Health(context.Context) error { return b.cfg.HealthErr }

// Chat starts an answer to req.
func (b *Backend) Chat(ctx context.Context, req *backend.Request) (backend.Stream, error) {
	r := *req
	r.Body = append([]byte(nil), req.Body...)
	b.mu.Lock()
	b.requests = append(b.requests, r)
	n := len(b.requests)
	b.mu.Unlock()

	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s := &stream{
		ctx:   ctx,
		cfg:   b.cfg,
		req:   r,
		id:    fmt.Sprintf("mock-%d", n),
		start: time.Now(),
	}
	s.canceled = func() { b.cancelOnce.Do(func() { close(b.canceled) }) }
	s.stopWatch = context.AfterFunc(ctx, s.canceled)
	return s, nil
}

type stream struct {
	ctx       context.Context
	cfg       Config
	req       backend.Request
	id        string
	start     time.Time
	canceled  func() // reports that the request was cancelled
	stopWatch func() bool
	sent      int  // tokens sent
	tail      int  // events sent after the last token
	done      bool // the whole answer was returned
}

func (s *stream) ContentType() string {
	if s.req.Stream {
		return backend.ContentTypeEventStream
	}
	return "application/json"
}

func (s *stream) Close() error {
	// A cancelled context wakes Next before it starts the AfterFunc, so Close
	// can stop the func although the request was cancelled: report it here.
	if s.stopWatch() && s.ctx.Err() != nil {
		s.canceled()
	}
	return nil
}

func (s *stream) Next() ([]byte, error) {
	if s.done {
		return nil, io.EOF
	}
	if !s.req.Stream {
		// The whole answer comes at once, when the last token is generated.
		if err := s.waitFor(len(s.cfg.Tokens) - 1); err != nil {
			return nil, err
		}
		if s.cfg.Fail {
			return nil, fmt.Errorf("%w before the answer", ErrBroken)
		}
		s.done = true
		return s.whole(), nil
	}

	if s.sent < len(s.cfg.Tokens) {
		if s.cfg.Fail && s.sent == s.cfg.FailAfter {
			return nil, fmt.Errorf("%w after %d tokens", ErrBroken, s.sent)
		}
		if err := s.waitFor(s.sent); err != nil {
			return nil, err
		}
		s.sent++
		return s.event(s.tokenChunk(s.sent - 1)), nil
	}

	if s.cfg.Fail { // FailAfter >= len(Tokens): break after the last token
		return nil, fmt.Errorf("%w after %d tokens", ErrBroken, s.sent)
	}
	// After the last token: the finish chunk, the usage chunk if the
	// request asked for it, then [DONE].
	s.tail++
	switch {
	case s.tail == 1:
		return s.event(s.finishChunk()), nil
	case s.tail == 2 && includeUsage(s.req.Body):
		return s.event(s.usageChunk()), nil
	default:
		s.done = true
		return []byte("data: [DONE]\n\n"), nil
	}
}

// waitFor waits until token i is due: Latency for the first one, then one
// every 1/TokenRate seconds.
func (s *stream) waitFor(i int) error {
	due := s.cfg.Latency
	if s.cfg.TokenRate > 0 && i > 0 {
		due += time.Duration(float64(i) / s.cfg.TokenRate * float64(time.Second))
	}
	wait := time.Until(s.start.Add(due))
	if wait <= 0 {
		return s.ctx.Err()
	}
	t := time.NewTimer(wait)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-s.ctx.Done():
		return s.ctx.Err()
	}
}

func (s *stream) chat() bool { return s.req.Path != backend.PathCompletions }

func (s *stream) event(v any) []byte {
	data, err := json.Marshal(v)
	if err != nil {
		panic(fmt.Sprintf("mock: marshal event: %v", err)) // only fixed types are marshalled
	}
	return append(append([]byte("data: "), data...), "\n\n"...)
}

func (s *stream) object(chunk bool) string {
	switch {
	case s.chat() && chunk:
		return "chat.completion.chunk"
	case s.chat():
		return "chat.completion"
	default:
		return "text_completion"
	}
}

type answer struct {
	ID      string   `json:"id"`
	Object  string   `json:"object"`
	Created int64    `json:"created"`
	Model   string   `json:"model"`
	Choices []choice `json:"choices"`
	Usage   *usage   `json:"usage,omitempty"`
}

type choice struct {
	Index        int      `json:"index"`
	Delta        *message `json:"delta,omitempty"`   // chat chunks
	Message      *message `json:"message,omitempty"` // chat answers
	Text         *string  `json:"text,omitempty"`    // completions
	FinishReason *string  `json:"finish_reason"`
}

type message struct {
	Role    string  `json:"role,omitempty"`
	Content *string `json:"content,omitempty"`
}

type usage struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
	TotalTokens      int `json:"total_tokens"`
}

func (s *stream) answer(chunk bool, c choice) answer {
	return answer{ID: s.id, Object: s.object(chunk), Model: s.req.Model, Choices: []choice{c}}
}

func (s *stream) tokenChunk(i int) answer {
	tok := s.cfg.Tokens[i]
	if !s.chat() {
		return s.answer(true, choice{Text: &tok})
	}
	m := &message{Content: &tok}
	if i == 0 {
		m.Role = "assistant"
	}
	return s.answer(true, choice{Delta: m})
}

func (s *stream) finishChunk() answer {
	stop := "stop"
	if !s.chat() {
		empty := ""
		return s.answer(true, choice{Text: &empty, FinishReason: &stop})
	}
	return s.answer(true, choice{Delta: &message{}, FinishReason: &stop})
}

func (s *stream) usageChunk() answer {
	a := s.answer(true, choice{})
	a.Choices = []choice{}
	a.Usage = s.usage()
	return a
}

func (s *stream) whole() []byte {
	text := strings.Join(s.cfg.Tokens, "")
	stop := "stop"
	c := choice{FinishReason: &stop}
	if s.chat() {
		c.Message = &message{Role: "assistant", Content: &text}
	} else {
		c.Text = &text
	}
	a := s.answer(false, c)
	a.Usage = s.usage()
	data, err := json.Marshal(a)
	if err != nil {
		panic(fmt.Sprintf("mock: marshal answer: %v", err)) // only fixed types are marshalled
	}
	return data
}

// usage counts the answer's tokens exactly and stands in a rough count for
// the prompt's, since the mock has no tokenizer.
func (s *stream) usage() *usage {
	prompt := len(s.req.Body) / 4
	return &usage{PromptTokens: prompt, CompletionTokens: len(s.cfg.Tokens), TotalTokens: prompt + len(s.cfg.Tokens)}
}

// includeUsage reports whether body asks for stream_options.include_usage.
func includeUsage(body []byte) bool {
	var req struct {
		StreamOptions *struct {
			IncludeUsage bool `json:"include_usage"`
		} `json:"stream_options"`
	}
	return json.Unmarshal(body, &req) == nil && req.StreamOptions != nil && req.StreamOptions.IncludeUsage
}
