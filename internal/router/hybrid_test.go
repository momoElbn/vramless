package router

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/momoElbn/vramless/internal/backend"
	"github.com/momoElbn/vramless/internal/backend/mock"
	"github.com/momoElbn/vramless/internal/config"
	"github.com/momoElbn/vramless/internal/openrouter"
	"github.com/momoElbn/vramless/internal/wake"
)

const hybridModel = "vramless/ergo"

func hybridReq() *backend.Request {
	return &backend.Request{Path: backend.PathChatCompletions, Model: hybridModel, Stream: true, Body: []byte(`{"model":"vramless/ergo"}`)}
}

func TestHybridNeverTouchesTheGPU(t *testing.T) {
	for _, state := range []wake.State{wake.Cold, wake.Warming, wake.Ready, wake.Draining} {
		gpu, fallback, hybrid := mock.New(mock.Config{}), mock.New(mock.Config{}), mock.New(mock.Config{})
		states := wake.NewFake(state)
		r := newRouter(t, Config{GPU: gpu, Fallback: fallback, States: states, ColdPolicy: config.ColdFallback,
			Hybrid: hybrid, HybridModels: []string{hybridModel}, HybridName: "openrouter"})
		ans, err := r.Open(t.Context(), hybridReq(), nil)
		if err != nil {
			t.Fatalf("%v: %v", state, err)
		}
		if !ans.Hybrid || ans.Backend != "openrouter" || ans.FallbackReason != "" || ans.ColdWait != 0 {
			t.Errorf("%v: answer %+v", state, ans)
		}
		if r.Inflight() != 0 || r.Queued() != 0 {
			t.Errorf("%v: the hybrid request took a GPU slot (inflight %d, queued %d)", state, r.Inflight(), r.Queued())
		}
		_ = ans.Stream.Close()
		if states.Wakes() != 0 || len(gpu.Requests()) != 0 || len(fallback.Requests()) != 0 || len(hybrid.Requests()) != 1 {
			t.Errorf("%v: wakes %d, GPU %d, fallback %d, hybrid %d requests", state, states.Wakes(),
				len(gpu.Requests()), len(fallback.Requests()), len(hybrid.Requests()))
		}
	}
}

func TestHybridWithFullGPU(t *testing.T) {
	gpu, hybrid := mock.New(mock.Config{}), mock.New(mock.Config{})
	r := newRouter(t, Config{GPU: gpu, States: wake.NewFake(wake.Ready), MaxConcurrency: 1,
		Hybrid: hybrid, HybridModels: []string{hybridModel}})
	held, err := r.Open(t.Context(), chatReq(true), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer held.Stream.Close()
	ans, err := r.Open(t.Context(), hybridReq(), nil)
	if err != nil {
		t.Fatal(err)
	}
	_ = ans.Stream.Close()
	if ans.Backend != BackendFallback || r.Inflight() != 1 {
		t.Errorf("backend %s, inflight %d", ans.Backend, r.Inflight())
	}
}

func TestHybridRefusalIsAnsweredWithItsCause(t *testing.T) {
	for _, tc := range []struct {
		status    int
		body      string
		cause     string
		wantInMsg string
	}{
		{http.StatusPaymentRequired, `{"error":{"code":402,"message":"Insufficient credits","metadata":{"limit_source":"openrouter_credits"}}}`,
			openrouter.CauseCredits, "credits are used up"},
		{http.StatusTooManyRequests, `{"error":{"code":429,"message":"Rate limit reached: new accounts are limited"}}`,
			openrouter.CauseNewAccount, "new account"},
		{http.StatusTooManyRequests, `{"error":{"message":"slow down"}}`, openrouter.CauseRateLimited, "throttled"},
	} {
		gpu := mock.New(mock.Config{})
		states := wake.NewFake(wake.Ready)
		hybrid := failingBackend{&backend.HTTPError{StatusCode: tc.status, RetryAfter: "7", Body: []byte(tc.body)}}
		r := newRouter(t, Config{GPU: gpu, Fallback: mock.New(mock.Config{}), States: states, ColdPolicy: config.ColdFallback,
			Hybrid: hybrid, HybridModels: []string{hybridModel}, HybridName: "openrouter",
			Classify: openrouter.Refusal, Explain: explainCause})
		_, err := r.Open(t.Context(), hybridReq(), nil)
		var re *RefusedError
		if !errors.As(err, &re) {
			t.Fatalf("%d: Open = %v, want a RefusedError", tc.status, err)
		}
		var he *backend.HTTPError
		if re.Cause != tc.cause || !errors.As(err, &he) || he.StatusCode != tc.status || he.RetryAfter != "7" {
			t.Errorf("%d: cause %q, HTTP %+v", tc.status, re.Cause, he)
		}
		if !strings.Contains(re.Msg, tc.wantInMsg) || !strings.Contains(re.Msg, hybridModel) || !strings.Contains(re.Msg, "wasn't sent to another model") {
			t.Errorf("%d: message %q", tc.status, re.Msg)
		}
		if len(gpu.Requests()) != 0 || states.Wakes() != 0 {
			t.Errorf("%d: the refused request went to the GPU", tc.status)
		}
		// The GPU's model isn't held back by the hybrid's refusal: the
		// fallback doesn't rest.
		if cause := r.resting(); cause != "" {
			t.Errorf("%d: the fallback rests for %q", tc.status, cause)
		}
	}
}

func explainCause(cause string) string {
	what, fix := openrouter.CauseText(cause)
	return what + "; " + fix
}

func TestHybridOtherErrorsAreAnsweredAsTheyAre(t *testing.T) {
	gpu := mock.New(mock.Config{})
	want := &backend.HTTPError{StatusCode: http.StatusInternalServerError, Body: []byte(`{"error":{"message":"boom"}}`)}
	r := newRouter(t, Config{GPU: gpu, States: wake.NewFake(wake.Ready), Fallback: mock.New(mock.Config{}),
		Hybrid: failingBackend{want}, HybridModels: []string{hybridModel}})
	_, err := r.Open(t.Context(), hybridReq(), nil)
	var re *RefusedError
	if !errors.Is(err, want) || errors.As(err, &re) {
		t.Fatalf("Open = %v, want the provider's 500 as it is", err)
	}
	if len(gpu.Requests()) != 0 {
		t.Error("the failed hybrid request was retried on the GPU")
	}
}

func TestGPUModelUnchangedWithHybrid(t *testing.T) {
	gpu, fallback, hybrid := mock.New(mock.Config{}), mock.New(mock.Config{}), mock.New(mock.Config{})
	states := wake.NewFake(wake.Cold)
	r := newRouter(t, Config{GPU: gpu, Fallback: fallback, States: states, ColdPolicy: config.ColdFallback,
		Hybrid: hybrid, HybridModels: []string{hybridModel}})
	ans, err := r.Open(t.Context(), chatReq(false), nil)
	if err != nil {
		t.Fatal(err)
	}
	_ = ans.Stream.Close()
	if ans.Hybrid || ans.Backend != BackendFallback || ans.FallbackReason != ReasonCold || states.Wakes() != 1 || len(hybrid.Requests()) != 0 {
		t.Errorf("answer %+v, wakes %d, hybrid requests %d", ans, states.Wakes(), len(hybrid.Requests()))
	}
}

func TestHybridOffIsAnUnknownModel(t *testing.T) {
	r := newRouter(t, Config{GPU: mock.New(mock.Config{}), States: wake.NewFake(wake.Ready)})
	_, err := r.Open(t.Context(), hybridReq(), nil)
	if !errors.Is(err, ErrUnknownModel) {
		t.Fatalf("Open = %v, want ErrUnknownModel", err)
	}
	// Names given without a backend are not served either.
	r = newRouter(t, Config{GPU: mock.New(mock.Config{}), States: wake.NewFake(wake.Ready), HybridModels: []string{hybridModel}})
	if _, err := r.Open(t.Context(), hybridReq(), nil); !errors.Is(err, ErrUnknownModel) {
		t.Fatalf("Open without a hybrid backend = %v, want ErrUnknownModel", err)
	}
}

func TestNewChecksHybrid(t *testing.T) {
	gpu, states := mock.New(mock.Config{}), wake.NewFake(wake.Ready)
	for name, cfg := range map[string]Config{
		"no names":    {GPU: gpu, States: states, Models: []string{"m"}, Hybrid: gpu},
		"shared name": {GPU: gpu, States: states, Models: []string{"m"}, Hybrid: gpu, HybridModels: []string{"m"}},
	} {
		if _, err := New(cfg); err == nil {
			t.Errorf("%s: New succeeded", name)
		}
	}
}

type failingBackend struct{ err error }

func (f failingBackend) Chat(context.Context, *backend.Request) (backend.Stream, error) {
	return nil, f.err
}
func (failingBackend) Health(context.Context) error { return nil }

// A frontier-only stack (Phase 10D) has no GPU: the frontier model answers
// every request, nothing is woken, and a model it doesn't serve is unknown.
func TestFrontierOnlyNeverWakesAnything(t *testing.T) {
	frontier := mock.New(mock.Config{})
	r := newRouter(t, Config{Models: []string{}, Hybrid: frontier, HybridModels: []string{hybridModel}, HybridName: "bedrock"})
	for range 3 {
		ans, err := r.Open(t.Context(), hybridReq(), nil)
		if err != nil {
			t.Fatal(err)
		}
		if ans.Backend != "bedrock" || ans.FallbackReason != "" || ans.ColdWait != 0 {
			t.Errorf("answer %+v", ans)
		}
		_ = ans.Stream.Close()
	}
	if got := len(frontier.Requests()); got != 3 {
		t.Errorf("the frontier model got %d requests, want 3", got)
	}
	var unknown *UnknownModelError
	if _, err := r.Open(t.Context(), chatReq(false), nil); !errors.As(err, &unknown) || len(unknown.Served) != 1 || unknown.Served[0] != hybridModel {
		t.Errorf("a model it doesn't serve: %v", err)
	}
}

// The refusal of a frontier-only stack's model doesn't send the person to a
// GPU that isn't there.
func TestFrontierOnlyRefusalNamesItsCause(t *testing.T) {
	refused := failingBackend{&backend.HTTPError{StatusCode: http.StatusTooManyRequests, Body: []byte(`{"error":{"message":"slow down"}}`)}}
	r := newRouter(t, Config{Models: []string{}, Hybrid: refused, HybridModels: []string{hybridModel}})
	_, err := r.Open(t.Context(), hybridReq(), nil)
	var re *RefusedError
	if !errors.As(err, &re) {
		t.Fatalf("err = %v, want a RefusedError", err)
	}
	if strings.Contains(re.Msg, "build agent") || strings.Contains(re.Msg, "GPU") {
		t.Errorf("the message sends the person to a GPU: %s", re.Msg)
	}
}

func TestNewChecksFrontierOnly(t *testing.T) {
	gpu := mock.New(mock.Config{})
	for name, cfg := range map[string]Config{
		"nothing at all":            {},
		"names without a GPU":       {Models: []string{"m"}, Hybrid: gpu, HybridModels: []string{hybridModel}},
		"a frontier model, no name": {Models: []string{}, Hybrid: gpu},
	} {
		if _, err := New(cfg); err == nil {
			t.Errorf("%s: New succeeded", name)
		}
	}
}
