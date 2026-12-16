package bedrock

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	awshttp "github.com/aws/aws-sdk-go-v2/aws/transport/http"
	"github.com/aws/aws-sdk-go-v2/service/bedrockruntime"
	"github.com/aws/aws-sdk-go-v2/service/bedrockruntime/types"
	"github.com/aws/smithy-go"

	"github.com/momoElbn/vramless/internal/backend"
)

var ioEOF = io.EOF

// events is the part of the SDK's event stream the adapter reads;
// *bedrockruntime.ConverseStreamEventStream has it.
type events interface {
	Events() <-chan types.ConverseStreamOutput
	Close() error
	Err() error
}

var _ events = (*bedrockruntime.ConverseStreamEventStream)(nil)

// eventStream turns ConverseStream's events into OpenAI chat.completion.chunk
// server-sent events:
//
//   - messageStart: a chunk with the assistant role;
//   - a text delta: delta.content;
//   - a reasoning delta: delta.reasoning_content, which opencode shows as
//     thinking. Signatures and redacted reasoning are dropped: they can only
//     go back to the same model, and OpenAI messages have no place for them;
//   - a tool use's start and input deltas: delta.tool_calls, numbered from 0
//     in the order the tools start;
//   - messageStop: the finish_reason;
//   - metadata: the usage chunk (no choices), then data: [DONE].
type eventStream struct {
	src     events
	id      string
	model   string
	created int64
	queue   [][]byte
	tools   map[int32]int // Bedrock content block index -> OpenAI tool call index
	stopped bool          // messageStop arrived
	done    bool          // [DONE] queued
	err     error
}

func newEventStream(src events, model string) *eventStream {
	return &eventStream{src: src, id: completionID(), model: model, created: time.Now().Unix(), tools: map[int32]int{}}
}

func (s *eventStream) ContentType() string { return backend.ContentTypeEventStream }

func (s *eventStream) Next() ([]byte, error) {
	for len(s.queue) == 0 {
		if s.err != nil {
			return nil, s.err
		}
		if s.done {
			return nil, io.EOF
		}
		ev, ok := <-s.src.Events()
		if !ok {
			if err := s.src.Err(); err != nil {
				s.err = streamError(err)
				continue
			}
			if !s.stopped {
				s.err = errors.New("bedrock: the stream ended before the model stopped")
				continue
			}
			s.queue = append(s.queue, []byte("data: [DONE]\n\n")) // no metadata event: no usage
			s.done = true
			continue
		}
		if err := s.convert(ev); err != nil {
			s.err = err
		}
	}
	ev := s.queue[0]
	s.queue = s.queue[1:]
	return ev, nil
}

func (s *eventStream) Close() error { return s.src.Close() }

func (s *eventStream) convert(ev types.ConverseStreamOutput) error {
	switch e := ev.(type) {
	case *types.ConverseStreamOutputMemberMessageStart:
		s.chunk(map[string]any{"role": "assistant", "content": ""}, nil)
	case *types.ConverseStreamOutputMemberContentBlockStart:
		if tu, ok := e.Value.Start.(*types.ContentBlockStartMemberToolUse); ok {
			idx := len(s.tools)
			s.tools[deref(e.Value.ContentBlockIndex)] = idx
			s.chunk(map[string]any{"tool_calls": []any{map[string]any{
				"index": idx, "id": deref(tu.Value.ToolUseId), "type": "function",
				"function": map[string]any{"name": deref(tu.Value.Name), "arguments": ""},
			}}}, nil)
		}
	case *types.ConverseStreamOutputMemberContentBlockDelta:
		switch d := e.Value.Delta.(type) {
		case *types.ContentBlockDeltaMemberText:
			if d.Value != "" {
				s.chunk(map[string]any{"content": d.Value}, nil)
			}
		case *types.ContentBlockDeltaMemberReasoningContent:
			if t, ok := d.Value.(*types.ReasoningContentBlockDeltaMemberText); ok && t.Value != "" {
				s.chunk(map[string]any{"reasoning_content": t.Value}, nil)
			}
		case *types.ContentBlockDeltaMemberToolUse:
			idx, ok := s.tools[deref(e.Value.ContentBlockIndex)]
			if !ok {
				return errors.New("bedrock: tool input for a tool use that didn't start")
			}
			if in := deref(d.Value.Input); in != "" {
				s.chunk(map[string]any{"tool_calls": []any{map[string]any{
					"index": idx, "function": map[string]any{"arguments": in},
				}}}, nil)
			}
		}
	case *types.ConverseStreamOutputMemberMessageStop:
		s.stopped = true
		reason := finishReason(e.Value.StopReason)
		s.chunk(map[string]any{}, &reason)
	case *types.ConverseStreamOutputMemberMetadata:
		if !s.stopped {
			return errors.New("bedrock: usage arrived before the model stopped")
		}
		s.event(map[string]any{
			"id": s.id, "object": "chat.completion.chunk", "created": s.created, "model": s.model,
			"choices": []any{}, "usage": usage(e.Value.Usage),
		})
		s.queue = append(s.queue, []byte("data: [DONE]\n\n"))
		s.done = true
	}
	return nil
}

func (s *eventStream) chunk(delta map[string]any, finish *string) {
	choice := map[string]any{"index": 0, "delta": delta, "finish_reason": nil}
	if finish != nil {
		choice["finish_reason"] = *finish
	}
	s.event(map[string]any{"id": s.id, "object": "chat.completion.chunk", "created": s.created, "model": s.model, "choices": []any{choice}})
}

func (s *eventStream) event(v any) {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err) // maps of strings, numbers and slices always marshal
	}
	s.queue = append(s.queue, append(append([]byte("data: "), b...), "\n\n"...))
}

// completion turns a Converse answer into an OpenAI chat.completion body.
func completion(out *bedrockruntime.ConverseOutput, model string) ([]byte, error) {
	msg, ok := out.Output.(*types.ConverseOutputMemberMessage)
	if !ok {
		return nil, fmt.Errorf("an answer without a message (%T)", out.Output)
	}
	var text, reasoning strings.Builder
	var calls []any
	for _, block := range msg.Value.Content {
		switch c := block.(type) {
		case *types.ContentBlockMemberText:
			text.WriteString(c.Value)
		case *types.ContentBlockMemberReasoningContent:
			if r, ok := c.Value.(*types.ReasoningContentBlockMemberReasoningText); ok {
				reasoning.WriteString(deref(r.Value.Text))
			}
		case *types.ContentBlockMemberToolUse:
			args := []byte("{}")
			if c.Value.Input != nil {
				b, err := c.Value.Input.MarshalSmithyDocument()
				if err != nil {
					return nil, fmt.Errorf("tool %s's input: %w", deref(c.Value.Name), err)
				}
				args = b
			}
			calls = append(calls, map[string]any{
				"id": deref(c.Value.ToolUseId), "type": "function",
				"function": map[string]any{"name": deref(c.Value.Name), "arguments": string(args)},
			})
		}
	}
	message := map[string]any{"role": "assistant", "content": text.String()}
	if reasoning.Len() > 0 {
		message["reasoning_content"] = reasoning.String()
	}
	if len(calls) > 0 {
		message["tool_calls"] = calls
	}
	return json.Marshal(map[string]any{
		"id": completionID(), "object": "chat.completion", "created": time.Now().Unix(), "model": model,
		"choices": []any{map[string]any{"index": 0, "message": message, "finish_reason": finishReason(out.StopReason)}},
		"usage":   usage(out.Usage),
	})
}

// usage is OpenAI's usage object for Bedrock's token counts. Bedrock counts
// cache reads and writes apart from inputTokens; OpenAI's prompt_tokens
// includes the cached ones, and prompt_tokens_details.cached_tokens says how
// many were read from the cache. cache_write_tokens is Vramless's own field
// for the tokens written to it, which are billed at their own price.
func usage(u *types.TokenUsage) map[string]any {
	if u == nil {
		return map[string]any{"prompt_tokens": 0, "completion_tokens": 0, "total_tokens": 0}
	}
	in, out := int(deref(u.InputTokens)), int(deref(u.OutputTokens))
	read, write := int(deref(u.CacheReadInputTokens)), int(deref(u.CacheWriteInputTokens))
	prompt := in + read + write
	return map[string]any{
		"prompt_tokens": prompt, "completion_tokens": out, "total_tokens": prompt + out,
		"prompt_tokens_details": map[string]any{"cached_tokens": read, "cache_write_tokens": write},
	}
}

func finishReason(r types.StopReason) string {
	switch r {
	case types.StopReasonToolUse:
		return "tool_calls"
	case types.StopReasonMaxTokens, types.StopReasonModelContextWindowExceeded:
		return "length"
	case types.StopReasonContentFiltered, types.StopReasonGuardrailIntervened:
		return "content_filter"
	default: // end_turn, stop_sequence
		return "stop"
	}
}

// apiError turns a Bedrock error before any answer into a
// *backend.HTTPError with an OpenAI error body, keeping Bedrock's status:
// 400 for a validation error, 403 for access denied (which the gateway
// answers with 502), 429 for throttling and quotas, 5xx for the service's
// own failures. An error without a status (a network failure) is returned
// as it is.
func apiError(err error) error {
	var re *awshttp.ResponseError
	if !errors.As(err, &re) {
		return fmt.Errorf("bedrock: %w", err)
	}
	code, msg := "bedrock_error", err.Error()
	var ae smithy.APIError
	if errors.As(err, &ae) {
		code, msg = ae.ErrorCode(), ae.ErrorMessage()
	}
	status := re.HTTPStatusCode()
	he := &backend.HTTPError{StatusCode: status, Body: openAIError("Bedrock: "+msg, errorType(status), code)}
	if re.Response != nil {
		he.RetryAfter = re.Response.Header.Get("Retry-After")
	}
	return he
}

// streamError is an error the stream sent after the answer started, such
// as a throttlingException or modelStreamErrorException.
func streamError(err error) error {
	return fmt.Errorf("bedrock: the stream broke: %w", err)
}

func errorType(status int) string {
	switch {
	case status == 429:
		return "rate_limit_error"
	case status == 401 || status == 403:
		return "authentication_error"
	case status >= 500:
		return "server_error"
	default:
		return "invalid_request_error"
	}
}

func openAIError(msg, typ, code string) []byte {
	b, _ := json.Marshal(map[string]any{"error": map[string]any{"message": msg, "type": typ, "code": code}})
	return b
}

func completionID() string {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	return "chatcmpl-" + hex.EncodeToString(b)
}

func deref[T any](p *T) T {
	var zero T
	if p == nil {
		return zero
	}
	return *p
}
