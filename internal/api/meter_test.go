package api

// Phase 4: every completion request leaves a usage row, a metrics count
// and a span, whatever way it ends.

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"github.com/momoElbn/vramless/internal/backend"
	"github.com/momoElbn/vramless/internal/backend/mock"
	"github.com/momoElbn/vramless/internal/config"
	"github.com/momoElbn/vramless/internal/meter"
	"github.com/momoElbn/vramless/internal/router"
	"github.com/momoElbn/vramless/internal/telemetry"
	"github.com/momoElbn/vramless/internal/wake"
)

// rig is a gateway with a real usage database, metrics and a span
// recorder.
type rig struct {
	url     string
	store   *meter.SQLite
	metrics *telemetry.Metrics
	spans   *tracetest.InMemoryExporter
	logs    *bytes.Buffer
	state   *wake.Fake
	router  *router.Router
}

// newRig serves the API in front of gpu, with the GPU ready; rc and edit
// change the router and the API.
func newRig(t *testing.T, gpu backend.Backend, rc func(*router.Config), edit ...func(*Config)) *rig {
	t.Helper()
	store, err := meter.OpenSQLite(filepath.Join(t.TempDir(), "usage.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	spans := tracetest.NewInMemoryExporter()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSyncer(spans))
	t.Cleanup(func() { _ = tp.Shutdown(context.Background()) })
	r := &rig{store: store, metrics: telemetry.NewMetrics(), spans: spans, logs: &bytes.Buffer{}, state: wake.NewFake(wake.Ready)}

	rcfg := router.Config{GPU: gpu, States: r.state, Models: testModels, Logger: slog.New(slog.DiscardHandler)}
	if rc != nil {
		rc(&rcfg)
	}
	gw, rt := newRoutedGateway(t, rcfg, append([]func(*Config){func(c *Config) {
		c.Stack = "dev"
		c.Meter = store
		c.Metrics = r.metrics
		c.Tracer = tp.Tracer("test")
		c.Logger = telemetry.NewLogger(r.logs, slog.LevelInfo)
	}}, edit...)...)
	r.url, r.router = gw.URL, rt
	return r
}

// rows waits for n usage rows and returns them, oldest first.
func (r *rig) rows(t *testing.T, n int) []meter.Request {
	t.Helper()
	var got []meter.Request
	eventually(t, strconv.Itoa(n)+" usage rows were written", func() bool {
		var err error
		got, err = r.store.Requests(t.Context(), meter.Filter{})
		if err != nil {
			t.Fatal(err)
		}
		return len(got) >= n
	})
	if len(got) != n {
		t.Fatalf("got %d usage rows, want %d: %+v", len(got), n, got)
	}
	return got
}

func (r *rig) scrape(t *testing.T) string {
	t.Helper()
	resp, err := http.Get(r.url + "/metrics") //nolint:noctx // test helper; the context adds nothing
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var buf bytes.Buffer
	_, _ = buf.ReadFrom(resp.Body)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /metrics: %d", resp.StatusCode)
	}
	return buf.String()
}

// The usage row of a streamed request: the tokens come from the final
// usage event, and the first token's time is recorded.
func TestMeterStreamed(t *testing.T) {
	m := mock.New(mock.Config{Latency: 20 * time.Millisecond, Tokens: []string{"a", "b", "c", "d"}})
	g := newRig(t, m, nil)
	before := time.Now()
	resp := post(t, g.url+"/v1/chat/completions", streamReq)
	if resp.status != http.StatusOK {
		t.Fatalf("status %d: %s", resp.status, resp.body)
	}

	row := g.rows(t, 1)[0]
	if row.Stack != "dev" || row.Model != "vramless/test" || row.Backend != meter.BackendGPU || row.Status != http.StatusOK {
		t.Errorf("row = %+v", row)
	}
	// The mock counts its answer exactly, and the prompt as a quarter of the
	// body it was sent (which has the usage option added).
	if row.CompletionTokens != 4 || row.PromptTokens != len(m.Requests()[0].Body)/4 || row.PromptTokens == 0 {
		t.Errorf("tokens = %d in, %d out", row.PromptTokens, row.CompletionTokens)
	}
	if row.TTFT < 20*time.Millisecond || row.TTFT > row.Duration {
		t.Errorf("ttft %v, duration %v: want 20ms <= ttft <= duration", row.TTFT, row.Duration)
	}
	if row.TS.Before(before.Add(-time.Second)) || row.TS.After(time.Now()) {
		t.Errorf("ts = %v", row.TS)
	}
	if row.SessionID == "" || row.SessionID != resp.header.Get(HeaderSession) {
		t.Errorf("session %q, the header said %q", row.SessionID, resp.header.Get(HeaderSession))
	}
	if row.ColdWait != 0 {
		t.Errorf("cold wait = %v on a warm GPU", row.ColdWait)
	}
}

func TestMeterNonStreamed(t *testing.T) {
	// Rows count milliseconds: give the answer some.
	g := newRig(t, mock.New(mock.Config{Latency: 5 * time.Millisecond, Tokens: []string{"a", "b", "c"}}), nil)
	if r := post(t, g.url+"/v1/chat/completions", plainReq); r.status != http.StatusOK {
		t.Fatalf("status %d: %s", r.status, r.body)
	}
	if r := post(t, g.url+"/v1/completions", `{"model":"m","prompt":"hi"}`); r.status != http.StatusOK {
		t.Fatalf("status %d: %s", r.status, r.body)
	}
	rows := g.rows(t, 2)
	for i, row := range rows {
		if row.Backend != meter.BackendGPU || row.Status != http.StatusOK || row.CompletionTokens != 3 || row.PromptTokens == 0 {
			t.Errorf("row %d = %+v", i, row)
		}
		if row.TTFT <= 0 || row.TTFT > row.Duration {
			t.Errorf("row %d: ttft %v, duration %v", i, row.TTFT, row.Duration)
		}
	}
	// The model is recorded as the client wrote it.
	if rows[0].Model != "vramless/test" || rows[1].Model != "m" {
		t.Errorf("models = %q, %q", rows[0].Model, rows[1].Model)
	}
}

// A backend that sends no usage leaves zero tokens, not a guess.
func TestMeterNoUsageFromBackend(t *testing.T) {
	b := streaming(&fakeStream{contentType: "text/event-stream", parts: [][]byte{
		[]byte("data: {\"choices\":[{\"delta\":{\"content\":\"hi\"}}]}\n\n"),
		[]byte("data: [DONE]\n\n"),
	}})
	g := newRig(t, b, nil)
	post(t, g.url+"/v1/chat/completions", streamReq)
	row := g.rows(t, 1)[0]
	if row.PromptTokens != 0 || row.CompletionTokens != 0 || row.Status != http.StatusOK {
		t.Errorf("row = %+v", row)
	}
}

// Requests that fail are recorded too, with how they ended.
func TestMeterErrors(t *testing.T) {
	cases := []struct {
		name        string
		gpu         backend.Backend
		rc          func(*router.Config)
		path, body  string
		wantStatus  int
		wantBackend string
		wantModel   string
	}{
		{"bad JSON", gpuMock(), nil, "/v1/chat/completions", `{`, 400, meter.BackendNone, ""},
		{"model not served", gpuMock(), nil, "/v1/chat/completions", `{"model":"nope","messages":[]}`, 404, meter.BackendNone, "nope"},
		{"backend 500", failing(&backend.HTTPError{StatusCode: 500, Body: []byte(`{"error":{"message":"boom"}}`)}), nil,
			"/v1/chat/completions", plainReq, 500, meter.BackendNone, "vramless/test"},
		{"no connection", failing(errors.New("connection refused")), nil, "/v1/chat/completions", plainReq, 502, meter.BackendNone, "vramless/test"},
		{"GPU cold, error policy", gpuMock(), func(c *router.Config) { c.ColdPolicy = config.ColdError },
			"/v1/chat/completions", plainReq, 503, meter.BackendNone, "vramless/test"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			g := newRig(t, c.gpu, c.rc)
			if c.rc != nil {
				g.state.Set(wake.Cold)
			}
			r := post(t, g.url+c.path, c.body)
			if r.status != c.wantStatus {
				t.Fatalf("status %d (want %d): %s", r.status, c.wantStatus, r.body)
			}
			row := g.rows(t, 1)[0]
			if row.Status != c.wantStatus || row.Backend != c.wantBackend || row.Model != c.wantModel {
				t.Errorf("row = %+v, want status %d, backend %q, model %q", row, c.wantStatus, c.wantBackend, c.wantModel)
			}
			if row.TTFT != 0 || row.PromptTokens != 0 || row.CompletionTokens != 0 {
				t.Errorf("a failed request has ttft or tokens: %+v", row)
			}
			if row.SessionID == "" {
				t.Error("no session recorded")
			}
		})
	}
}

// A request without the key never reaches a handler: it leaves no row and
// no span.
func TestMeterSkipsUnauthenticated(t *testing.T) {
	g := newRig(t, gpuMock(), nil)
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, g.url+"/v1/chat/completions", strings.NewReader(plainReq))
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("status %d", resp.StatusCode)
	}
	// Models and health don't count as completions either.
	send(t, http.MethodGet, g.url+"/v1/models", "")
	post(t, g.url+"/v1/chat/completions", plainReq) // a marker: the next row
	rows := g.rows(t, 1)
	if rows[0].Status != http.StatusOK {
		t.Errorf("the one row is the marker's: %+v", rows[0])
	}
	if n := len(g.spans.GetSpans()); n != 1 {
		t.Errorf("%d spans, want 1", n)
	}
}

// A stream that breaks after the first token has a 200 status line but
// is recorded as the 502 the client's error event says.
func TestMeterBrokenStream(t *testing.T) {
	g := newRig(t, mock.New(mock.Config{Latency: 5 * time.Millisecond, Tokens: []string{"a", "b", "c"}, Fail: true, FailAfter: 2}), nil)
	r := post(t, g.url+"/v1/chat/completions", streamReq)
	if r.status != http.StatusOK || !strings.Contains(r.body, `"error"`) {
		t.Fatalf("status %d, body %q", r.status, r.body)
	}
	row := g.rows(t, 1)[0]
	if row.Status != http.StatusBadGateway || row.TTFT <= 0 || row.CompletionTokens != 0 {
		t.Errorf("row = %+v", row)
	}
}

// A non-streamed answer that breaks midway is cut off; that is recorded.
func TestMeterBrokenBody(t *testing.T) {
	b := streaming(&fakeStream{contentType: "application/json",
		parts: [][]byte{[]byte(`{"choices":[`)}, err: errors.New("reset")})
	g := newRig(t, b, nil)
	_, _ = http.DefaultClient.Do(mustPost(t, g.url+"/v1/chat/completions", plainReq)) //nolint:bodyclose // the connection is cut; there is no body to close
	row := g.rows(t, 1)[0]
	if row.Status != http.StatusBadGateway || row.CompletionTokens != 0 {
		t.Errorf("row = %+v", row)
	}
}

func mustPost(t *testing.T, url, body string) *http.Request {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	authorize(req)
	return req
}

// A client that leaves mid-answer is recorded as 499, and the row is
// still written although the client's context is gone.
func TestMeterClientLeaves(t *testing.T) {
	g := newRig(t, mock.New(mock.Config{Latency: 5 * time.Millisecond, TokenRate: 2, Tokens: strings.Split(strings.Repeat("x", 40), "")}), nil)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	openStream(ctx, t, g.url+"/v1/chat/completions", streamReq)
	cancel()
	row := g.rows(t, 1)[0]
	if row.Status != statusClientGone || row.TTFT <= 0 || row.Backend != meter.BackendGPU {
		t.Errorf("row = %+v", row)
	}
}

// Cold + fallback: the row says the fallback answered; cold + wait: it
// records the wait.
func TestMeterColdPaths(t *testing.T) {
	t.Run("fallback", func(t *testing.T) {
		g := newRig(t, gpuMock(), func(c *router.Config) { c.ColdPolicy = config.ColdFallback; c.Fallback = fallbackMock() })
		g.state.Set(wake.Cold)
		checkAnswer(t, post(t, g.url+"/v1/chat/completions", streamReq), router.BackendFallback)
		row := g.rows(t, 1)[0]
		if row.Backend != meter.BackendBedrock || row.CompletionTokens != len(fallbackTokens) || row.ColdWait != 0 {
			t.Errorf("row = %+v", row)
		}
	})
	t.Run("wait", func(t *testing.T) {
		g := newRig(t, gpuMock(), func(c *router.Config) { c.ColdPolicy = config.ColdWait })
		g.state.Set(wake.Cold)
		done := make(chan reply, 1)
		go func() { done <- post(t, g.url+"/v1/chat/completions", plainReq) }()
		eventually(t, "the request is queued", func() bool { return g.router.Queued() == 1 })
		time.Sleep(60 * time.Millisecond)
		g.state.Set(wake.Ready)
		r := <-done
		checkAnswer(t, r, router.BackendGPU)
		row := g.rows(t, 1)[0]
		if row.ColdWait < 50*time.Millisecond || row.ColdWait > row.Duration {
			t.Errorf("cold wait %v, duration %v", row.ColdWait, row.Duration)
		}
		if want := coldWaitMs(t, r.header); row.ColdWait.Milliseconds() != want {
			t.Errorf("row cold wait %v, header %d ms", row.ColdWait, want)
		}
	})
}

// A failing store never fails a request.
func TestMeterFailureDoesNotFailRequest(t *testing.T) {
	g := newRig(t, gpuMock(), nil, func(c *Config) { c.Meter = brokenRecorder{} })
	checkAnswer(t, post(t, g.url+"/v1/chat/completions", plainReq), router.BackendGPU)
	if !strings.Contains(g.logs.String(), "record usage") {
		t.Errorf("the failure wasn't logged: %s", g.logs.String())
	}
}

type brokenRecorder struct{}

func (brokenRecorder) Record(context.Context, meter.Request) error { return errors.New("disk full") }

// Sessions: the client's own ID, or the gateway's, which changes after the
// gap.
func TestMeterSessions(t *testing.T) {
	g := newRig(t, gpuMock(), nil, func(c *Config) { c.SessionGap = 200 * time.Millisecond })
	withSession := func(id string) {
		req := mustPost(t, g.url+"/v1/chat/completions", plainReq)
		if id != "" {
			req.Header.Set(HeaderSession, id)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		// Rows are written in the background and sorted by their arrival
		// time, in milliseconds: two requests in the same one would come back
		// in the order they were written.
		time.Sleep(5 * time.Millisecond)
	}
	withSession("my-session") // the client names it
	withSession("")           // the gateway's first session
	withSession("my-session")
	withSession("") // within the gap: the same one
	time.Sleep(300 * time.Millisecond)
	withSession("") // after the gap: a new one

	rows := g.rows(t, 5)
	ids := make([]string, len(rows))
	for i, r := range rows {
		ids[i] = r.SessionID
	}
	if ids[0] != "my-session" || ids[2] != "my-session" {
		t.Errorf("client sessions = %v", ids)
	}
	if ids[1] != ids[3] || !strings.HasPrefix(ids[1], "s-") {
		t.Errorf("the gateway's session within the gap: %q then %q", ids[1], ids[3])
	}
	if ids[4] == ids[1] || !strings.HasPrefix(ids[4], "s-") {
		t.Errorf("after the gap: %q, the same as before (%q)", ids[4], ids[1])
	}

	// meter groups them.
	reqs, err := g.store.Requests(t.Context(), meter.Filter{})
	if err != nil {
		t.Fatal(err)
	}
	rep := meter.Summarize("dev", time.Time{}, time.Now(), meter.BySession, meter.Prices{}, reqs, nil)
	if len(rep.Groups) != 3 {
		t.Fatalf("%d sessions, want 3: %+v", len(rep.Groups), rep.Groups)
	}
	if rep.Groups[0].Key != "my-session" || rep.Groups[0].Requests != 2 || rep.Groups[1].Requests != 2 || rep.Groups[2].Requests != 1 {
		t.Errorf("sessions = %+v", rep.Groups)
	}
}

// /metrics has every series the plan lists after a mix of requests, and
// needs no key.
func TestMetricsEndpoint(t *testing.T) {
	g := newRig(t, mock.New(mock.Config{Tokens: []string{"a", "b", "c", "d", "e"}, TokenRate: 500}), func(c *router.Config) {
		c.ColdPolicy = config.ColdFallback
		c.Fallback = fallbackMock()
	})
	post(t, g.url+"/v1/chat/completions", streamReq) // GPU, streamed
	g.state.Set(wake.Cold)
	post(t, g.url+"/v1/chat/completions", plainReq) // fallback: cold
	g.state.Set(wake.Draining)
	post(t, g.url+"/v1/chat/completions", plainReq) // fallback: draining
	post(t, g.url+"/v1/chat/completions", `{"model":"someone-elses-model","messages":[]}`)
	g.rows(t, 4)

	out := g.scrape(t)
	for _, want := range []string{
		`vramless_requests_total{backend="gpu",model="vramless/test",status="200"} 1`,
		`vramless_requests_total{backend="bedrock",model="vramless/test",status="200"} 2`,
		// The client's string is not a label value.
		`vramless_requests_total{backend="none",model="unknown",status="404"} 1`,
		`vramless_tokens_total{backend="gpu",type="completion"} 5`,
		`vramless_ttft_seconds_count{backend="gpu"} 1`,
		`vramless_tokens_per_second_count{backend="gpu"} 1`,
		`vramless_fallback_total{reason="cold"} 1`,
		`vramless_fallback_total{reason="draining"} 1`,
	} {
		if !strings.Contains(out, want+"\n") {
			t.Errorf("/metrics lacks %q", want)
		}
	}
	if strings.Contains(out, "someone-elses-model") {
		t.Error("an unserved model name became a label")
	}
}

func TestMetricsColdWaitHistogram(t *testing.T) {
	g := newRig(t, gpuMock(), func(c *router.Config) { c.ColdPolicy = config.ColdWait })
	g.state.Set(wake.Cold)
	done := make(chan reply, 1)
	go func() { done <- post(t, g.url+"/v1/chat/completions", plainReq) }()
	eventually(t, "the request is queued", func() bool { return g.router.Queued() == 1 })
	time.Sleep(30 * time.Millisecond)
	g.state.Set(wake.Ready)
	<-done
	g.rows(t, 1)
	if out := g.scrape(t); !strings.Contains(out, "vramless_cold_wait_seconds_count 1\n") {
		t.Errorf("no cold wait counted:\n%s", out)
	}
}

func TestMetricsNeedNoKeyAndAreGetOnly(t *testing.T) {
	g := newRig(t, gpuMock(), nil)
	r := send(t, http.MethodPost, g.url+"/metrics", "")
	if r.status != http.StatusMethodNotAllowed {
		t.Errorf("POST /metrics = %d", r.status)
	}
	// Without Config.Metrics there is no /metrics.
	gw := newGateway(t, gpuMock())
	if r := send(t, http.MethodGet, gw.URL+"/metrics", ""); r.status != http.StatusNotFound {
		t.Errorf("GET /metrics with no metrics = %d", r.status)
	}
}

// One span per completion request, with its outcome.
func TestTracingSpans(t *testing.T) {
	g := newRig(t, gpuMock(), nil)
	post(t, g.url+"/v1/chat/completions", streamReq)
	post(t, g.url+"/v1/chat/completions", `{"model":"nope","messages":[]}`)
	g.rows(t, 2)

	spans := g.spans.GetSpans()
	if len(spans) != 2 {
		t.Fatalf("%d spans, want 2", len(spans))
	}
	attrs := func(i int) map[string]string {
		m := map[string]string{}
		for _, a := range spans[i].Attributes {
			m[string(a.Key)] = a.Value.String()
		}
		return m
	}
	ok, bad := attrs(0), attrs(1)
	if spans[0].Name != "vramless.completion" {
		t.Errorf("span name %q", spans[0].Name)
	}
	for k, want := range map[string]string{
		"vramless.model": "vramless/test", "vramless.backend": "gpu", "vramless.stream": "true",
		"vramless.completion_tokens": "3", "http.response.status_code": "200",
	} {
		if ok[k] != want {
			t.Errorf("span attribute %s = %q, want %q", k, ok[k], want)
		}
	}
	if bad["http.response.status_code"] != "404" || bad["vramless.backend"] != "none" {
		t.Errorf("the failed request's span: %v", bad)
	}
	// The prompt never goes into a span.
	for _, v := range ok {
		if strings.Contains(v, "hi") && v != "vramless/test" {
			t.Errorf("attribute value %q may hold the prompt", v)
		}
	}
}

// The request's log line carries what the meter recorded, as JSON.
func TestRequestLogLine(t *testing.T) {
	g := newRig(t, gpuMock(), nil)
	post(t, g.url+"/v1/chat/completions", streamReq)
	g.rows(t, 1)
	line := g.logs.String()
	for _, want := range []string{`"msg":"request"`, `"completion_tokens":3`, `"backend":"gpu"`, `"session":"s-`, `"outcome_status":200`} {
		if !strings.Contains(line, want) {
			t.Errorf("log line lacks %s: %s", want, line)
		}
	}
	if strings.Contains(line, testKey) || strings.Contains(line, `"content":"hi"`) {
		t.Errorf("the log line holds the key or the prompt: %s", line)
	}
}

// observe reads the first token and the usage from what passes by.
func TestObserveStream(t *testing.T) {
	sse := func(data string) []byte { return []byte("data: " + data + "\n\n") }
	cases := []struct {
		name      string
		events    [][]byte
		wantToken int // index of the event that makes the first token; -1 for none
		prompt    int
		completed int
	}{
		{"role only, then text", [][]byte{
			sse(`{"choices":[{"delta":{"role":"assistant","content":""}}],"usage":null}`),
			sse(`{"choices":[{"delta":{"content":"Hi"}}],"usage":null}`),
			sse(`{"choices":[],"usage":{"prompt_tokens":7,"completion_tokens":2,"total_tokens":9}}`),
			[]byte("data: [DONE]\n\n"),
		}, 1, 7, 2},
		{"reasoning first", [][]byte{
			sse(`{"choices":[{"delta":{"role":"assistant"}}]}`),
			sse(`{"choices":[{"delta":{"reasoning_content":"hmm"}}]}`),
		}, 1, 0, 0},
		{"reasoning field", [][]byte{
			sse(`{"choices":[{"delta":{"reasoning":"hmm"}}]}`),
		}, 0, 0, 0},
		{"tool call", [][]byte{
			sse(`{"choices":[{"delta":{"role":"assistant","tool_calls":[]}}]}`),
			sse(`{"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"name":"f"}}]}}]}`),
		}, 1, 0, 0},
		{"completions text", [][]byte{
			sse(`{"choices":[{"text":""}]}`),
			sse(`{"choices":[{"text":"x"}]}`),
		}, 1, 0, 0},
		{"usage with spaces, CRLF and an event line", [][]byte{
			[]byte("event: message\r\ndata: {\"choices\": [{\"delta\": {\"content\": \"a\"}}]}\r\n\r\n"),
			[]byte("data: {\"choices\": [], \"usage\": {\"prompt_tokens\": 3, \"completion_tokens\": 4}}\r\n\r\n"),
		}, 0, 3, 4},
		{"no token at all", [][]byte{
			sse(`{"choices":[{"delta":{"role":"assistant"}}]}`),
			[]byte(": a comment\n\n"),
			[]byte("data: [DONE]\n\n"),
		}, -1, 0, 0},
		{"garbage is ignored", [][]byte{[]byte("data: {not json\n\n"), sse(`{"choices":[{"delta":{"content":"a"}}]}`)}, 1, 0, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			call := newCall(time.Now().Add(-time.Second), nil)
			var at []time.Duration
			for _, ev := range c.events {
				call.observe(ev, true)
				at = append(at, call.ttft)
			}
			for i, ttft := range at {
				if got := ttft > 0; got != (c.wantToken >= 0 && i >= c.wantToken) {
					t.Errorf("after event %d: ttft %v, first token expected at event %d", i, ttft, c.wantToken)
				}
			}
			if call.prompt != c.prompt || call.completion != c.completed {
				t.Errorf("usage = %d, %d; want %d, %d", call.prompt, call.completion, c.prompt, c.completed)
			}
			if c.wantToken >= 0 && call.ttft < time.Second {
				t.Errorf("ttft %v is measured from the request's start, a second ago", call.ttft)
			}
		})
	}
}

// The Bedrock backend's usage event splits the prompt tokens between the
// prompt cache's reads and writes.
func TestObserveCachedTokens(t *testing.T) {
	c := newCall(time.Now(), nil)
	c.observe([]byte("data: "+`{"choices":[],"usage":{"prompt_tokens":9200,"completion_tokens":40,"total_tokens":9240,`+
		`"prompt_tokens_details":{"cached_tokens":8000,"cache_write_tokens":700}}}`+"\n\n"), true)
	if c.prompt != 9200 || c.cacheRead != 8000 || c.cacheWrite != 700 {
		t.Errorf("prompt %d, cache read %d, cache write %d", c.prompt, c.cacheRead, c.cacheWrite)
	}
}

func TestObserveBody(t *testing.T) {
	body := `{"id":"x","choices":[{"message":{"content":"hi"}}],"usage":{"prompt_tokens":11,"completion_tokens":5,"total_tokens":16},"kv_transfer_params":null}`
	c := newCall(time.Now(), nil)
	// In pieces, as a backend sends them.
	for i := 0; i < len(body); i += 16 {
		c.observe([]byte(body[i:min(i+16, len(body))]), false)
	}
	c.finishBody()
	if c.prompt != 11 || c.completion != 5 || c.ttft <= 0 {
		t.Errorf("prompt %d, completion %d, ttft %v", c.prompt, c.completion, c.ttft)
	}

	for name, bad := range map[string]string{"no usage": `{"choices":[]}`, "not JSON": `<html>`, "usage null": `{"usage":null}`} {
		c := newCall(time.Now(), nil)
		c.observe([]byte(bad), false)
		c.finishBody()
		if c.prompt != 0 || c.completion != 0 {
			t.Errorf("%s: tokens %d, %d", name, c.prompt, c.completion)
		}
	}

	// A body too big to keep still goes through; it just has no counts.
	big := newCall(time.Now(), nil)
	piece := bytes.Repeat([]byte("x"), 1<<20)
	for range maxObservedBody/len(piece) + 1 {
		big.observe(piece, false)
	}
	big.observe([]byte(`{"usage":{"prompt_tokens":1,"completion_tokens":1}}`), false)
	big.finishBody()
	if big.prompt != 0 || big.body != nil {
		t.Errorf("an oversize body was kept or read: prompt %d, %d bytes kept", big.prompt, len(big.body))
	}
}

// A hand-built request, for the callOf fallback.
func TestCallOfOutsideHandler(t *testing.T) {
	c := callOf(httptest.NewRecorder())
	c.observe([]byte("x"), false) // must not panic
}
