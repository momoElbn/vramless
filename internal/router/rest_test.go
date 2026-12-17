package router

import (
	"context"
	"net/http"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/momoElbn/vramless/internal/backend"
	"github.com/momoElbn/vramless/internal/backend/mock"
	"github.com/momoElbn/vramless/internal/config"
	"github.com/momoElbn/vramless/internal/wake"
)

// refusing answers every request with status, as OpenRouter does when the
// credits are gone (402) or it throttles (429).
type refusing struct {
	status     int
	retryAfter string
	calls      atomic.Int32
}

func (f *refusing) Chat(context.Context, *backend.Request) (backend.Stream, error) {
	f.calls.Add(1)
	return nil, &backend.HTTPError{StatusCode: f.status, RetryAfter: f.retryAfter, Body: []byte(`{"error":{"code":402}}`)}
}
func (f *refusing) Health(context.Context) error { return nil }

// clock is a settable now.
type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *clock) add(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

func TestRefusedFallbackRestsAndRequestsWaitForTheGPU(t *testing.T) {
	fb := &refusing{status: http.StatusPaymentRequired, retryAfter: "30"}
	states := wake.NewFake(wake.Cold)
	clk := &clock{t: time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)}
	r := newRouter(t, Config{GPU: mock.New(mock.Config{}), Fallback: fb, FallbackName: "openrouter", States: states,
		ColdPolicy: config.ColdFallback, now: clk.now,
		Classify: func(status int, _ []byte) string { return "credits" }})

	open := func() *Answer {
		t.Helper()
		done := make(chan *Answer, 1)
		go func() {
			ans, err := r.Open(t.Context(), chatReq(false), nil)
			if err != nil {
				t.Error(err)
			}
			done <- ans
		}()
		waitFor(t, func() bool { return states.Wakes() > 0 })
		time.Sleep(20 * time.Millisecond)
		states.Set(wake.Ready) // the GPU comes up; the waiting request goes to it
		ans := <-done
		_ = ans.Stream.Close()
		states.Set(wake.Cold)
		return ans
	}

	// The fallback refuses: the request waits for the GPU and says why.
	if ans := open(); ans.Backend != BackendGPU || ans.FallbackRefused != "credits" || ans.FallbackReason != "" {
		t.Fatalf("first: backend %s, refused %q, reason %q; want the GPU, refused credits", ans.Backend, ans.FallbackRefused, ans.FallbackReason)
	}
	// Within its Retry-After the fallback isn't asked again.
	clk.add(29 * time.Second)
	if ans := open(); ans.Backend != BackendGPU || ans.FallbackRefused != "credits" || fb.calls.Load() != 1 {
		t.Fatalf("resting: backend %s, refused %q, %d fallback calls; want the GPU without asking the fallback", ans.Backend, ans.FallbackRefused, fb.calls.Load())
	}
	// After it, the fallback is asked again.
	clk.add(2 * time.Second)
	open()
	if fb.calls.Load() != 2 {
		t.Fatalf("%d fallback calls after the rest, want 2", fb.calls.Load())
	}
}

func TestRefusedOverflowStaysOnTheGPU(t *testing.T) {
	fb := &refusing{status: http.StatusTooManyRequests}
	r := newRouter(t, Config{GPU: mock.New(mock.Config{}), Fallback: fb, FallbackName: "openrouter",
		States: wake.NewFake(wake.Ready), MaxConcurrency: 1})
	first, err := r.Open(t.Context(), chatReq(false), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Stream.Close()
	second, err := r.Open(t.Context(), chatReq(false), nil) // full: overflow → refused → GPU
	if err != nil {
		t.Fatal(err)
	}
	_ = second.Stream.Close()
	if second.Backend != BackendGPU || second.FallbackRefused != "rate_limited" {
		t.Fatalf("overflow: backend %s, refused %q; want the GPU, rate_limited", second.Backend, second.FallbackRefused)
	}
	third, err := r.Open(t.Context(), chatReq(false), nil) // resting: no overflow at all
	if err != nil {
		t.Fatal(err)
	}
	_ = third.Stream.Close()
	if third.Backend != BackendGPU || fb.calls.Load() != 1 {
		t.Fatalf("resting overflow: backend %s, %d fallback calls; want the GPU and one call", third.Backend, fb.calls.Load())
	}
}

func TestFallbackNameAndRetryAfter(t *testing.T) {
	r := newRouter(t, Config{GPU: mock.New(mock.Config{}), Fallback: mock.New(mock.Config{}), FallbackName: "api",
		States: wake.NewFake(wake.Cold), ColdPolicy: config.ColdFallback})
	ans, err := r.Open(t.Context(), chatReq(false), nil)
	if err != nil {
		t.Fatal(err)
	}
	_ = ans.Stream.Close()
	if ans.Backend != "api" {
		t.Errorf("backend %s, want api", ans.Backend)
	}
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	for h, want := range map[string]time.Duration{
		"": DefaultRest, "x": DefaultRest, "5": 5 * time.Second, "86400": maxRest,
		now.Add(90 * time.Second).Format(http.TimeFormat): 90 * time.Second,
	} {
		if got := retryAfter(h, now); got != want {
			t.Errorf("retryAfter(%q) = %v, want %v", h, got, want)
		}
	}
}

// noWaitSeen records whether the request's context said not to wait, and
// answers through a stream that names a frontier model, as the pool does.
type noWaitSeen struct {
	backend.Backend
	noWait atomic.Bool
}

type namedStream struct{ backend.Stream }

func (namedStream) FrontierModel() string { return "glm-5" }

func (f *noWaitSeen) Chat(ctx context.Context, req *backend.Request) (backend.Stream, error) {
	f.noWait.Store(backend.NoWait(ctx))
	st, err := f.Backend.Chat(ctx, req)
	if err != nil {
		return nil, err
	}
	return namedStream{st}, nil
}

func TestOverflowDoesntWaitForTheFrontierModel(t *testing.T) {
	fb := &noWaitSeen{Backend: mock.New(mock.Config{})}
	states := wake.NewFake(wake.Ready)
	r := newRouter(t, Config{GPU: mock.New(mock.Config{}), Fallback: fb, FallbackName: "bedrock", States: states,
		ColdPolicy: config.ColdFallback, MaxConcurrency: 1})
	first, err := r.Open(t.Context(), chatReq(false), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Stream.Close()
	second, err := r.Open(t.Context(), chatReq(false), nil) // the GPU is full
	if err != nil {
		t.Fatal(err)
	}
	_ = second.Stream.Close()
	if second.FallbackReason != ReasonOverload || !fb.noWait.Load() || second.FrontierModel != "glm-5" {
		t.Errorf("overflow: reason %q, no-wait %v, model %q; want overload, true, glm-5", second.FallbackReason, fb.noWait.Load(), second.FrontierModel)
	}

	// A cold GPU: the request may wait for the frontier model.
	states.Set(wake.Cold)
	third, err := r.Open(t.Context(), chatReq(false), nil)
	if err != nil {
		t.Fatal(err)
	}
	_ = third.Stream.Close()
	if third.FallbackReason != ReasonCold || fb.noWait.Load() {
		t.Errorf("cold: reason %q, no-wait %v; want cold, false", third.FallbackReason, fb.noWait.Load())
	}
}
