package api

// One test per branch of the flow view (docs/architecture/3-flow-detailed.png),
// listed in docs/flow-tests.md. They run the whole gateway: key check,
// router, backends (mocks) and a fake GPU state.

import (
	"bufio"
	"context"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/momoElbn/vramless/internal/backend"
	"github.com/momoElbn/vramless/internal/backend/mock"
	"github.com/momoElbn/vramless/internal/config"
	"github.com/momoElbn/vramless/internal/router"
	"github.com/momoElbn/vramless/internal/wake"
)

const plainReq = `{"model":"vramless/test","messages":[{"role":"user","content":"hi"}]}`

// gpuTokens and fallbackTokens tell the two backends' answers apart.
var (
	gpuTokens      = []string{"from", " the", " GPU"}
	fallbackTokens = []string{"from", " the", " fallback"}
)

func gpuMock() *mock.Backend      { return mock.New(mock.Config{Tokens: gpuTokens}) }
func fallbackMock() *mock.Backend { return mock.New(mock.Config{Tokens: fallbackTokens}) }

// checkAnswer checks that r is a whole answer from the named backend.
func checkAnswer(t *testing.T, r reply, wantBackend string) {
	t.Helper()
	if r.status != http.StatusOK {
		t.Fatalf("status = %d, body %s", r.status, r.body)
	}
	if got := r.header.Get(HeaderBackend); got != wantBackend {
		t.Errorf("%s = %q, want %q", HeaderBackend, got, wantBackend)
	}
	word := "GPU"
	if wantBackend == router.BackendFallback {
		word = "fallback"
	}
	if !strings.Contains(r.body, word) {
		t.Errorf("body isn't the %s's answer: %s", wantBackend, r.body)
	}
	if strings.Contains(r.header.Get("Content-Type"), "event-stream") && !strings.HasSuffix(r.body, "data: [DONE]\n\n") {
		t.Errorf("stream doesn't end with [DONE]: %q", r.body)
	}
}

func coldWaitMs(t *testing.T, h http.Header) int64 {
	t.Helper()
	ms, err := strconv.ParseInt(h.Get(HeaderColdWait), 10, 64)
	if err != nil {
		t.Fatalf("%s = %q: %v", HeaderColdWait, h.Get(HeaderColdWait), err)
	}
	return ms
}

// eventually waits up to 5 s for cond.
func eventually(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting until %s", what)
		}
		time.Sleep(time.Millisecond)
	}
}

// ① A missing or wrong key gets 401 and reaches no backend.
func TestFlowAuth(t *testing.T) {
	gpu, fb := gpuMock(), fallbackMock()
	states := wake.NewFake(wake.Cold)
	gw, _ := newRoutedGateway(t, router.Config{GPU: gpu, Fallback: fb, States: states, ColdPolicy: config.ColdFallback})
	for _, tc := range []struct{ name, header, method, path string }{
		{"no key", "", http.MethodPost, "/v1/chat/completions"},
		{"wrong key", "Bearer nope", http.MethodPost, "/v1/chat/completions"},
		{"other scheme", "Basic " + testKey, http.MethodPost, "/v1/completions"},
		{"models needs the key too", "", http.MethodGet, "/v1/models"},
		{"unknown /v1 path too", "", http.MethodGet, "/v1/nope"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req, err := http.NewRequestWithContext(t.Context(), tc.method, gw.URL+tc.path, strings.NewReader(streamReq))
			if err != nil {
				t.Fatal(err)
			}
			if tc.header != "" {
				req.Header.Set("Authorization", tc.header)
			}
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			body, _ := io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			e := decodeError(t, reply{status: resp.StatusCode, header: resp.Header, body: string(body)}, http.StatusUnauthorized)
			if e.Type != "authentication_error" || *e.Code != codeInvalidKey {
				t.Errorf("error = %+v", e)
			}
			if resp.Header.Get("WWW-Authenticate") == "" {
				t.Error("no WWW-Authenticate header")
			}
		})
	}
	if len(gpu.Requests())+len(fb.Requests()) != 0 || states.Wakes() != 0 {
		t.Errorf("unauthenticated requests reached a backend (%d, %d) or woke the GPU (%d)",
			len(gpu.Requests()), len(fb.Requests()), states.Wakes())
	}
	// The right key gets through.
	checkAnswer(t, post(t, gw.URL+"/v1/chat/completions", streamReq), router.BackendFallback)
}

// ②→③→⑥ READY: the GPU answers, with no cold wait.
func TestFlowWarm(t *testing.T) {
	gpu, fb := gpuMock(), fallbackMock()
	states := wake.NewFake(wake.Ready)
	gw, _ := newRoutedGateway(t, router.Config{GPU: gpu, Fallback: fb, States: states, ColdPolicy: config.ColdFallback})
	for _, body := range []string{streamReq, plainReq} {
		r := post(t, gw.URL+"/v1/chat/completions", body)
		checkAnswer(t, r, router.BackendGPU)
		if ms := coldWaitMs(t, r.header); ms != 0 {
			t.Errorf("cold wait = %d ms on a warm GPU", ms)
		}
		if !validSessionID(r.header.Get(HeaderSession)) {
			t.Errorf("%s = %q", HeaderSession, r.header.Get(HeaderSession))
		}
	}
	if len(fb.Requests()) != 0 || states.Wakes() != 0 {
		t.Errorf("warm path used the fallback (%d) or woke the GPU (%d)", len(fb.Requests()), states.Wakes())
	}
}

// A model the stack doesn't serve gets 404 and reaches no backend.
func TestFlowUnknownModel(t *testing.T) {
	gpu := gpuMock()
	gw, _ := newRoutedGateway(t, router.Config{GPU: gpu, States: wake.NewFake(wake.Ready)})
	e := decodeError(t, post(t, gw.URL+"/v1/chat/completions", `{"model":"gpt-9"}`), http.StatusNotFound)
	if *e.Code != codeModelNotFound || !strings.Contains(e.Message, "vramless/test") {
		t.Errorf("error = %+v", e)
	}
	if len(gpu.Requests()) != 0 {
		t.Error("the request reached the GPU")
	}
}

// ⑦→⑪ COLD + wait: the request waits for READY, then the GPU answers. The
// wait shows in X-Vramless-Cold-Wait-Ms.
func TestFlowColdWait(t *testing.T) {
	gpu := gpuMock()
	states := wake.NewFake(wake.Cold)
	gw, rt := newRoutedGateway(t, router.Config{GPU: gpu, States: states, ColdPolicy: config.ColdWait})
	got := make(chan reply, 1)
	go func() { got <- post(t, gw.URL+"/v1/chat/completions", plainReq) }()
	eventually(t, "the request is queued", func() bool { return rt.Queued() == 1 })
	if states.State() != wake.Warming || states.Wakes() != 1 {
		t.Fatalf("state %v after %d wakes, want WARMING after 1", states.State(), states.Wakes())
	}
	time.Sleep(20 * time.Millisecond)
	if len(gpu.Requests()) != 0 {
		t.Fatal("the request reached the GPU before READY")
	}
	states.Set(wake.Ready)
	r := <-got
	checkAnswer(t, r, router.BackendGPU)
	if ms := coldWaitMs(t, r.header); ms < 20 {
		t.Errorf("cold wait = %d ms, want at least 20", ms)
	}
}

// ⑪ A waiting stream gets an SSE comment every keepalive interval. The
// status line went out with the first one, so the backend and the wait
// come as trailers.
func TestFlowColdWaitKeepalive(t *testing.T) {
	states := wake.NewFake(wake.Cold)
	gw, _ := newRoutedGateway(t, router.Config{GPU: gpuMock(), States: states, ColdPolicy: config.ColdWait, Keepalive: 10 * time.Millisecond})
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, gw.URL+"/v1/chat/completions", strings.NewReader(streamReq))
	if err != nil {
		t.Fatal(err)
	}
	authorize(req)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != backend.ContentTypeEventStream {
		t.Fatalf("status %d, Content-Type %q", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	br := bufio.NewReader(resp.Body)
	for range 2 {
		ev, err := readEvent(br)
		if err != nil || ev != ": waiting for the GPU\n\n" {
			t.Fatalf("event = %q, %v; want a keepalive comment", ev, err)
		}
	}
	states.Set(wake.Ready)
	rest, err := io.ReadAll(br)
	if err != nil {
		t.Fatal(err)
	}
	body := strings.TrimLeft(strings.ReplaceAll(string(rest), ": waiting for the GPU\n\n", ""), "\n")
	if !strings.Contains(body, "GPU") || !strings.HasSuffix(body, "data: [DONE]\n\n") {
		t.Errorf("answer = %q", body)
	}
	if got := resp.Trailer.Get(HeaderBackend); got != router.BackendGPU {
		t.Errorf("trailer %s = %q", HeaderBackend, got)
	}
	if ms := coldWaitMs(t, resp.Trailer); ms < 20 {
		t.Errorf("trailer cold wait = %d ms, want at least 20", ms)
	}
}

// ⑪ The wait ends after wait_timeout: 503 + Retry-After, or an error event
// on a stream whose status line already went out.
func TestFlowColdWaitTimeout(t *testing.T) {
	states := wake.NewFake(wake.Cold)
	gw, _ := newRoutedGateway(t, router.Config{GPU: gpuMock(), States: states, ColdPolicy: config.ColdWait,
		WaitTimeout: 50 * time.Millisecond, Keepalive: 10 * time.Millisecond, RetryAfter: 45 * time.Second})
	r := post(t, gw.URL+"/v1/chat/completions", plainReq)
	e := decodeError(t, r, http.StatusServiceUnavailable)
	if *e.Code != codeGPUUnavailable || !strings.Contains(e.Message, "wait_timeout") || r.header.Get("Retry-After") != "45" {
		t.Errorf("error = %+v, Retry-After %q", e, r.header.Get("Retry-After"))
	}

	r = post(t, gw.URL+"/v1/chat/completions", streamReq)
	if r.status != http.StatusOK || !strings.HasPrefix(r.body, ": waiting for the GPU\n\n") {
		t.Fatalf("status %d, body %q", r.status, r.body)
	}
	events := strings.SplitAfter(r.body, "\n\n")
	last := events[len(events)-2]
	if e := errorEvent(t, last); *e.Code != codeGPUUnavailable || strings.Contains(r.body, "[DONE]") {
		t.Errorf("last event %q", last)
	}
	if states.Wakes() != 1 {
		t.Errorf("wakes = %d, want 1 for the one cold period", states.Wakes())
	}
}

// Cold policy error: 503 + Retry-After at once, and the GPU is woken.
func TestFlowColdError(t *testing.T) {
	gpu := gpuMock()
	states := wake.NewFake(wake.Cold)
	gw, _ := newRoutedGateway(t, router.Config{GPU: gpu, Fallback: fallbackMock(), States: states, ColdPolicy: config.ColdError})
	r := post(t, gw.URL+"/v1/chat/completions", streamReq)
	e := decodeError(t, r, http.StatusServiceUnavailable)
	if *e.Code != codeGPUUnavailable || r.header.Get("Retry-After") != "30" {
		t.Errorf("error = %+v, Retry-After %q", e, r.header.Get("Retry-After"))
	}
	if states.Wakes() != 1 || len(gpu.Requests()) != 0 {
		t.Errorf("wakes = %d, GPU requests = %d; want 1 and 0", states.Wakes(), len(gpu.Requests()))
	}
}

// ⑩→⑫ Cold policy fallback: the fallback answers at once, and the GPU is
// woken so that later requests go to it once it is READY.
func TestFlowColdFallback(t *testing.T) {
	gpu, fb := gpuMock(), fallbackMock()
	states := wake.NewFake(wake.Cold)
	gw, _ := newRoutedGateway(t, router.Config{GPU: gpu, Fallback: fb, States: states, ColdPolicy: config.ColdFallback})
	for _, body := range []string{streamReq, plainReq} {
		r := post(t, gw.URL+"/v1/chat/completions", body)
		checkAnswer(t, r, router.BackendFallback)
		if ms := coldWaitMs(t, r.header); ms != 0 {
			t.Errorf("cold wait = %d ms on the fallback", ms)
		}
	}
	if states.Wakes() != 1 || len(gpu.Requests()) != 0 {
		t.Errorf("wakes = %d, GPU requests = %d; want 1 and 0", states.Wakes(), len(gpu.Requests()))
	}
	states.Set(wake.Ready)
	checkAnswer(t, post(t, gw.URL+"/v1/chat/completions", streamReq), router.BackendGPU)
}

// With no fallback backend, the fallback policy answers like error.
func TestFlowColdFallbackWithoutBackend(t *testing.T) {
	gw, _ := newRoutedGateway(t, router.Config{GPU: gpuMock(), States: wake.NewFake(wake.Cold), ColdPolicy: config.ColdFallback})
	decodeError(t, post(t, gw.URL+"/v1/chat/completions", streamReq), http.StatusServiceUnavailable)
}

// ⑮ DRAINING: new requests follow the cold policy, and the gateway doesn't
// wake anything (the Auto Scaling group replaces the instance).
func TestFlowDraining(t *testing.T) {
	for _, tc := range []struct {
		policy config.ColdPolicy
		status int
	}{
		{config.ColdFallback, http.StatusOK},
		{config.ColdError, http.StatusServiceUnavailable},
	} {
		t.Run(string(tc.policy), func(t *testing.T) {
			gpu := gpuMock()
			states := wake.NewFake(wake.Draining)
			gw, _ := newRoutedGateway(t, router.Config{GPU: gpu, Fallback: fallbackMock(), States: states, ColdPolicy: tc.policy})
			r := post(t, gw.URL+"/v1/chat/completions", streamReq)
			if tc.status == http.StatusOK {
				checkAnswer(t, r, router.BackendFallback)
			} else if e := decodeError(t, r, tc.status); !strings.Contains(e.Message, "reclaimed") {
				t.Errorf("message = %q", e.Message)
			}
			if states.Wakes() != 0 || len(gpu.Requests()) != 0 {
				t.Errorf("wakes = %d, GPU requests = %d; want 0 and 0", states.Wakes(), len(gpu.Requests()))
			}
		})
	}

	// With the wait policy, a request waits for the replacement.
	states := wake.NewFake(wake.Draining)
	gw, rt := newRoutedGateway(t, router.Config{GPU: gpuMock(), States: states, ColdPolicy: config.ColdWait})
	got := make(chan reply, 1)
	go func() { got <- post(t, gw.URL+"/v1/chat/completions", streamReq) }()
	eventually(t, "the request is queued", func() bool { return rt.Queued() == 1 })
	states.Set(wake.Ready)
	checkAnswer(t, <-got, router.BackendGPU)
}

// ⑯ no: a GPU stream that breaks before the first token is retried on the
// fallback, and the client never knows.
func TestFlowBreakBeforeFirstToken(t *testing.T) {
	for _, tc := range []struct {
		name string
		gpu  backend.Backend
	}{
		{"stream breaks", mock.New(mock.Config{Fail: true, FailAfter: 0})},
		{"agent draining", failing(&backend.HTTPError{StatusCode: 503, Body: []byte("draining")})},
		{"unreachable", failing(io.ErrUnexpectedEOF)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fb := fallbackMock()
			gw, rt := newRoutedGateway(t, router.Config{GPU: tc.gpu, Fallback: fb, States: wake.NewFake(wake.Ready), ColdPolicy: config.ColdFallback})
			for _, body := range []string{streamReq, plainReq} {
				checkAnswer(t, post(t, gw.URL+"/v1/chat/completions", body), router.BackendFallback)
			}
			if len(fb.Requests()) != 2 || rt.Inflight() != 0 {
				t.Errorf("fallback requests = %d, inflight = %d; want 2 and 0", len(fb.Requests()), rt.Inflight())
			}
		})
	}

	// A client error isn't retried: the fallback would refuse it too.
	fb := fallbackMock()
	gw, _ := newRoutedGateway(t, router.Config{GPU: failing(&backend.HTTPError{StatusCode: 400}), Fallback: fb,
		States: wake.NewFake(wake.Ready), ColdPolicy: config.ColdFallback})
	decodeError(t, post(t, gw.URL+"/v1/chat/completions", streamReq), http.StatusBadRequest)
	if len(fb.Requests()) != 0 {
		t.Error("a 400 was retried on the fallback")
	}
}

// ⑯ yes: a GPU stream that breaks after the first token ends with an
// error event and is closed; it is never retried.
func TestFlowBreakAfterFirstToken(t *testing.T) {
	fb := fallbackMock()
	gw, rt := newRoutedGateway(t, router.Config{GPU: mock.New(mock.Config{Tokens: gpuTokens, Fail: true, FailAfter: 1}),
		Fallback: fb, States: wake.NewFake(wake.Ready), ColdPolicy: config.ColdFallback})
	r := post(t, gw.URL+"/v1/chat/completions", streamReq)
	if r.status != http.StatusOK || r.header.Get(HeaderBackend) != router.BackendGPU {
		t.Fatalf("status %d, backend %q", r.status, r.header.Get(HeaderBackend))
	}
	events := strings.SplitAfter(r.body, "\n\n")
	if len(events) != 3 || !strings.Contains(events[0], "from") {
		t.Fatalf("events = %q, want a token and an error", events)
	}
	if e := errorEvent(t, events[1]); *e.Code != codeStreamBroken || strings.Contains(r.body, "[DONE]") {
		t.Errorf("events = %q", events)
	}
	if len(fb.Requests()) != 0 || rt.Inflight() != 0 {
		t.Errorf("fallback requests = %d, inflight = %d; want 0 and 0", len(fb.Requests()), rt.Inflight())
	}
}

// blocking is a GPU whose answers wait until release is closed.
type blocking struct {
	release chan struct{}
	inner   backend.Backend
}

func (b *blocking) Chat(ctx context.Context, req *backend.Request) (backend.Stream, error) {
	select {
	case <-b.release:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	return b.inner.Chat(ctx, req)
}

func (b *blocking) Health(context.Context) error { return nil }

// Overload: with max_concurrency requests in flight on the GPU, the next
// one goes to the fallback. Without a fallback the GPU takes it.
func TestFlowOverload(t *testing.T) {
	gpu := &blocking{release: make(chan struct{}), inner: gpuMock()}
	fb := fallbackMock()
	gw, rt := newRoutedGateway(t, router.Config{GPU: gpu, Fallback: fb, States: wake.NewFake(wake.Ready),
		ColdPolicy: config.ColdFallback, MaxConcurrency: 2})
	got := postAll(gw.URL, 2, streamReq)
	eventually(t, "two requests are on the GPU", func() bool { return rt.Inflight() == 2 })
	checkAnswer(t, post(t, gw.URL+"/v1/chat/completions", streamReq), router.BackendFallback)
	close(gpu.release)
	for _, r := range got() {
		checkAnswer(t, r, router.BackendGPU)
	}
	if rt.Inflight() != 0 {
		t.Errorf("inflight = %d after every answer", rt.Inflight())
	}
	checkAnswer(t, post(t, gw.URL+"/v1/chat/completions", streamReq), router.BackendGPU)

	// No fallback: no overflow.
	gpu2 := &blocking{release: make(chan struct{}), inner: gpuMock()}
	gw2, rt2 := newRoutedGateway(t, router.Config{GPU: gpu2, States: wake.NewFake(wake.Ready), MaxConcurrency: 1})
	got = postAll(gw2.URL, 2, streamReq)
	eventually(t, "both requests are on the GPU", func() bool { return rt2.Inflight() == 2 })
	close(gpu2.release)
	for _, r := range got() {
		checkAnswer(t, r, router.BackendGPU)
	}
}

// postAll posts n chat requests at once, alternating between bodies, and
// returns a function that waits for every reply. A failed request gets
// status 0.
func postAll(base string, n int, bodies ...string) func() []reply {
	var wg sync.WaitGroup
	replies := make([]reply, n)
	for i := range n {
		wg.Go(func() {
			req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, base+"/v1/chat/completions",
				strings.NewReader(bodies[i%len(bodies)]))
			if err != nil {
				return
			}
			authorize(req)
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				return
			}
			defer resp.Body.Close()
			b, _ := io.ReadAll(resp.Body)
			replies[i] = reply{status: resp.StatusCode, header: resp.Header, body: string(b)}
		})
	}
	return func() []reply { wg.Wait(); return replies }
}

// ⑦ N concurrent requests in one cold period make exactly one Wake, and
// all of them are answered once the GPU is READY. Run with -race.
func TestFlowOneWakeForConcurrentColdRequests(t *testing.T) {
	const n = 100
	gpu := gpuMock()
	states := wake.NewFake(wake.Cold)
	gw, rt := newRoutedGateway(t, router.Config{GPU: gpu, States: states, ColdPolicy: config.ColdWait, Keepalive: 5 * time.Millisecond})
	got := postAll(gw.URL, n, streamReq, plainReq)
	eventually(t, "every request is queued", func() bool { return rt.Queued() == n })
	time.Sleep(20 * time.Millisecond) // let keepalives run while queued
	states.Set(wake.Ready)
	for _, r := range got() {
		if r.status != http.StatusOK || !strings.Contains(r.body, "GPU") {
			t.Fatalf("status %d, body %q", r.status, r.body)
		}
	}
	if states.Wakes() != 1 || len(gpu.Requests()) != n {
		t.Errorf("wakes = %d, GPU requests = %d; want 1 and %d", states.Wakes(), len(gpu.Requests()), n)
	}

	// A new cold period wakes the GPU again, once.
	states.Set(wake.Cold)
	fallbackGW, _ := newRoutedGateway(t, router.Config{GPU: gpuMock(), Fallback: fallbackMock(), States: states, ColdPolicy: config.ColdFallback})
	for _, r := range postAll(fallbackGW.URL, 3, plainReq)() {
		checkAnswer(t, r, router.BackendFallback)
	}
	if states.Wakes() != 2 {
		t.Errorf("wakes = %d after a second cold period, want 2", states.Wakes())
	}
}

// The gateway's handover observer hears only an answer the fallback really
// gave. A refused fallback makes the request wait for the GPU, which is not
// a handover and must not trigger a notification.
func TestFallbackObserverCountsOnlyFallbackAnswers(t *testing.T) {
	var reasons []string
	observe := func(cfg *Config) { cfg.OnFallback = func(reason string) { reasons = append(reasons, reason) } }
	t.Run("fallback answered", func(t *testing.T) {
		reasons = nil
		gw, _ := newRoutedGateway(t, router.Config{
			GPU: gpuMock(), Fallback: fallbackMock(), States: wake.NewFake(wake.Cold),
			ColdPolicy: config.ColdFallback,
		}, observe)
		checkAnswer(t, post(t, gw.URL+"/v1/chat/completions", plainReq), router.BackendFallback)
		if len(reasons) != 1 || reasons[0] != router.ReasonCold {
			t.Fatalf("observed %v, want [%s]", reasons, router.ReasonCold)
		}
	})
	t.Run("GPU answered", func(t *testing.T) {
		reasons = nil
		newGateway(t, gpuMock(), observe)
		gw, _ := newRoutedGateway(t, router.Config{GPU: gpuMock(), States: wake.Static(wake.Ready)}, observe)
		checkAnswer(t, post(t, gw.URL+"/v1/chat/completions", plainReq), router.BackendGPU)
		if len(reasons) != 0 {
			t.Fatalf("observed %v", reasons)
		}
	})
	t.Run("fallback refused and the GPU answered", func(t *testing.T) {
		reasons = nil
		states := wake.NewFake(wake.Cold)
		refused := failing(&backend.HTTPError{StatusCode: http.StatusPaymentRequired, Body: []byte(`{"error":{"code":402}}`)})
		gw, rt := newRoutedGateway(t, router.Config{
			GPU: gpuMock(), Fallback: refused, States: states, ColdPolicy: config.ColdFallback,
		}, observe)
		done := make(chan reply, 1)
		go func() { done <- post(t, gw.URL+"/v1/chat/completions", plainReq) }()
		eventually(t, "the request to wait", func() bool { return rt.Queued() == 1 })
		states.Set(wake.Ready)
		checkAnswer(t, <-done, router.BackendGPU)
		if len(reasons) != 0 {
			t.Fatalf("observed %v", reasons)
		}
	})
}
