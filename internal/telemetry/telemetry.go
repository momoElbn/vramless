// Package telemetry makes the gateway observable (PLAN.md, Phase 4): JSON
// logs through slog, Prometheus metrics, and OpenTelemetry traces that are
// exported only when an OTLP endpoint is configured.
package telemetry

import (
	"io"
	"log/slog"
)

// NewLogger returns a logger that writes one JSON object per line to w.
func NewLogger(w io.Writer, level slog.Leveler) *slog.Logger {
	return slog.New(slog.NewJSONHandler(w, &slog.HandlerOptions{Level: level}))
}
