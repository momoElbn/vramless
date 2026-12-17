// Package backend defines what the gateway sends requests to: the Backend
// interface (PLAN.md, Contracts: Backend interface) and the types its
// implementations share. The implementations are in the subpackages mock,
// vllm and bedrock.
package backend

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
)

// Backend answers OpenAI-compatible completion requests.
type Backend interface {
	// Chat sends req and returns the answer as it arrives. It serves both
	// /chat/completions and /completions (Request.Path says which).
	// Cancelling ctx, for example because the client went away, stops the
	// upstream request.
	//
	// When the backend answers with an error status before sending any of
	// the answer, Chat returns a *HTTPError.
	Chat(ctx context.Context, req *Request) (Stream, error)

	// Health returns nil when the backend can take requests.
	Health(ctx context.Context) error
}

// Paths of the completion endpoints, relative to the OpenAI base URL (…/v1).
const (
	PathChatCompletions = "/chat/completions"
	PathCompletions     = "/completions"
)

// Request is one completion request, as the gateway forwards it.
type Request struct {
	Path   string // PathChatCompletions or PathCompletions
	Model  string // the body's "model"
	Stream bool   // the body's "stream"
	// Body is the client's JSON body. On streamed calls the gateway has set
	// stream_options.include_usage to true; nothing else is changed.
	Body []byte
}

// Stream is a backend's answer to one request, read in order.
type Stream interface {
	// ContentType is the answer's media type: "text/event-stream" for a
	// streamed answer, usually "application/json" otherwise.
	ContentType() string

	// Next returns the next part of the answer. For an event stream that is
	// one whole server-sent event, exactly as the backend sent it, including
	// the blank line that ends it. For any other body it is the next piece
	// of the body. Next returns io.EOF after the last part, and any other
	// error if the answer broke. An event stream that ends before
	// "data: [DONE]" is broken even if Next returns io.EOF.
	Next() ([]byte, error)

	// Close releases the stream. It is safe to call before the end.
	Close() error
}

// ErrNotImplemented is returned by backends that don't work yet.
var ErrNotImplemented = errors.New("not implemented")

// HTTPError is an error status from the backend, received before any of
// the answer.
type HTTPError struct {
	StatusCode int
	RetryAfter string // the Retry-After header, if the backend sent one
	Body       []byte // the error body as sent, possibly truncated
}

func (e *HTTPError) Error() string {
	msg := fmt.Sprintf("backend answered HTTP %d", e.StatusCode)
	if s := Snippet(e.Body, 200); s != "" {
		msg += ": " + s
	}
	return msg
}

// Snippet returns b as one line of text of at most limit bytes (plus an
// ellipsis), for error messages.
func Snippet(b []byte, limit int) string {
	s := strings.Join(strings.Fields(strings.ToValidUTF8(string(b), "\uFFFD")), " ")
	if len(s) <= limit {
		return s
	}
	cut := limit
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + "\u2026"
}

type noWaitKey struct{}

// WithNoWait marks a request that shouldn't wait for a busy frontier model:
// the router sets it when the GPU is up but full, since the GPU's queue is
// a better place for the request than a backoff.
func WithNoWait(ctx context.Context) context.Context {
	return context.WithValue(ctx, noWaitKey{}, true)
}

// NoWait reports whether ctx was marked by WithNoWait.
func NoWait(ctx context.Context) bool {
	v, _ := ctx.Value(noWaitKey{}).(bool)
	return v
}
