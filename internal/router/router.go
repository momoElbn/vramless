// Package router decides where each completion request goes (PLAN.md,
// Phase 3; steps ② to ⑯ of the flow view): to the GPU when it is ready, or
// else as the stack's cold policy says. It wakes the GPU once per cold
// period, sends overflow to the fallback, and retries a request on the
// fallback when the GPU fails before the first token. A request for the
// hybrid model (Phase 10B) goes to its frontier provider whatever the GPU
// does.
package router

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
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
	// DefaultRest is how long a fallback that refused a request without a
	// Retry-After rests (PLAN.md, Contracts: Backend state and routing).
	DefaultRest = 60 * time.Second
	// maxRest bounds a Retry-After, so that a provider's long one doesn't
	// turn the fallback off for the day.
	maxRest = 15 * time.Minute
)

// Backend names, for the X-Vramless-Backend header. The fallback's is its
// provider's: bedrock, openrouter or api (Config.FallbackName).
const (
	BackendGPU      = "gpu"
	BackendFallback = "bedrock" // the default FallbackName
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
	// GPU is the self-hosted backend. Required, except for a frontier-only
	// stack (Phase 10D): with GPU nil, Hybrid answers every request, nothing
	// is woken, and Models and States may be empty.
	GPU backend.Backend
	// Fallback takes requests the GPU can't. Nil means no fallback: the
	// fallback cold policy then answers like the error policy.
	Fallback backend.Backend
	// States reports and wakes the GPU. Required with a GPU.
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
	// FallbackName is the fallback's backend name: bedrock (the default),
	// openrouter or api.
	FallbackName string
	// Classify names why the fallback refused a request with 402 or 429,
	// from its status and error body; nil gives "payment" or
	// "rate_limited".
	Classify func(status int, body []byte) string
	// Hybrid answers the requests for the hybrid model (Phase 10B), and
	// only those: opencode's plan agent asks for it by name. Nil means
	// hybrid mode is off, and its names get ErrUnknownModel.
	Hybrid backend.Backend
	// HybridModels are the names the hybrid model is served under, such as
	// vramless/ergo. Required with Hybrid.
	HybridModels []string
	// HybridName is the hybrid backend's name: bedrock (the default),
	// openrouter or api.
	HybridName string
	// Explain says, in a sentence, what a cause Classify gave means and how
	// to fix it, for a hybrid request the provider refused. Nil means the
	// cause alone.
	Explain func(cause string) string
	// Logger gets wake and fallback events. Nil means slog.Default().
	Logger *slog.Logger
	// now is time.Now; tests replace it.
	now func() time.Time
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
	// FallbackRefused is set when the fallback would have answered but had
	// refused a request (402 or 429), just now or within its rest: the
	// cause Classify gave. The GPU answered instead, once ready.
	FallbackRefused string
	// FrontierModel is the frontier model that answered, when the fallback
	// or the hybrid backend is a pool of them (its stream says which); ""
	// otherwise.
	FrontierModel string
	// Hybrid is set when the request was for the hybrid model.
	Hybrid bool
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

// RefusedError is the hybrid model's provider refusing a request with 402
// or 429. It is answered with the provider's status and Retry-After, and a
// message that names the cause: a planning request is never moved to
// another model behind the user's back (PLAN.md, Contracts: Backend state
// and routing).
type RefusedError struct {
	// Cause is what Classify named, such as credits or rate_limited.
	Cause string
	// Msg says what happened and what fixes it.
	Msg string
	// HTTP is the provider's answer.
	HTTP *backend.HTTPError
}

func (e *RefusedError) Error() string { return e.Msg }
func (e *RefusedError) Unwrap() error { return e.HTTP }

// BrokenError is a backend answer that failed before its first part. It
// is answered with 502.
type BrokenError struct{ Err error }

func (e *BrokenError) Error() string { return "the backend failed before answering: " + e.Err.Error() }
func (e *BrokenError) Unwrap() error { return e.Err }

// Router routes requests. It is safe for concurrent use. Close stops it.
type Router struct {
	gpu, fallback backend.Backend
	fallbackName  string
	hybrid        backend.Backend
	hybridModels  []string
	hybridName    string
	explain       func(string) string
	classify      func(int, []byte) string
	now           func() time.Time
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
	// The fallback rests until restUntil after refusing a request, for
	// restCause.
	restUntil time.Time
	restCause string

	stopWatch func()
	watchDone chan struct{}
}

// New returns a Router and starts watching the GPU's state.
func New(cfg Config) (*Router, error) {
	if cfg.GPU == nil && cfg.Hybrid != nil && len(cfg.Models) == 0 {
		// Frontier only: the GPU's state is never read, and the router
		// holds one that never changes.
		cfg.States = wake.Static(wake.Cold)
	}
	switch {
	case cfg.GPU == nil && cfg.Hybrid == nil:
		return nil, errors.New("router: no GPU backend")
	case cfg.GPU == nil && len(cfg.Models) > 0:
		return nil, errors.New("router: model names for a GPU that isn't there")
	case cfg.States == nil:
		return nil, errors.New("router: no state source")
	case cfg.GPU != nil && len(cfg.Models) == 0:
		return nil, errors.New("router: no model names")
	case cfg.Hybrid != nil && len(cfg.HybridModels) == 0:
		return nil, errors.New("router: a hybrid backend without its model's names")
	}
	for _, m := range cfg.HybridModels {
		if slices.Contains(cfg.Models, m) {
			return nil, fmt.Errorf("router: %s names both the GPU's model and the hybrid model", m)
		}
	}
	switch cfg.ColdPolicy {
	case "":
		cfg.ColdPolicy = config.ColdWait
	case config.ColdWait, config.ColdError, config.ColdFallback:
	default:
		return nil, fmt.Errorf("router: unknown cold policy %q", cfg.ColdPolicy)
	}
	r := &Router{
		gpu:          cfg.GPU,
		fallback:     cfg.Fallback,
		fallbackName: cfg.FallbackName,
		hybrid:       cfg.Hybrid,
		hybridName:   cfg.HybridName,
		explain:      cfg.Explain,
		classify:     cfg.Classify,
		now:          cfg.now,
		states:       cfg.States,
		models:       slices.Clone(cfg.Models),
		policy:       cfg.ColdPolicy,
		waitTimeout:  orDefault(cfg.WaitTimeout, DefaultWaitTimeout),
		maxConc:      max(cfg.MaxConcurrency, 0),
		keepalive:    orDefault(cfg.Keepalive, DefaultKeepalive),
		retryAfter:   orDefault(cfg.RetryAfter, DefaultRetryAfter),
		log:          cfg.Logger,
		watchDone:    make(chan struct{}),
	}
	if r.log == nil {
		r.log = slog.Default()
	}
	if r.fallbackName == "" {
		r.fallbackName = BackendFallback
	}
	if r.hybridName == "" {
		r.hybridName = BackendFallback
	}
	if r.hybrid != nil {
		r.hybridModels = slices.Clone(cfg.HybridModels)
	}
	if r.classify == nil {
		r.classify = genericRefusal
	}
	if r.now == nil {
		r.now = time.Now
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
	if slices.Contains(r.hybridModels, req.Model) {
		return r.openHybrid(ctx, req)
	}
	if !slices.Contains(r.models, req.Model) {
		return nil, &UnknownModelError{Model: req.Model, Served: append(slices.Clone(r.models), r.hybridModels...)}
	}
	state := r.states.State()
	if state == wake.Ready {
		return r.openGPU(ctx, req, 0, "")
	}
	r.wakeIfCold(ctx)

	switch {
	case r.policy == config.ColdFallback && r.fallback != nil:
		if cause := r.resting(); cause != "" {
			return r.waitGPU(ctx, req, keepalive, cause)
		}
		a, err := r.openFallback(ctx, req, reason(state), 0)
		if cause := r.refused(ctx, err); cause != "" {
			return r.waitGPU(ctx, req, keepalive, cause)
		}
		return a, err
	case r.policy == config.ColdWait:
		return r.waitGPU(ctx, req, keepalive, "")
	default: // error, or fallback with no fallback backend
		return nil, r.unavailable(state, "")
	}
}

// openHybrid sends a request for the hybrid model to its provider. It never
// wakes the GPU, waits for it, takes one of its slots or moves to it: the
// provider's error is the answer, with its cause named when it refused.
func (r *Router) openHybrid(ctx context.Context, req *backend.Request) (*Answer, error) {
	first, st, err := open(ctx, r.hybrid, req)
	if err != nil {
		var he *backend.HTTPError
		if errors.As(err, &he) && (he.StatusCode == http.StatusPaymentRequired || he.StatusCode == http.StatusTooManyRequests) {
			cause := r.classify(he.StatusCode, he.Body)
			what := cause
			if r.explain != nil {
				what = r.explain(cause)
			}
			r.log.LogAttrs(ctx, slog.LevelWarn, "the hybrid model's provider refused a request",
				slog.String("backend", r.hybridName), slog.Int("status", he.StatusCode), slog.String("cause", cause))
			if r.gpu == nil {
				return nil, &RefusedError{Cause: cause, HTTP: he,
					Msg: fmt.Sprintf("the model %s didn't answer (HTTP %d): %s", req.Model, he.StatusCode, what)}
			}
			return nil, &RefusedError{Cause: cause, HTTP: he,
				Msg: fmt.Sprintf("the hybrid model %s didn't answer (HTTP %d): %s. The request wasn't sent to another model; switch to the build agent to use the GPU's", req.Model, he.StatusCode, what)}
		}
		return nil, err
	}
	a := &Answer{First: first, Stream: st, Backend: r.hybridName, Hybrid: true}
	if m, ok := st.(interface{ FrontierModel() string }); ok {
		a.FrontierModel = m.FrontierModel()
	}
	return a, nil
}

// waitGPU waits for the GPU, then sends it req. refusedCause is the
// fallback's refusal that sent the request here, if one did.
func (r *Router) waitGPU(ctx context.Context, req *backend.Request, keepalive func(), refusedCause string) (*Answer, error) {
	if !req.Stream {
		keepalive = nil
	}
	start := time.Now()
	err := r.waitReady(ctx, keepalive)
	waited := time.Since(start)
	if err != nil {
		return nil, err
	}
	return r.openGPU(ctx, req, waited, refusedCause)
}

// resting returns the cause the fallback is resting for, or "".
func (r *Router) resting() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.now().Before(r.restUntil) {
		return r.restCause
	}
	return ""
}

// refused reports why the fallback refused a request with err, and rests it
// until its Retry-After (DefaultRest without one); "" when err isn't a 402
// or 429.
func (r *Router) refused(ctx context.Context, err error) string {
	var he *backend.HTTPError
	if !errors.As(err, &he) || (he.StatusCode != http.StatusPaymentRequired && he.StatusCode != http.StatusTooManyRequests) {
		return ""
	}
	cause := r.classify(he.StatusCode, he.Body)
	rest := retryAfter(he.RetryAfter, r.now())
	r.mu.Lock()
	r.restUntil, r.restCause = r.now().Add(rest), cause
	r.mu.Unlock()
	r.log.LogAttrs(ctx, slog.LevelWarn, "the fallback refused a request; requests wait for the GPU meanwhile",
		slog.String("backend", r.fallbackName), slog.Int("status", he.StatusCode), slog.String("cause", cause), slog.Duration("rest", rest))
	return cause
}

// retryAfter reads a Retry-After header: seconds or an HTTP date, bounded
// by maxRest; DefaultRest when it is missing or unreadable.
func retryAfter(h string, now time.Time) time.Duration {
	h = strings.TrimSpace(h)
	if n, err := strconv.Atoi(h); err == nil && n > 0 {
		return min(time.Duration(n)*time.Second, maxRest)
	}
	if t, err := http.ParseTime(h); err == nil && t.After(now) {
		return min(t.Sub(now), maxRest)
	}
	return DefaultRest
}

// genericRefusal is the cause of a refusal when the provider has no
// classifier of its own.
func genericRefusal(status int, _ []byte) string {
	if status == http.StatusPaymentRequired {
		return "payment"
	}
	return "rate_limited"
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
func (r *Router) openGPU(ctx context.Context, req *backend.Request, waited time.Duration, refusedCause string) (*Answer, error) {
	if !r.acquire() {
		a, err := r.openFallback(ctx, req, ReasonOverload, waited)
		cause := r.refused(ctx, err)
		if cause == "" {
			return a, err
		}
		r.take() // the fallback refused the overflow: the GPU queues it
		refusedCause = cause
	}
	first, st, err := open(ctx, r.gpu, req)
	if err == nil {
		return &Answer{First: first, Stream: &released{Stream: st, release: r.release}, Backend: BackendGPU, ColdWait: waited, FallbackRefused: refusedCause}, nil
	}
	r.release()
	if ctx.Err() != nil || r.fallback == nil || !retryable(err) || r.resting() != "" {
		return nil, err
	}
	r.log.LogAttrs(ctx, slog.LevelWarn, "the GPU failed before the first token; retrying on the fallback",
		slog.String("error", describe(err)))
	a, ferr := r.openFallback(ctx, req, ReasonGPUFailed, waited)
	if r.refused(ctx, ferr) != "" {
		return nil, err // the GPU's own failure says more than the refusal
	}
	return a, ferr
}

func (r *Router) openFallback(ctx context.Context, req *backend.Request, why string, waited time.Duration) (*Answer, error) {
	if why == ReasonOverload {
		// The GPU is up: a busy frontier model shouldn't make the request
		// wait when the GPU's queue can take it.
		ctx = backend.WithNoWait(ctx)
	}
	first, st, err := open(ctx, r.fallback, req)
	if err != nil {
		return nil, err
	}
	a := &Answer{First: first, Stream: st, Backend: r.fallbackName, ColdWait: waited, FallbackReason: why}
	if m, ok := st.(interface{ FrontierModel() string }); ok {
		a.FrontierModel = m.FrontierModel()
	}
	return a, nil
}

// acquire takes a GPU slot. It fails when the GPU is full and there is a
// fallback, not resting, to take the overflow.
func (r *Router) acquire() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.fallback != nil && r.maxConc > 0 && r.inflight >= r.maxConc && !r.now().Before(r.restUntil) {
		return false
	}
	r.inflight++
	return true
}

// take takes a GPU slot whatever the limit: the server queues the request.
func (r *Router) take() {
	r.mu.Lock()
	r.inflight++
	r.mu.Unlock()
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
