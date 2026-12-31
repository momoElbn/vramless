// Package chat sends chat requests to an OpenAI-compatible server, as opencode
// does, and reads the answer's text and tool calls.
package chat

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Client is one model on one server.
type Client struct {
	BaseURL string // ends in /v1
	Key     string // empty: none is sent
	Model   string
	HTTP    *http.Client
}

// Message is one message of a conversation.
type Message struct {
	Role       string     `json:"role"`
	Content    string     `json:"content"`
	ToolCalls  []ToolCall `json:"tool_calls,omitempty"`
	ToolCallID string     `json:"tool_call_id,omitempty"`
}

// ToolCall is a call as the protocol writes it.
type ToolCall struct {
	ID       string   `json:"id"`
	Type     string   `json:"type"`
	Function Function `json:"function"`
}

// Function is the tool and its arguments, which are JSON in a string.
type Function struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

// Request is one turn.
type Request struct {
	Messages    []Message
	Tools       []json.RawMessage
	ToolChoice  string   // empty: the server's default, auto
	Temperature *float64 // nil: the server's default
	MaxTokens   int
	Stream      bool
	// CountPieces asks for the token count with every piece of a streamed
	// answer, which vLLM knows (continuous_usage_stats): one piece can hold
	// many tokens.
	CountPieces bool
}

// Answer is what the model said.
type Answer struct {
	Text         string // without its reasoning
	Calls        []ToolCall
	Finish       string // finish_reason
	PromptTokens int
	OutputTokens int

	// Of a streamed answer: the wait for its first token, reasoning included,
	// and the tokens a second after it.
	TTFT       time.Duration
	TokensPerS float64
}

// StatusError is an answer that isn't 200.
type StatusError struct {
	Code int
	Body string
}

func (e *StatusError) Error() string { return fmt.Sprintf("HTTP %d: %s", e.Code, e.Body) }

// ErrBackend is an answer that Vramless's gateway didn't get from the GPU: the
// score would be another model's.
var ErrBackend = errors.New("the answer didn't come from the GPU")

// ErrMalformed is an answer that doesn't follow the protocol.
var ErrMalformed = errors.New("malformed answer")

// ErrBroken is an answer that broke off: the stream stopped before its end, or
// the server reported its own failure in it. It says nothing about the model.
var ErrBroken = errors.New("the answer broke off")

// Complete sends the request and reads the whole answer.
func (c *Client) Complete(ctx context.Context, r Request) (Answer, error) {
	fields := map[string]any{"model": c.Model, "messages": r.Messages, "max_completion_tokens": r.MaxTokens}
	if len(r.Tools) > 0 {
		fields["tools"] = r.Tools
	}
	if r.ToolChoice != "" {
		fields["tool_choice"] = r.ToolChoice
	}
	if r.Temperature != nil {
		fields["temperature"] = *r.Temperature
	}
	if r.Stream {
		options := map[string]any{"include_usage": true}
		if r.CountPieces {
			options["continuous_usage_stats"] = true
		}
		fields["stream"], fields["stream_options"] = true, options
	}
	body, err := json.Marshal(fields)
	if err != nil {
		return Answer{}, fmt.Errorf("chat: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return Answer{}, fmt.Errorf("chat: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	if c.Key != "" {
		req.Header.Set("Authorization", "Bearer "+c.Key)
	}
	start := time.Now()
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return Answer{}, fmt.Errorf("chat: %w", err)
	}
	defer resp.Body.Close()
	if b := resp.Header.Get(headerBackend); fromAnother(b) {
		return Answer{}, fmt.Errorf("chat: %w: it came from %q", ErrBackend, b)
	}
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		return Answer{}, &StatusError{Code: resp.StatusCode, Body: strings.TrimSpace(string(b))}
	}
	var a Answer
	if r.Stream {
		a, err = readStream(resp.Body, start, time.Now)
	} else {
		a, err = readWhole(resp.Body)
	}
	if err != nil && ctx.Err() != nil {
		// The time ran out while the answer came: the build's, or the run's
		// (Retryable), not a broken answer.
		return a, fmt.Errorf("chat: the answer wasn't over in time: %w", ctx.Err())
	}
	// A gateway that sent its headers while it waited for the GPU names the
	// backend in a trailer, which is read at the end of the body. The gateway
	// ends the body right after [DONE]; a server that keeps it open is cut off.
	cut := time.AfterFunc(drainLimit, func() { _ = resp.Body.Close() })
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 16<<20)) // what is left is of no use; its error is the answer's
	cut.Stop()
	if b := resp.Trailer.Get(headerBackend); fromAnother(b) {
		return Answer{}, fmt.Errorf("chat: %w: it came from %q", ErrBackend, b)
	}
	return a, err
}

// drainLimit bounds the read of what follows an answer, for its trailers.
const drainLimit = 5 * time.Second

// headerBackend is Vramless's gateway naming the backend that answered
// (PLAN.md, Contracts: Gateway HTTP API), in a header or a trailer.
const headerBackend = "X-Vramless-Backend"

// fromAnother reports whether the gateway named a backend other than the GPU.
// none is the gateway's own error.
func fromAnother(backend string) bool {
	return backend != "" && backend != "gpu" && backend != "none"
}

type usage struct {
	Prompt     int `json:"prompt_tokens"`
	Completion int `json:"completion_tokens"`
}

func readWhole(r io.Reader) (Answer, error) {
	data, err := io.ReadAll(io.LimitReader(r, 16<<20))
	if err != nil {
		return Answer{}, fmt.Errorf("chat: %w: %w", ErrBroken, err)
	}
	var body struct {
		Choices []struct {
			Finish  string `json:"finish_reason"`
			Message struct {
				Content   string     `json:"content"`
				ToolCalls []ToolCall `json:"tool_calls"`
			} `json:"message"`
		} `json:"choices"`
		Usage usage `json:"usage"`
	}
	if err := json.Unmarshal(data, &body); err != nil {
		return Answer{}, fmt.Errorf("chat: %w: %w", ErrMalformed, err)
	}
	if len(body.Choices) != 1 {
		return Answer{}, fmt.Errorf("chat: %w: %d choices", ErrMalformed, len(body.Choices))
	}
	c := body.Choices[0]
	a := Answer{Text: c.Message.Content, Calls: c.Message.ToolCalls, Finish: c.Finish,
		PromptTokens: body.Usage.Prompt, OutputTokens: body.Usage.Completion}
	return a, a.check()
}

// readStream puts the pieces of a streamed answer together: a call's ID and
// name come once, its arguments in pieces, and its index says which call a
// piece belongs to. The request was sent at start.
func readStream(r io.Reader, start time.Time, now func() time.Time) (Answer, error) {
	var a Answer
	var first, last time.Time
	atFirst := 0 // tokens in the first piece, and before it
	var text strings.Builder
	args := map[int]*strings.Builder{}
	done := false
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64<<10), 4<<20)
	for sc.Scan() {
		data, ok := strings.CutPrefix(sc.Text(), "data:")
		if data = strings.TrimSpace(data); !ok || data == "" {
			continue
		}
		if data == "[DONE]" {
			done = true
			break
		}
		var chunk struct {
			Choices []struct {
				Finish string `json:"finish_reason"`
				Delta  struct {
					Content    string `json:"content"`
					Reasoning  string `json:"reasoning"` // vLLM's name; reasoning_content is llama.cpp's
					Reasoning2 string `json:"reasoning_content"`
					ToolCalls  []struct {
						Index    int      `json:"index"`
						ID       string   `json:"id"`
						Function Function `json:"function"`
					} `json:"tool_calls"`
				} `json:"delta"`
			} `json:"choices"`
			Usage *usage          `json:"usage"`
			Error json.RawMessage `json:"error"`
		}
		if err := json.Unmarshal([]byte(data), &chunk); err != nil {
			return a, fmt.Errorf("chat: %w: %w", ErrMalformed, err)
		}
		if len(chunk.Error) > 0 && string(chunk.Error) != "null" {
			kind := ErrMalformed
			if serverFailure(chunk.Error) {
				kind = ErrBroken
			}
			return a, fmt.Errorf("chat: %w: the stream ended in an error: %s", kind, chunk.Error)
		}
		if chunk.Usage != nil {
			a.PromptTokens, a.OutputTokens = chunk.Usage.Prompt, chunk.Usage.Completion
		}
		for _, c := range chunk.Choices {
			if d := c.Delta; d.Content != "" || d.Reasoning != "" || d.Reasoning2 != "" || len(d.ToolCalls) > 0 {
				last = now()
				if first.IsZero() {
					first, atFirst = last, max(1, a.OutputTokens)
				}
			}
			text.WriteString(c.Delta.Content)
			if c.Finish != "" {
				a.Finish = c.Finish
			}
			for _, tc := range c.Delta.ToolCalls {
				// A call starts right after the one before it.
				if tc.Index < 0 || tc.Index > len(a.Calls) {
					return a, fmt.Errorf("chat: %w: call %d came after %d calls", ErrMalformed, tc.Index, len(a.Calls))
				}
				if tc.Index == len(a.Calls) {
					a.Calls = append(a.Calls, ToolCall{Type: "function"})
					args[tc.Index] = &strings.Builder{}
				}
				call := &a.Calls[tc.Index]
				if tc.ID != "" {
					call.ID = tc.ID
				}
				call.Function.Name += tc.Function.Name
				_, _ = args[tc.Index].WriteString(tc.Function.Arguments) // a strings.Builder never fails
			}
		}
	}
	if err := sc.Err(); err != nil {
		return a, fmt.Errorf("chat: %w: %w", ErrBroken, err)
	}
	a.Text = text.String()
	for i := range a.Calls {
		a.Calls[i].Function.Arguments = args[i].String()
	}
	if !first.IsZero() {
		a.TTFT = first.Sub(start)
		if d := last.Sub(first).Seconds(); d > 0 {
			a.TokensPerS = float64(a.OutputTokens-atFirst) / d
		}
	}
	if !done {
		return a, fmt.Errorf("chat: %w: the stream stopped before its end", ErrBroken)
	}
	return a, a.check()
}

// check refuses calls that can't be answered: without an ID, the result can't
// name its call.
func (a Answer) check() error {
	for i, c := range a.Calls {
		if c.ID == "" || c.Function.Name == "" {
			return fmt.Errorf("chat: %w: call %d has no ID or no name", ErrMalformed, i)
		}
	}
	return nil
}

// serverFailure reports whether an error sent in a stream is the server's own
// failure: OpenAI's type for it, which Vramless's gateway sends when the GPU's
// answer breaks, or a code of 500 or more, as vLLM sends when its engine
// fails. vLLM's other errors in a stream are 400s, which can come from what the
// model wrote.
func serverFailure(raw json.RawMessage) bool {
	var e struct {
		Type string          `json:"type"`
		Code json.RawMessage `json:"code"`
	}
	if json.Unmarshal(raw, &e) != nil {
		return false
	}
	var code int
	return e.Type == "server_error" || (json.Unmarshal(e.Code, &code) == nil && code >= 500)
}

// Retryable reports whether err is the server's or the network's trouble,
// which another try may not meet: a status of 408, 429 or 5xx, an answer that
// broke off, or no answer at all. A refusal (another 4xx), a malformed answer,
// an answer from another backend and a timeout aren't: they are the build's,
// or the run's.
func Retryable(err error) bool {
	var status *StatusError
	var noAnswer *url.Error
	switch {
	case errors.As(err, &status):
		return status.Code == http.StatusRequestTimeout || status.Code == http.StatusTooManyRequests || status.Code >= 500
	case errors.Is(err, ErrBroken):
		return true
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled):
		return false
	}
	return errors.As(err, &noAnswer)
}

// Patience is how long a run waits for a server in trouble (Retryable) to
// come back: Waits[i] before try i+2.
type Patience struct {
	Waits []time.Duration
	// Waiting is told of each wait and what caused it; nil for nobody.
	Waiting func(err error, wait time.Duration)
}

// Do calls try until it works, fails in a way that isn't Retryable, or the
// waits run out, and returns its last error.
func (p Patience) Do(ctx context.Context, try func() error) error {
	for i := 0; ; i++ {
		err := try()
		if err == nil || !Retryable(err) || i >= len(p.Waits) {
			return err
		}
		if p.Waiting != nil {
			p.Waiting(err, p.Waits[i])
		}
		wait := time.NewTimer(p.Waits[i])
		select {
		case <-ctx.Done():
			wait.Stop()
			return fmt.Errorf("%w, while waiting after: %w", ctx.Err(), err)
		case <-wait.C:
		}
	}
}
