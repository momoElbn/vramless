package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/momoElbn/vramless/internal/api"
	"github.com/momoElbn/vramless/internal/auth"
	"github.com/momoElbn/vramless/internal/backend/vllm"
	"github.com/momoElbn/vramless/internal/catalog"
	"github.com/momoElbn/vramless/internal/config"
	"github.com/momoElbn/vramless/internal/meter"
	"github.com/momoElbn/vramless/internal/router"
	"github.com/momoElbn/vramless/internal/telemetry"
	"github.com/momoElbn/vramless/internal/version"
	"github.com/momoElbn/vramless/internal/wake"
)

// envAPIKey holds the stack's API key: clients must send it, and the
// gateway sends it to the backend. It is never written to a file or log.
const envAPIKey = "VRAMLESS_API_KEY" //nolint:gosec // G101: the variable's name, not a credential

// shutdownGrace is how long in-flight requests get to finish on Ctrl-C.
const shutdownGrace = 5 * time.Second

// listenFunc opens the gateway's listener; (*net.ListenConfig).Listen in
// the binary.
type listenFunc func(ctx context.Context, network, addr string) (net.Listener, error)

func newServeCmd(load catalogLoader, listen listenFunc) *cobra.Command {
	var backendURL, certSHA256 string
	cmd := &cobra.Command{
		Use:   "serve",
		Short: "Run the OpenAI-compatible gateway in the foreground",
		Long: `Run the OpenAI-compatible gateway in the foreground, on the current stack's
gateway.listen address (127.0.0.1:4141 by default). Ctrl-C stops it.

VRAMLESS_API_KEY must be set. Every /v1/* request must send it as
"Authorization: Bearer <key>", and the gateway sends it to the backend.

For now the gateway forwards requests to --backend-url, any
OpenAI-compatible base URL such as http://127.0.0.1:8000/v1 for a local
vLLM, which it treats as always ready: there is no GPU to wake (Phase 8)
and no Bedrock fallback (Phase 10) yet. --backend-cert-sha256 pins the
backend's TLS certificate (the SHA-256 of its DER encoding, in hex)
instead of checking it against CAs.

Every completion request is recorded in ~/.vramless/usage.db (see
"vramless cost"). Logs are JSON lines on stderr. GET /metrics serves
Prometheus metrics, without the key. Set telemetry.otlp_endpoint in the
config (an OTLP/HTTP base URL, such as http://127.0.0.1:4318) to export one
trace span per request.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			key := os.Getenv(envAPIKey)
			clientAuth, err := auth.NewSolo(key)
			if err != nil {
				return fmt.Errorf("gateway: %w; without it any program or web page could use the gateway", err)
			}
			path, err := config.DefaultPath()
			if err != nil {
				return err
			}
			cfg, err := config.Load(path)
			if err != nil {
				return err
			}
			stackName, stack, err := cfg.Current(os.Getenv)
			if err != nil {
				return err
			}
			model, err := findModel(load, stack.Model)
			if err != nil {
				return fmt.Errorf("stack %q: %w", stackName, err)
			}
			b, err := vllm.New(vllm.Config{BaseURL: backendURL, APIKey: key, CertSHA256: certSHA256})
			if err != nil {
				return err
			}
			logger := telemetry.NewLogger(cmd.ErrOrStderr(), slog.LevelInfo)
			dbPath, err := meter.DefaultPath()
			if err != nil {
				return err
			}
			usage, err := meter.OpenSQLite(dbPath)
			if err != nil {
				return fmt.Errorf("usage database: %w", err)
			}
			defer usage.Close()
			tracer, stopTracing, err := telemetry.NewTracer(cmd.Context(), stack.Telemetry.OTLPEndpoint, version.Get().Version, logger)
			if err != nil {
				return err
			}
			defer func() {
				ctx, cancel := context.WithTimeout(context.Background(), shutdownGrace)
				defer cancel()
				if err := stopTracing(ctx); err != nil {
					logger.Warn("flush traces", slog.String("error", err.Error()))
				}
			}()
			rt, err := router.New(router.Config{
				GPU: b,
				// No fallback until the Bedrock backend works (Phase 10):
				// the stub would turn every overflow and retry into a 501.
				Fallback:       nil,
				States:         wake.Static(wake.Ready), // the backend is started by hand
				Models:         modelNames(model),
				ColdPolicy:     stack.ColdPolicy,
				WaitTimeout:    time.Duration(stack.WaitTimeout),
				MaxConcurrency: model.MaxConcurrency,
				Logger:         logger,
			})
			if err != nil {
				return err
			}
			defer rt.Close()
			h, err := api.New(api.Config{
				Router:     rt,
				Auth:       clientAuth,
				Models:     []string{servedName(model)},
				Logger:     logger,
				SessionGap: time.Duration(stack.SessionGap),
				Stack:      stackName,
				Meter:      usage,
				Metrics:    telemetry.NewMetrics(),
				Tracer:     tracer,
			})
			if err != nil {
				return err
			}
			ln, err := listen(cmd.Context(), "tcp", stack.Gateway.Listen)
			if err != nil {
				return fmt.Errorf("gateway: %w", err)
			}
			logger.Info("gateway listening",
				slog.String("url", "http://"+ln.Addr().String()+"/v1"),
				slog.String("stack", stackName),
				slog.String("backend", backendURL),
				slog.Bool("cert_pinned", certSHA256 != ""),
				slog.String("usage_db", dbPath),
				slog.Bool("tracing", stack.Telemetry.OTLPEndpoint != ""))

			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
			defer stop()
			return serveHTTP(ctx, ln, h, logger, shutdownGrace)
		},
	}
	cmd.Flags().StringVar(&backendURL, "backend-url", "", "OpenAI-compatible base URL to forward requests to, ending in /v1 (required)")
	cmd.Flags().StringVar(&certSHA256, "backend-cert-sha256", "", "pin the backend's TLS certificate: SHA-256 of its DER encoding, in hex")
	_ = cmd.MarkFlagRequired("backend-url") // the flag exists: can't fail
	return cmd
}

// findModel returns the catalog model with the given ID.
func findModel(load catalogLoader, id string) (catalog.Model, error) {
	c, err := load()
	if err != nil {
		return catalog.Model{}, err
	}
	for _, m := range c.Models {
		if m.ID == id {
			return m, nil
		}
	}
	return catalog.Model{}, fmt.Errorf("model %q is not in the catalog (vramless models list)", id)
}

// servedName returns the name the gateway lists for a catalog model: its
// served_name, or its ID when it has none.
func servedName(m catalog.Model) string {
	if m.ServedName != "" {
		return m.ServedName
	}
	return m.ID
}

// modelNames are the names a request may use for the model: its served
// name first, then its catalog ID.
func modelNames(m catalog.Model) []string {
	if name := servedName(m); name != m.ID {
		return []string{name, m.ID}
	}
	return []string{m.ID}
}

// serveHTTP serves h on ln until ctx ends, then gives in-flight requests
// grace to finish.
func serveHTTP(ctx context.Context, ln net.Listener, h http.Handler, logger *slog.Logger, grace time.Duration) error {
	srv := &http.Server{
		Handler:           h,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       2 * time.Minute,
		// No read or write timeout: a 1M-token prompt takes a while to
		// send, and answers stream for as long as the model writes.
	}
	errc := make(chan error, 1)
	go func() { errc <- srv.Serve(ln) }()
	select {
	case err := <-errc:
		return fmt.Errorf("gateway: %w", err)
	case <-ctx.Done():
	}
	logger.Info("gateway stopping")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), grace)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		_ = srv.Close() // cut the streams still open; they get an error
	}
	if err := <-errc; !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("gateway: %w", err)
	}
	return nil
}
