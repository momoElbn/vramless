// Package router decides where each completion request goes (PLAN.md,
// Phase 3; steps ② to ⑯ of the flow view): to the GPU when it is ready, or
// else as the stack's cold policy says. It wakes the GPU once per cold
// period, sends overflow to the fallback, and retries a request on the
// fallback when the GPU fails before the first token.
package router

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/momoElbn/vramless/internal/backend"
	"github.com/momoElbn/vramless/internal/config"
	"github.com/momoElbn/vramless/internal/wake"
)

// Defaults for the zero values of Config.
const (
	DefaultWaitTimeout = 10 * time.Minute
	DefaultKeepalive   = 15 * time.Second
	// DefaultRetryAfter is the Retry-After of a 503 for a GPU that isn't
	// ready.
	DefaultRetryAfter = 30 * time.Second
	// wakeTimeout bounds the wake call, which outlives the request that
	// made it.
	wakeTimeout = 30 * time.Second
)

// Backend names, for the X-Vramless-Backend header.
const (
	BackendGPU      = "gpu"
	BackendFallback = "bedrock"
)

// Why a request went to the fallback.
const (
	ReasonCold      = "cold"       // the GPU was off
	ReasonWarming   = "warming"    // the GPU was starting
	ReasonDraining  = "draining"   // the GPU was being reclaimed
	ReasonOverload  = "overload"   // the GPU had max_concurrency requests in flight
	ReasonGPUFailed = "gpu_failed" // the GPU failed before the first token
)

// Config is what the router needs.
type Config struct {
	// GPU is the self-hosted backend. Required.
	GPU backend.Backend
	// Fallback takes requests the GPU can't. Nil means no fallback: the
	// fallback cold policy then answers like the error policy.
	Fallback backend.Backend
	// States reports and wakes the GPU. Required.
	States wake.StateSource
	// Models are the names the stack's model is served under (its
	// served_name and catalog ID). Other models get ErrUnknownModel.
	// Required.
	Models []string
	// ColdPolicy is what happens to a request while the GPU isn't ready.
	// Empty means config.ColdWait.
	ColdPolicy config.ColdPolicy
	// WaitTimeout bounds a request's wait for the GPU under the wait
	// policy. Zero means DefaultWaitTimeout.
	WaitTimeout time.Duration
	// MaxConcurrency is how many requests the GPU takes at once before the
	// rest overflow to the fallback. Zero means no limit. Without a
	// fallback the GPU takes every request.
	MaxConcurrency int
	// Keepalive is how often a waiting stream gets an SSE comment. Zero
	// means DefaultKeepalive.
	Keepalive time.Duration
	// RetryAfter goes with a 503 for a GPU that isn't ready. Zero means
	// DefaultRetryAfter.
	RetryAfter time.Duration
	// Logger gets wake and fallback events. Nil means slog.Default().
	Logger *slog.Logger
}

// Answer is a backend's answer, opened, with its first part read.
type Answer struct {
	// First is the answer's first part: a whole SSE event, or the first
	// piece of a body.
	First []byte
	// Stream has the rest of the answer. Close it.
	Stream backend.Stream
	// Backend is BackendGPU or BackendFallback.
	Backend string
	// ColdWait is how long the request waited for the GPU.
	ColdWait time.Duration
	// FallbackReason says why the fallback answered: one of the Reason
	// constants, or "" when the GPU did.
	FallbackReason string
}

// ErrUnknownModel is returned for a model the stack doesn't serve.
var ErrUnknownModel = errors.New("model not served")

// UnknownModelError names the model asked for and those served.
type UnknownModelError struct {
	Model  string
	Served []string
}

func (e *UnknownModelError) Error() string {
	return fmt.Sprintf("model %q is not served here; use %s", e.Model, strings.Join(e.Served, " or "))
}

func (e *UnknownModelError) Is(target error) bool { return target == ErrUnknownModel }

// UnavailableError means the GPU can't take the request and the cold
// policy sends it nowhere else. It is answered with 503.
type UnavailableError struct {
	State      wake.State
	Msg        string
	RetryAfter time.Duration
}

func (e *UnavailableError) Error() string { return e.Msg }

// BrokenError is a backend answer that failed before its first part. It
// is answered with 502.
type BrokenError struct{ Err error }

func (e *BrokenError) Error() string { return "the backend failed before answering: " + e.Err.Error() }
func (e *BrokenError) Unwrap() error { return e.Err }

// Router routes requests. It is safe for concurrent use. Close stops it.
type Router struct {
	gpu, fallback backend.Backend
	states        wake.StateSource
	models        []string
	policy        config.ColdPolicy
	waitTimeout   time.Duration
	maxConc       int
	keepalive     time.Duration
	retryAfter    time.Duration
	log           *slog.Logger

	mu       sync.Mutex
	woken    bool // Wake was called in this cold period
	inflight int  // requests on the GPU
	queued   int  // requests waiting for the GPU

	stopWatch func()
	watchDone chan struct{}
}

// New returns a Router and starts watching the GPU's state.
func New(cfg Config) (*Router, error) {
	switch {
	case cfg.GPU == nil:
		return nil, errors.New("router: no GPU backend")
	case cfg.States == nil:
		return nil, errors.New("router: no state source")
	case len(cfg.Models) == 0:
		return nil, errors.New("router: no model names")
	}
	switch cfg.ColdPolicy {
	case "":
		cfg.ColdPolicy = config.ColdWait
	case config.ColdWait, config.ColdError, config.ColdFallback:
	default:
		return nil, fmt.Errorf("router: unknown cold policy %q", cfg.ColdPolicy)
	}
	r := &Router{
		gpu:         cfg.GPU,
		fallback:    cfg.Fallback,
		states:      cfg.States,
		models:      slices.Clone(cfg.Models),
		policy:      cfg.ColdPolicy,
		waitTimeout: orDefault(cfg.WaitTimeout, DefaultWaitTimeout),
		maxConc:     max(cfg.MaxConcurrency, 0),
		keepalive:   orDefault(cfg.Keepalive, DefaultKeepalive),
		retryAfter:  orDefault(cfg.RetryAfter, DefaultRetryAfter),
		log:         cfg.Logger,
		watchDone:   make(chan struct{}),
	}
	if r.log == nil {
		r.log = slog.Default()
	}
	ch, stop := r.states.Subscribe()
	r.stopWatch = stop
	go r.watch(ch)
	return r, nil
}

func orDefault(d, def time.Duration) time.Duration {
	if d <= 0 {
		return def
	}
	return d
}

// Close stops watching the GPU's state. Requests in flight carry on.
func (r *Router) Close() {
	r.mu.Lock()
	stop := r.stopWatch
	r.stopWatch = nil
	r.mu.Unlock()
	if stop != nil {
		stop()
		close(r.watchDone)
	}
}

// watch ends the cold period whenever the GPU leaves COLD, so that the
// next time it is cold it is woken again.
func (r *Router) watch(ch <-chan wake.State) {
	for {
		select {
		case <-r.watchDone:
			return
		case s := <-ch:
			if s != wake.Cold {
				r.mu.Lock()
				r.woken = false
				r.mu.Unlock()
			}
		}
	}
}

// Inflight returns the number of requests on the GPU.
func (r *Router) Inflight() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.inflight
}

// Queued returns the number of requests waiting for the GPU.
func (r *Router) Queued() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.queued
}

// Open sends req to the backend the GPU's state and the cold policy pick,
// and returns the answer once its first part has arrived.
//
// keepalive is called every Config.Keepalive while a streamed request
// waits for the GPU; it may be nil. Once it has been called, the request
// can still fail, so the caller must be ready to report the error in the
// stream.
//
// Open returns ErrUnknownModel (as *UnknownModelError), *UnavailableError,
// *BrokenError, a backend's error (such as *backend.HTTPError), or the
// context's error.
func (r *Router) Open(ctx context.Context, req *backend.Request, keepalive func()) (*Answer, error) {
	if !slices.Contains(r.models, req.Model) {
		return nil, &UnknownModelError{Model: req.Model, Served: r.models}
	}
	state := r.states.State()
	if state == wake.Ready {
		return r.openGPU(ctx, req, 0)
	}
	r.wakeIfCold(ctx)

	switch {
	case r.policy == config.ColdFallback && r.fallback != nil:
		return r.openFallback(ctx, req, reason(state), 0)
	case r.policy == config.ColdWait:
		if !req.Stream {
			keepalive = nil
		}
		start := time.Now()
		err := r.waitReady(ctx, keepalive)
		waited := time.Since(start)
		if err != nil {
			return nil, err
		}
		return r.openGPU(ctx, req, waited)
	default: // error, or fallback with no fallback backend
		return nil, r.unavailable(state, "")
	}
}

func reason(s wake.State) string {
	switch s {
	case wake.Warming:
		return ReasonWarming
	case wake.Draining:
		return ReasonDraining
	default:
		return ReasonCold
	}
}

func (r *Router) unavailable(s wake.State, suffix string) *UnavailableError {
	var msg string
	switch s {
	case wake.Draining:
		msg = "the GPU is being reclaimed and a replacement is starting"
	case wake.Warming:
		msg = "the GPU is starting"
	default:
		msg = "the GPU is off; it is being started"
	}
	if suffix != "" {
		msg += "; " + suffix
	}
	secs := int((r.retryAfter + time.Second - 1) / time.Second)
	return &UnavailableError{State: s, Msg: fmt.Sprintf("%s: retry in %ds", msg, secs), RetryAfter: r.retryAfter}
}

// wakeIfCold wakes the GPU if it is cold and nobody has woken it in this
// cold period.
func (r *Router) wakeIfCold(ctx context.Context) {
	r.mu.Lock()
	if r.woken || r.states.State() != wake.Cold {
		r.mu.Unlock()
		return
	}
	r.woken = true
	r.mu.Unlock()

	// The wake outlives the request: other requests are counting on it.
	wctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), wakeTimeout)
	defer cancel()
	if err := r.states.Wake(wctx); err != nil {
		r.log.LogAttrs(ctx, slog.LevelError, "wake the GPU", slog.String("error", err.Error()))
		r.mu.Lock()
		r.woken = false // the next request tries again
		r.mu.Unlock()
		return
	}
	r.log.LogAttrs(ctx, slog.LevelInfo, "waking the GPU")
}

// waitReady waits until the GPU is ready, the wait times out, or ctx ends.
// It wakes the GPU again if it goes back to COLD.
func (r *Router) waitReady(ctx context.Context, keepalive func()) error {
	ch, stop := r.states.Subscribe() // before reading the state: no change is missed
	defer stop()
	r.mu.Lock()
	r.queued++
	r.mu.Unlock()
	defer func() {
		r.mu.Lock()
		r.queued--
		r.mu.Unlock()
	}()

	timeout := time.NewTimer(r.waitTimeout)
	defer timeout.Stop()
	var tick <-chan time.Time
	if keepalive != nil {
		t := time.NewTicker(r.keepalive)
		defer t.Stop()
		tick = t.C
	}
	for {
		s := r.states.State()
		if s == wake.Ready {
			return nil
		}
		if s == wake.Cold {
			r.wakeIfCold(ctx)
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("wait for the GPU: %w", ctx.Err())
		case <-timeout.C:
			return r.unavailable(s, fmt.Sprintf("it was not ready within wait_timeout (%s)", r.waitTimeout))
		case <-tick:
			keepalive()
		case <-ch:
		}
	}
}

// openGPU sends req to the GPU, or to the fallback when the GPU is full or
// fails before the first token.
func (r *Router) openGPU(ctx context.Context, req *backend.Request, waited time.Duration) (*Answer, error) {
	if !r.acquire() {
		return r.openFallback(ctx, req, ReasonOverload, waited)
	}
	first, st, err := open(ctx, r.gpu, req)
	if err == nil {
		return &Answer{First: first, Stream: &released{Stream: st, release: r.release}, Backend: BackendGPU, ColdWait: waited}, nil
	}
	r.release()
	if ctx.Err() != nil || r.fallback == nil || !retryable(err) {
		return nil, err
	}
	r.log.LogAttrs(ctx, slog.LevelWarn, "the GPU failed before the first token; retrying on the fallback",
		slog.String("error", describe(err)))
	return r.openFallback(ctx, req, ReasonGPUFailed, waited)
}

func (r *Router) openFallback(ctx context.Context, req *backend.Request, why string, waited time.Duration) (*Answer, error) {
	first, st, err := open(ctx, r.fallback, req)
	if err != nil {
		return nil, err
	}
	return &Answer{First: first, Stream: st, Backend: BackendFallback, ColdWait: waited, FallbackReason: why}, nil
}

// acquire takes a GPU slot. It fails when the GPU is full and there is a
// fallback to take the overflow.
func (r *Router) acquire() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.fallback != nil && r.maxConc > 0 && r.inflight >= r.maxConc {
		return false
	}
	r.inflight++
	return true
}

func (r *Router) release() {
	r.mu.Lock()
	r.inflight--
	r.mu.Unlock()
}

// open sends req to b and reads the first part of the answer.
func open(ctx context.Context, b backend.Backend, req *backend.Request) ([]byte, backend.Stream, error) {
	st, err := b.Chat(ctx, req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, nil, fmt.Errorf("backend: %w", ctx.Err())
		}
		return nil, nil, err
	}
	first, err := st.Next()
	if err != nil {
		_ = st.Close() // the answer is abandoned
		if ctx.Err() != nil {
			return nil, nil, fmt.Errorf("backend: %w", ctx.Err())
		}
		if errors.Is(err, io.EOF) {
			err = errors.New("empty answer")
		}
		return nil, nil, &BrokenError{Err: err}
	}
	return first, st, nil
}

// retryable reports whether a GPU failure before the first token is worth
// sending to the fallback: the GPU broke, was unreachable, or was busy. A
// 4xx other than 429 is the request's fault, or the gateway's key's, and
// would fail on the fallback too or hide a setup error.
func retryable(err error) bool {
	if errors.Is(err, backend.ErrNotImplemented) {
		return false
	}
	var he *backend.HTTPError
	if errors.As(err, &he) {
		return he.StatusCode >= 500 || he.StatusCode == http.StatusTooManyRequests
	}
	return true
}

// describe is err for the log, without a backend's error body, which can
// quote the prompt.
func describe(err error) string {
	var he *backend.HTTPError
	if errors.As(err, &he) {
		return fmt.Sprintf("backend answered HTTP %d", he.StatusCode)
	}
	return err.Error()
}

// released frees a GPU slot when the answer is closed.
type released struct {
	backend.Stream
	once    sync.Once
	release func()
}

func (s *released) Close() error {
	s.once.Do(s.release)
	return s.Stream.Close()
}
