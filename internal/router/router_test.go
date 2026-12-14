package router

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/momoElbn/vramless/internal/backend"
	"github.com/momoElbn/vramless/internal/backend/mock"
	"github.com/momoElbn/vramless/internal/config"
	"github.com/momoElbn/vramless/internal/wake"
)

// The end-to-end tests of each flow branch are in internal/api
// (flow_test.go). These cover the router on its own.

func newRouter(t *testing.T, cfg Config) *Router {
	t.Helper()
	if cfg.Models == nil {
		cfg.Models = []string{"vramless/m", "m"}
	}
	cfg.Logger = slog.New(slog.DiscardHandler)
	r, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(r.Close)
	return r
}

func chatReq(stream bool) *backend.Request {
	return &backend.Request{Path: backend.PathChatCompletions, Model: "m", Stream: stream, Body: []byte(`{"model":"m"}`)}
}

func TestNewChecksConfig(t *testing.T) {
	gpu, states := mock.New(mock.Config{}), wake.NewFake(wake.Ready)
	for name, cfg := range map[string]Config{
		"no GPU":         {States: states, Models: []string{"m"}},
		"no states":      {GPU: gpu, Models: []string{"m"}},
		"no models":      {GPU: gpu, States: states},
		"unknown policy": {GPU: gpu, States: states, Models: []string{"m"}, ColdPolicy: "maybe"},
	} {
		if _, err := New(cfg); err == nil {
			t.Errorf("%s: New succeeded", name)
		}
	}
	r := newRouter(t, Config{GPU: gpu, States: states})
	if r.policy != config.ColdWait || r.waitTimeout != DefaultWaitTimeout || r.keepalive != DefaultKeepalive || r.retryAfter != DefaultRetryAfter {
		t.Errorf("defaults not applied: %+v", r)
	}
	r.Close()
	r.Close() // twice is fine
}

func TestUnknownModel(t *testing.T) {
	r := newRouter(t, Config{GPU: mock.New(mock.Config{}), States: wake.NewFake(wake.Ready)})
	req := chatReq(false)
	req.Model = "other"
	_, err := r.Open(t.Context(), req, nil)
	var ume *UnknownModelError
	if !errors.Is(err, ErrUnknownModel) || !errors.As(err, &ume) || ume.Model != "other" {
		t.Fatalf("Open = %v", err)
	}
}

func TestAnswerReleasesSlot(t *testing.T) {
	r := newRouter(t, Config{GPU: mock.New(mock.Config{}), States: wake.NewFake(wake.Ready)})
	ans, err := r.Open(t.Context(), chatReq(true), nil)
	if err != nil {
		t.Fatal(err)
	}
	if ans.Backend != BackendGPU || ans.FallbackReason != "" || len(ans.First) == 0 || r.Inflight() != 1 {
		t.Fatalf("answer %+v, inflight %d", ans, r.Inflight())
	}
	_ = ans.Stream.Close()
	_ = ans.Stream.Close()
	if r.Inflight() != 0 {
		t.Errorf("inflight = %d after Close (twice)", r.Inflight())
	}
}

func TestFallbackReasons(t *testing.T) {
	for state, want := range map[wake.State]string{wake.Cold: ReasonCold, wake.Warming: ReasonWarming, wake.Draining: ReasonDraining} {
		r := newRouter(t, Config{GPU: mock.New(mock.Config{}), Fallback: mock.New(mock.Config{}),
			States: wake.NewFake(state), ColdPolicy: config.ColdFallback})
		ans, err := r.Open(t.Context(), chatReq(false), nil)
		if err != nil {
			t.Fatal(err)
		}
		_ = ans.Stream.Close()
		if ans.Backend != BackendFallback || ans.FallbackReason != want {
			t.Errorf("%v: backend %s, reason %q; want %q", state, ans.Backend, ans.FallbackReason, want)
		}
	}
}

func TestWarmingIsNotWokenAgain(t *testing.T) {
	states := wake.NewFake(wake.Warming)
	r := newRouter(t, Config{GPU: mock.New(mock.Config{}), States: states, ColdPolicy: config.ColdError})
	_, err := r.Open(t.Context(), chatReq(false), nil)
	var ue *UnavailableError
	if !errors.As(err, &ue) || ue.State != wake.Warming || states.Wakes() != 0 {
		t.Errorf("Open = %v, wakes %d", err, states.Wakes())
	}
}

func TestFailedWakeIsRetried(t *testing.T) {
	states := wake.NewFake(wake.Cold)
	states.WakeErr = errors.New("throttled")
	r := newRouter(t, Config{GPU: mock.New(mock.Config{}), States: states, ColdPolicy: config.ColdError})
	for range 2 {
		if _, err := r.Open(t.Context(), chatReq(false), nil); err == nil {
			t.Fatal("Open on a cold GPU succeeded")
		}
	}
	if states.Wakes() != 2 {
		t.Errorf("wakes = %d, want a retry after the failed one", states.Wakes())
	}
}

// A wait that the GPU leaves COLD for wakes it again when it falls back to
// COLD (for example, the instance failed to start).
func TestWaitWakesAgainAfterFallingBackToCold(t *testing.T) {
	states := wake.NewFake(wake.Cold)
	r := newRouter(t, Config{GPU: mock.New(mock.Config{}), States: states, ColdPolicy: config.ColdWait})
	done := make(chan error, 1)
	go func() {
		ans, err := r.Open(context.Background(), chatReq(false), nil)
		if err == nil {
			_ = ans.Stream.Close()
		}
		done <- err
	}()
	waitFor(t, func() bool { return states.Wakes() == 1 && r.Queued() == 1 })
	states.Set(wake.Cold)
	waitFor(t, func() bool { return states.Wakes() == 2 })
	states.Set(wake.Ready)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestWaitEndsWithClient(t *testing.T) {
	r := newRouter(t, Config{GPU: mock.New(mock.Config{}), States: wake.NewFake(wake.Cold), ColdPolicy: config.ColdWait})
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	if _, err := r.Open(ctx, chatReq(true), func() {}); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("Open = %v, want the context's error", err)
	}
	if r.Queued() != 0 {
		t.Errorf("queued = %d after the client left", r.Queued())
	}
}

func TestKeepaliveOnlyOnStreams(t *testing.T) {
	r := newRouter(t, Config{GPU: mock.New(mock.Config{}), States: wake.NewFake(wake.Cold), ColdPolicy: config.ColdWait,
		WaitTimeout: 30 * time.Millisecond, Keepalive: 5 * time.Millisecond})
	var mu sync.Mutex
	calls := 0
	ka := func() { mu.Lock(); calls++; mu.Unlock() }
	if _, err := r.Open(t.Context(), chatReq(false), ka); err == nil {
		t.Fatal("Open succeeded on a cold GPU")
	}
	if calls != 0 {
		t.Errorf("non-streamed wait got %d keepalives", calls)
	}
	if _, err := r.Open(t.Context(), chatReq(true), ka); err == nil {
		t.Fatal("Open succeeded on a cold GPU")
	}
	if calls == 0 {
		t.Error("streamed wait got no keepalive")
	}
}

func TestRetryable(t *testing.T) {
	for err, want := range map[error]bool{
		io.ErrUnexpectedEOF:                            true,
		&BrokenError{Err: errors.New("x")}:             true,
		&backend.HTTPError{StatusCode: 500}:            true,
		&backend.HTTPError{StatusCode: 503}:            true,
		&backend.HTTPError{StatusCode: 429}:            true,
		&backend.HTTPError{StatusCode: 400}:            false,
		&backend.HTTPError{StatusCode: 401}:            false,
		&backend.HTTPError{StatusCode: 404}:            false,
		fmt.Errorf("x: %w", backend.ErrNotImplemented): false,
	} {
		if got := retryable(err); got != want {
			t.Errorf("retryable(%v) = %v, want %v", err, got, want)
		}
	}
}

// The fallback's own failure is the request's error: there is no second
// retry.
func TestFallbackFailureIsReturned(t *testing.T) {
	r := newRouter(t, Config{GPU: mock.New(mock.Config{Fail: true}), Fallback: mock.New(mock.Config{Fail: true}),
		States: wake.NewFake(wake.Ready), ColdPolicy: config.ColdFallback})
	_, err := r.Open(t.Context(), chatReq(true), nil)
	var be *BrokenError
	if !errors.As(err, &be) || r.Inflight() != 0 {
		t.Errorf("Open = %v, inflight %d", err, r.Inflight())
	}
}

func TestEmptyAnswerIsBroken(t *testing.T) {
	r := newRouter(t, Config{GPU: emptyBackend{}, States: wake.NewFake(wake.Ready)})
	_, err := r.Open(t.Context(), chatReq(false), nil)
	var be *BrokenError
	if !errors.As(err, &be) || be.Error() != "the backend failed before answering: empty answer" {
		t.Errorf("Open = %v", err)
	}
}

type emptyBackend struct{}

func (emptyBackend) Chat(context.Context, *backend.Request) (backend.Stream, error) {
	return emptyStream{}, nil
}
func (emptyBackend) Health(context.Context) error { return nil }

type emptyStream struct{}

func (emptyStream) ContentType() string   { return "application/json" }
func (emptyStream) Next() ([]byte, error) { return nil, io.EOF }
func (emptyStream) Close() error          { return nil }

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal("timed out")
		}
		time.Sleep(time.Millisecond)
	}
}
