package telemetry

import (
	"net/http"
	"strconv"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

// Request is what the metrics learn about one finished completion request.
type Request struct {
	// Model is the model the request named, or "unknown" when the stack
	// doesn't serve it: the label must not take arbitrary client strings.
	Model string
	// Backend is "gpu", "bedrock" or "none".
	Backend string
	// Status is how the request ended (see meter.Request.Status).
	Status int
	// Streamed is whether the client asked for an event stream.
	Streamed bool
	// TTFT is the time to the first generated token of a streamed answer;
	// zero when none came.
	TTFT time.Duration
	// Duration is the whole request's time.
	Duration time.Duration
	// ColdWait is the time spent waiting for the GPU.
	ColdWait time.Duration
	// FallbackReason is why the fallback answered ("cold", "warming",
	// "draining", "overload", "gpu_failed"); empty when it didn't.
	FallbackReason   string
	PromptTokens     int
	CompletionTokens int
}

// Metrics are the gateway's Prometheus series. The zero value is not
// usable; call NewMetrics. A nil *Metrics ignores observations.
type Metrics struct {
	reg *prometheus.Registry

	requests   *prometheus.CounterVec
	tokens     *prometheus.CounterVec
	ttft       *prometheus.HistogramVec
	tokensPerS *prometheus.HistogramVec
	fallbacks  *prometheus.CounterVec
	coldWait   prometheus.Histogram
}

// NewMetrics returns metrics on their own registry, next to the Go runtime
// and process collectors.
func NewMetrics() *Metrics {
	m := &Metrics{
		reg: prometheus.NewRegistry(),
		requests: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "vramless_requests_total",
			Help: "Completion requests, by the model asked for, the backend that answered and how they ended (HTTP status; 499 is a client that left).",
		}, []string{"model", "backend", "status"}),
		tokens: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "vramless_tokens_total",
			Help: "Tokens the backends reported, by backend and type (prompt or completion).",
		}, []string{"backend", "type"}),
		ttft: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name:    "vramless_ttft_seconds",
			Help:    "Time from receiving a streamed request to its first generated token, including any wait for the GPU.",
			Buckets: []float64{0.1, 0.25, 0.5, 1, 2, 5, 10, 30, 60, 120, 300},
		}, []string{"backend"}),
		tokensPerS: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name:    "vramless_tokens_per_second",
			Help:    "Completion tokens per second of a streamed answer, from its first token to its end.",
			Buckets: []float64{1, 2, 5, 10, 20, 40, 80, 160, 320, 640},
		}, []string{"backend"}),
		fallbacks: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "vramless_fallback_total",
			Help: "Requests answered by the fallback, by reason.",
		}, []string{"reason"}),
		coldWait: prometheus.NewHistogram(prometheus.HistogramOpts{
			Name:    "vramless_cold_wait_seconds",
			Help:    "Time requests that had to wait spent waiting for the GPU.",
			Buckets: []float64{1, 5, 15, 30, 60, 120, 180, 300, 600},
		}),
	}
	m.reg.MustRegister(
		collectors.NewGoCollector(),
		collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}),
		m.requests, m.tokens, m.ttft, m.tokensPerS, m.fallbacks, m.coldWait,
	)
	return m
}

// Handler serves the metrics in the Prometheus text format.
func (m *Metrics) Handler() http.Handler {
	return promhttp.HandlerFor(m.reg, promhttp.HandlerOpts{})
}

// Observe records a finished request.
func (m *Metrics) Observe(r Request) {
	if m == nil {
		return
	}
	m.requests.WithLabelValues(r.Model, r.Backend, strconv.Itoa(r.Status)).Inc()
	if r.PromptTokens > 0 {
		m.tokens.WithLabelValues(r.Backend, "prompt").Add(float64(r.PromptTokens))
	}
	if r.CompletionTokens > 0 {
		m.tokens.WithLabelValues(r.Backend, "completion").Add(float64(r.CompletionTokens))
	}
	if r.Streamed && r.TTFT > 0 {
		m.ttft.WithLabelValues(r.Backend).Observe(r.TTFT.Seconds())
		// Tokens after the first arrive in Duration-TTFT; an answer that
		// ended with the first token has no rate.
		if gen := r.Duration - r.TTFT; r.CompletionTokens > 1 && gen > 0 {
			m.tokensPerS.WithLabelValues(r.Backend).Observe(float64(r.CompletionTokens-1) / gen.Seconds())
		}
	}
	if r.FallbackReason != "" {
		m.fallbacks.WithLabelValues(r.FallbackReason).Inc()
	}
	if r.ColdWait > 0 {
		m.coldWait.Observe(r.ColdWait.Seconds())
	}
}
