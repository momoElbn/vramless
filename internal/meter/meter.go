// Package meter records what the gateway serves and what the GPU costs
// (PLAN.md, Phase 4): one row per completion request, and one row per
// stretch of time an instance ran. It also turns those rows into a cost
// report for `vramless cost`.
//
// A Store is where the rows live. The SQLite store, at ~/.vramless/usage.db,
// is the solo-mode store; team mode adds a DynamoDB one behind the same
// interface.
package meter

import (
	"context"
	"os"
	"path/filepath"
	"time"
)

// BackendNone is the backend of a request that no backend answered: a
// refused model, an unready GPU with the error policy, a bad request.
const BackendNone = "none"

// Backend names in rows. They match the X-Vramless-Backend header.
const (
	BackendGPU        = "gpu"
	BackendBedrock    = "bedrock"
	BackendOpenRouter = "openrouter"
	BackendAPI        = "api" // the person's own OpenAI-compatible API
)

// Frontier reports whether backend is one of the frontier model's: Bedrock,
// OpenRouter or the person's own API.
func Frontier(backend string) bool {
	return backend == BackendBedrock || backend == BackendOpenRouter || backend == BackendAPI
}

// Request is one completion request, written when it ends.
type Request struct {
	// TS is when the gateway received the request.
	TS    time.Time
	Stack string
	// Model is the model the request asked for; empty when the body had
	// none.
	Model string
	// Backend is BackendGPU, a frontier backend (BackendBedrock,
	// BackendOpenRouter, BackendAPI) or BackendNone.
	Backend string
	// PromptTokens and CompletionTokens are what the backend reported. They
	// are zero when it reported none: a request that failed, or a stream
	// the client cut off before the backend's final usage event.
	PromptTokens     int
	CompletionTokens int
	// CacheReadTokens and CacheWriteTokens are the part of PromptTokens
	// that was read from or written to the backend's prompt cache, as the
	// backend reported them (prompt_tokens_details).
	CacheReadTokens  int
	CacheWriteTokens int
	// TTFT is the time from TS to the first generated token of a streamed
	// answer, or to the first byte of a non-streamed one. Zero when no
	// answer started.
	TTFT time.Duration
	// Duration is the time from TS to the end of the request.
	Duration time.Duration
	// Status is how the request ended, as an HTTP status: the status line
	// the client got, except that a stream that broke after it started is
	// 502 (or 503 when the wait for the GPU timed out) and a request the
	// client abandoned is 499.
	Status int
	// SessionID is the coding session the request belongs to.
	SessionID string
	// ColdWait is the time the request waited for the GPU.
	ColdWait time.Duration
	// FallbackReason says why Bedrock answered instead of the GPU: cold,
	// warming, draining, overload or gpu_failed; empty otherwise.
	FallbackReason string
	// FallbackRefused is why the frontier model refused the request (402
	// or 429), so that the GPU answered it after all: credits, key_limit,
	// busy, new_account, rate_limited or payment. Empty otherwise.
	FallbackRefused string
	// FrontierModel is the catalog name of the frontier model that answered:
	// the stack's fallback or one of its backups, such as glm-5. Empty when
	// the GPU answered, and in rows from before schema 4.
	FrontierModel string
}

// Uptime is one stretch of time an instance ran. The gateway writes them, and
// SyncUptime ends them.
type Uptime struct {
	Stack      string
	InstanceID string
	Type       string // the instance type, such as g7e.2xlarge
	AZ         string
	Start      time.Time
	// End is zero while the instance still runs.
	End time.Time
	// SpotPrice is the hourly price in USD the instance ran at; zero when
	// it isn't known.
	SpotPrice float64
}

// Filter selects rows. Zero fields select everything.
type Filter struct {
	// Stack limits rows to one stack.
	Stack string
	// Since and Until bound a request's TS to [Since, Until), and select
	// the uptime rows that overlap that span.
	Since, Until time.Time
}

// Store keeps usage rows. It is safe for concurrent use.
type Store interface {
	// Record adds a request row.
	Record(ctx context.Context, r Request) error
	// Requests returns the matching request rows, oldest first.
	Requests(ctx context.Context, f Filter) ([]Request, error)
	// AddUptime adds an uptime row.
	AddUptime(ctx context.Context, u Uptime) error
	// EndUptime sets the end of the stack's open row for the instance.
	EndUptime(ctx context.Context, stack, instanceID string, end time.Time) error
	// Uptimes returns the matching uptime rows, earliest start first.
	Uptimes(ctx context.Context, f Filter) ([]Uptime, error)
	Close() error
}

// DefaultPath returns ~/.vramless/usage.db.
func DefaultPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".vramless", "usage.db"), nil
}
