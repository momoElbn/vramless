package telemetry

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestLoggerWritesJSONLines(t *testing.T) {
	var buf bytes.Buffer
	log := NewLogger(&buf, slog.LevelInfo)
	log.Info("request", slog.String("model", "m"), slog.Int("status", 200))
	log.Debug("not shown")

	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	if len(lines) != 1 {
		t.Fatalf("got %d lines, want 1: %q", len(lines), buf.String())
	}
	var rec map[string]any
	if err := json.Unmarshal([]byte(lines[0]), &rec); err != nil {
		t.Fatalf("not JSON: %v: %s", err, lines[0])
	}
	if rec["msg"] != "request" || rec["model"] != "m" || rec["status"] != float64(200) || rec["level"] != "INFO" {
		t.Errorf("record = %v", rec)
	}
}

// scrape returns the body of the metrics handler.
func scrape(t *testing.T, m *Metrics) string {
	t.Helper()
	rec := httptest.NewRecorder()
	m.Handler().ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/metrics", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("scrape: status %d", rec.Code)
	}
	return rec.Body.String()
}

func TestMetricsSeries(t *testing.T) {
	m := NewMetrics()
	m.Observe(Request{Model: "m", Backend: "gpu", Status: 200, Streamed: true,
		TTFT: 400 * time.Millisecond, Duration: 2400 * time.Millisecond, PromptTokens: 100, CompletionTokens: 41})
	m.Observe(Request{Model: "m", Backend: "bedrock", Status: 200, Streamed: true, FallbackReason: "cold",
		TTFT: 2 * time.Second, Duration: 3 * time.Second, PromptTokens: 10, CompletionTokens: 5})
	m.Observe(Request{Model: "m", Backend: "gpu", Status: 200, ColdWait: 90 * time.Second, Duration: 95 * time.Second})
	m.Observe(Request{Model: "unknown", Backend: "none", Status: 404})

	out := scrape(t, m)
	for _, want := range []string{
		`vramless_requests_total{backend="gpu",model="m",status="200"} 2`,
		`vramless_requests_total{backend="bedrock",model="m",status="200"} 1`,
		`vramless_requests_total{backend="none",model="unknown",status="404"} 1`,
		`vramless_tokens_total{backend="gpu",type="prompt"} 100`,
		`vramless_tokens_total{backend="gpu",type="completion"} 41`,
		`vramless_tokens_total{backend="bedrock",type="completion"} 5`,
		// 400 ms to the first token; 40 more tokens in 2 s is 20 tokens/s.
		`vramless_ttft_seconds_bucket{backend="gpu",le="0.5"} 1`,
		`vramless_ttft_seconds_count{backend="gpu"} 1`,
		`vramless_ttft_seconds_count{backend="bedrock"} 1`,
		`vramless_tokens_per_second_bucket{backend="gpu",le="20"} 1`,
		`vramless_tokens_per_second_bucket{backend="gpu",le="10"} 0`,
		`vramless_fallback_total{reason="cold"} 1`,
		// Only the request that waited is in the cold-wait histogram.
		`vramless_cold_wait_seconds_count 1`,
		`vramless_cold_wait_seconds_bucket{le="120"} 1`,
		`vramless_cold_wait_seconds_bucket{le="60"} 0`,
	} {
		if !strings.Contains(out, want+"\n") {
			t.Errorf("the scrape lacks %q", want)
		}
	}
	// The Go runtime collector is there too.
	if !strings.Contains(out, "go_goroutines") {
		t.Error("the scrape has no Go runtime metrics")
	}
}

func TestNilMetricsIgnoresObservations(t *testing.T) {
	var m *Metrics
	m.Observe(Request{Model: "m", Backend: "gpu", Status: 200}) // must not panic
}

func TestTracerOffWithoutEndpoint(t *testing.T) {
	tr, shutdown, err := NewTracer(t.Context(), "", "v0", nil)
	if err != nil {
		t.Fatal(err)
	}
	_, span := tr.Start(t.Context(), "x")
	if span.SpanContext().IsValid() || span.IsRecording() {
		t.Error("a span was recorded with tracing off")
	}
	span.End()
	if err := shutdown(t.Context()); err != nil {
		t.Error(err)
	}
}

func TestTracerRejectsBadEndpoint(t *testing.T) {
	for _, e := range []string{"127.0.0.1:4318", "ftp://x:1", "http://", "://bad"} {
		if _, _, err := NewTracer(t.Context(), e, "v0", nil); err == nil {
			t.Errorf("endpoint %q was accepted", e)
		}
	}
}

// With an endpoint, ending a span exports it to <endpoint>/v1/traces.
func TestTracerExportsToOTLP(t *testing.T) {
	var posts atomic.Int32
	var gotPath, gotType atomic.Value
	var body atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		gotPath.Store(r.URL.Path)
		gotType.Store(r.Header.Get("Content-Type"))
		body.Store(b)
		posts.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(srv.Close)

	tr, shutdown, err := NewTracer(t.Context(), srv.URL, "v1.2.3", slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	_, span := tr.Start(context.Background(), "vramless.test-span")
	if !span.IsRecording() {
		t.Fatal("the span isn't recorded")
	}
	span.End()
	if err := shutdown(t.Context()); err != nil { // flushes
		t.Fatalf("shutdown: %v", err)
	}
	if posts.Load() != 1 {
		t.Fatalf("collector got %d posts, want 1", posts.Load())
	}
	if p := gotPath.Load(); p != "/v1/traces" {
		t.Errorf("exported to %v, want /v1/traces", p)
	}
	if ct := gotType.Load(); ct != "application/x-protobuf" {
		t.Errorf("content type %v", ct)
	}
	b, _ := body.Load().([]byte)
	for _, want := range []string{"vramless.test-span", "vramless", "v1.2.3"} {
		if !bytes.Contains(b, []byte(want)) {
			t.Errorf("the exported spans lack %q", want)
		}
	}
}

// A path in the endpoint is a base: spans go to <path>/v1/traces.
func TestTracerEndpointWithPath(t *testing.T) {
	var got atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { got.Store(r.URL.Path) }))
	t.Cleanup(srv.Close)

	tr, shutdown, err := NewTracer(t.Context(), srv.URL+"/otlp/", "v0", nil)
	if err != nil {
		t.Fatal(err)
	}
	_, span := tr.Start(t.Context(), "x")
	span.End()
	if err := shutdown(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got.Load() != "/otlp/v1/traces" {
		t.Errorf("exported to %v, want /otlp/v1/traces", got.Load())
	}
}
