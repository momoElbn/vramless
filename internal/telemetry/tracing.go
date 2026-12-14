package telemetry

import (
	"context"
	"fmt"
	"log/slog"
	"net/url"
	"strings"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"
	"go.opentelemetry.io/otel/trace/noop"
)

// instrumentation is the tracer's name.
const instrumentation = "github.com/momoElbn/vramless"

// NoopTracer returns a tracer that records nothing: tracing is off.
func NoopTracer() trace.Tracer {
	return noop.NewTracerProvider().Tracer(instrumentation)
}

// NewTracer returns a tracer that exports spans to an OTLP/HTTP endpoint
// such as http://127.0.0.1:4318, and a function that flushes and stops it.
// With an empty endpoint tracing is off: the tracer records nothing and
// shutdown does nothing.
//
// Export failures are logged to log, never returned to a request.
func NewTracer(ctx context.Context, endpoint, version string, log *slog.Logger) (trace.Tracer, func(context.Context) error, error) {
	if endpoint == "" {
		return NoopTracer(), func(context.Context) error { return nil }, nil
	}
	u, err := url.Parse(endpoint)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, nil, fmt.Errorf("telemetry.otlp_endpoint %q: use an OTLP/HTTP URL such as http://127.0.0.1:4318", endpoint)
	}
	// The endpoint is the collector's base URL: spans go to <base>/v1/traces.
	opts := []otlptracehttp.Option{
		otlptracehttp.WithEndpoint(u.Host),
		otlptracehttp.WithURLPath(strings.TrimSuffix(u.Path, "/") + "/v1/traces"),
	}
	if u.Scheme == "http" {
		opts = append(opts, otlptracehttp.WithInsecure())
	}
	exp, err := otlptracehttp.New(ctx, opts...)
	if err != nil {
		return nil, nil, fmt.Errorf("telemetry: OTLP exporter: %w", err)
	}
	if log != nil {
		otel.SetErrorHandler(otel.ErrorHandlerFunc(func(err error) {
			log.LogAttrs(context.Background(), slog.LevelWarn, "tracing", slog.String("error", err.Error()))
		}))
	}
	tp := sdktrace.NewTracerProvider(
		sdktrace.WithBatcher(exp),
		sdktrace.WithResource(resource.NewSchemaless(
			attribute.String("service.name", "vramless"),
			attribute.String("service.version", version),
		)),
	)
	return tp.Tracer(instrumentation), tp.Shutdown, nil
}
