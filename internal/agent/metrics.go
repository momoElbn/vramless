package agent

import (
	"fmt"
	"io"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/common/expfmt"
)

// metrics are the agent's own series. There are no Go or process collectors:
// their names would clash with vLLM's, which follow them in /agent/metrics.
type metrics struct {
	reg      *prometheus.Registry
	requests *prometheus.CounterVec
}

func newMetrics(a *Agent) *metrics {
	m := &metrics{
		reg: prometheus.NewRegistry(),
		requests: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "vramless_agent_requests_total",
			Help: "Requests with a valid key under /v1, by HTTP status.",
		}, []string{"status"}),
	}
	gauge := func(name, help string, value func() float64) prometheus.Collector {
		return prometheus.NewGaugeFunc(prometheus.GaugeOpts{Name: name, Help: help}, value)
	}
	m.reg.MustRegister(m.requests,
		gauge("vramless_agent_inflight", "Requests being proxied now.", func() float64 {
			_, n := a.life.snapshot()
			return float64(n)
		}),
		gauge("vramless_agent_ready", "1 when vLLM takes requests.", func() float64 {
			return boolValue(a.life.state() == Ready)
		}),
		gauge("vramless_agent_draining", "1 after a Spot notice, or while the instance is being turned off.", func() float64 {
			return boolValue(a.life.state() == Draining)
		}),
		gauge("vramless_agent_spot_notice", "1 after a Spot interruption notice.", func() float64 {
			return boolValue(a.life.spotNoticed())
		}),
		gauge("vramless_agent_idle_seconds", "Time since the last completion request ended.", func() float64 {
			return a.life.idle().Seconds()
		}),
		gauge("vramless_agent_uptime_seconds", "Time since the instance was launched.", func() float64 {
			return a.now().Sub(a.life.launch).Seconds()
		}),
	)
	return m
}

// write writes the series in the Prometheus text format.
func (m *metrics) write(w io.Writer) error {
	families, err := m.reg.Gather()
	if err != nil {
		return fmt.Errorf("gather metrics: %w", err)
	}
	for _, f := range families {
		if _, err := expfmt.MetricFamilyToText(w, f); err != nil {
			return fmt.Errorf("write metrics: %w", err)
		}
	}
	return nil
}

func boolValue(b bool) float64 {
	if b {
		return 1
	}
	return 0
}
