package api

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"

	"github.com/momoElbn/vramless/internal/meter"
	"github.com/momoElbn/vramless/internal/telemetry"
)

// Recorder keeps a finished request's usage row; *meter.SQLite in the
// gateway.
type Recorder interface {
	Record(ctx context.Context, r meter.Request) error
}

const (
	// statusClientGone is the status recorded for a request the client
	// abandoned (nginx's 499): no status line says so.
	statusClientGone = 499
	// recordTimeout bounds writing the usage row, which happens after the
	// answer is sent.
	recordTimeout = 5 * time.Second
	// maxObservedBody bounds how much of a non-streamed answer is kept to
	// read its usage from. A bigger one is relayed all the same, with no
	// token counts.
	maxObservedBody = 8 << 20
	// maxModelLen bounds the model name stored with a request: it is the
	// client's string.
	maxModelLen = 200
)

// modelUnknown is the model label of a request for a model the stack
// doesn't serve.
const modelUnknown = "unknown"

// call is what the gateway learns about one completion request, for the
// usage row, the metrics, the trace and the log line.
type call struct {
	start   time.Time
	session string
	// model is what the request asked for; label is what metrics call it.
	model, label string
	stream       bool
	backend      string
	coldWait     time.Duration
	fallback     string
	refused      string // why the frontier model refused the request, if it did
	frontier     string // the frontier model that answered, from the pool
	// status is how the request ended when the status line doesn't say so:
	// a client that left, or an answer that broke after it started. Zero
	// means the status line is the outcome.
	status int

	ttft                  time.Duration
	prompt, completion    int
	cacheRead, cacheWrite int    // the part of prompt read from and written to the prompt cache
	body                  []byte // a non-streamed answer, kept for its usage
	bodyTooBig            bool

	span trace.Span
}

func newCall(start time.Time, span trace.Span) *call {
	return &call{start: start, backend: meter.BackendNone, label: modelUnknown, span: span}
}

// callOf returns the call a handler is serving. Outside the gateway's
// handler (tests of a single function) it is a call nobody reads.
func callOf(w http.ResponseWriter) *call {
	if r, ok := w.(*recorder); ok && r.call != nil {
		return r.call
	}
	return newCall(time.Now(), trace.SpanFromContext(context.Background()))
}

// usage is the token counts of an OpenAI answer.
type usage struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
	// Details split the prompt tokens: cached_tokens were read from the
	// prompt cache, and cache_write_tokens (the Bedrock backend's own field)
	// were written to it.
	Details struct {
		CachedTokens     int `json:"cached_tokens"`
		CacheWriteTokens int `json:"cache_write_tokens"`
	} `json:"prompt_tokens_details"`
}

// chunk is the part of a streamed answer's event the gateway reads: the
// first generated token, and the final usage event.
type chunk struct {
	Choices []struct {
		Text  string `json:"text"`
		Delta struct {
			Content          string          `json:"content"`
			ReasoningContent string          `json:"reasoning_content"`
			Reasoning        string          `json:"reasoning"`
			ToolCalls        json.RawMessage `json:"tool_calls"`
		} `json:"delta"`
	} `json:"choices"`
	Usage *usage `json:"usage"`
}

// hasToken reports whether the event carries generated output: text,
// reasoning or a tool call. The first event of a chat answer carries only
// the assistant role.
func (c *chunk) hasToken() bool {
	for _, ch := range c.Choices {
		d := ch.Delta
		if ch.Text != "" || d.Content != "" || d.ReasoningContent != "" || d.Reasoning != "" ||
			(len(d.ToolCalls) > 0 && string(d.ToolCalls) != "null" && string(d.ToolCalls) != "[]") {
			return true
		}
	}
	return false
}

var (
	usageKey = []byte(`"usage"`)
	dataLine = []byte("data:")
)

// observe looks at one part of the answer as it goes by: a whole SSE event,
// or a piece of a body. It never changes it.
func (c *call) observe(part []byte, sse bool) {
	if !sse {
		if c.ttft == 0 {
			c.ttft = since(c.start) // the first byte
		}
		if len(c.body)+len(part) > maxObservedBody {
			c.bodyTooBig = true
			c.body = nil
		} else if !c.bodyTooBig {
			c.body = append(c.body, part...)
		}
		return
	}
	needToken := c.ttft == 0
	if !needToken && !bytes.Contains(part, usageKey) {
		return // most events: nothing to read
	}
	now := since(c.start)
	for line := range bytes.SplitSeq(part, []byte("\n")) {
		payload, ok := bytes.CutPrefix(bytes.TrimRight(line, "\r"), dataLine)
		if !ok {
			continue
		}
		var ck chunk
		if json.Unmarshal(bytes.TrimSpace(payload), &ck) != nil {
			continue // [DONE], or not an event we know
		}
		if c.ttft == 0 && ck.hasToken() {
			c.ttft = max(now, time.Nanosecond)
		}
		if ck.Usage != nil {
			c.setUsage(ck.Usage)
		}
	}
}

// finishBody reads the usage from a non-streamed answer that ended whole.
func (c *call) finishBody() {
	var a struct {
		Usage *usage `json:"usage"`
	}
	if !c.bodyTooBig && json.Unmarshal(c.body, &a) == nil && a.Usage != nil {
		c.setUsage(a.Usage)
	}
	c.body = nil
}

func (c *call) setUsage(u *usage) {
	c.prompt, c.completion = u.PromptTokens, u.CompletionTokens
	c.cacheRead, c.cacheWrite = u.Details.CachedTokens, u.Details.CacheWriteTokens
}

// since is the time since t, at least a nanosecond so that zero can mean
// "not yet".
func since(t time.Time) time.Duration { return max(time.Since(t), time.Nanosecond) }

// finish writes the request's usage row, counts it in the metrics and ends
// its span. It runs when the handler ends, also when it aborts the response
// with a panic. A failure to meter never fails the request.
func (s *Server) finish(w http.ResponseWriter, r *http.Request, c *call) {
	status := c.status
	if rec, ok := w.(*recorder); ok && status == 0 {
		status = rec.status
	}
	if status == 0 {
		status = statusClientGone // nothing was sent: the client left first
	}
	dur := time.Since(c.start)

	annotate(w,
		slog.String("session", c.session),
		slog.Int("prompt_tokens", c.prompt),
		slog.Int("completion_tokens", c.completion),
		slog.Int("cache_read_tokens", c.cacheRead),
		slog.Int("cache_write_tokens", c.cacheWrite),
		slog.Int64("ttft_ms", c.ttft.Milliseconds()),
		slog.Int("outcome_status", status))

	row := meter.Request{
		TS: c.start, Stack: s.stack, Model: truncate(c.model, maxModelLen), Backend: c.backend,
		PromptTokens: c.prompt, CompletionTokens: c.completion,
		CacheReadTokens: c.cacheRead, CacheWriteTokens: c.cacheWrite, FallbackReason: c.fallback,
		FallbackRefused: c.refused, FrontierModel: c.frontier,
		TTFT: c.ttft, Duration: dur, Status: status, SessionID: c.session, ColdWait: c.coldWait,
	}
	if s.meter != nil {
		// The client may be gone, which cancels the request's context.
		ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), recordTimeout)
		if err := s.meter.Record(ctx, row); err != nil {
			s.log.LogAttrs(ctx, slog.LevelWarn, "record usage", slog.String("error", err.Error()))
		}
		cancel()
	}
	s.metrics.Observe(telemetry.Request{
		Model: c.label, Backend: c.backend, Status: status, Streamed: c.stream,
		TTFT: c.ttft, Duration: dur, ColdWait: c.coldWait, FallbackReason: c.fallback,
		PromptTokens: c.prompt, CompletionTokens: c.completion,
	})

	c.span.SetAttributes(
		attribute.String("vramless.model", row.Model),
		attribute.String("vramless.backend", c.backend),
		attribute.String("vramless.session", c.session),
		attribute.Bool("vramless.stream", c.stream),
		attribute.Int64("vramless.cold_wait_ms", c.coldWait.Milliseconds()),
		attribute.Int64("vramless.ttft_ms", c.ttft.Milliseconds()),
		attribute.Int("vramless.prompt_tokens", c.prompt),
		attribute.Int("vramless.completion_tokens", c.completion),
		attribute.Int("http.response.status_code", status))
	if c.fallback != "" {
		c.span.SetAttributes(attribute.String("vramless.fallback_reason", c.fallback))
	}
	if c.refused != "" {
		c.span.SetAttributes(attribute.String("vramless.fallback_refused", c.refused))
	}
	if c.frontier != "" {
		c.span.SetAttributes(attribute.String("vramless.frontier_model", c.frontier))
	}
	if status >= 500 {
		c.span.SetStatus(codes.Error, http.StatusText(status))
	}
	c.span.End()
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return strings.ToValidUTF8(s[:n], "") // a cut can split a character
}
