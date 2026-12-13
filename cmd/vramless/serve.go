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
	"github.com/momoElbn/vramless/internal/backend/vllm"
	"github.com/momoElbn/vramless/internal/config"
)

// envAPIKey holds the key sent to the backend. It is never written to a
// file or log.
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

For now the gateway forwards every request to --backend-url, any
OpenAI-compatible base URL such as http://127.0.0.1:8000/v1 for a local
vLLM. If VRAMLESS_API_KEY is set, it is sent to the backend as a bearer
key. --backend-cert-sha256 pins the backend's TLS certificate (the SHA-256
of its DER encoding, in hex) instead of checking it against CAs.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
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
			model, err := servedName(load, stack.Model)
			if err != nil {
				return fmt.Errorf("stack %q: %w", stackName, err)
			}
			b, err := vllm.New(vllm.Config{BaseURL: backendURL, APIKey: os.Getenv(envAPIKey), CertSHA256: certSHA256})
			if err != nil {
				return err
			}
			logger := slog.New(slog.NewTextHandler(cmd.ErrOrStderr(), nil))
			h, err := api.New(api.Config{Backend: b, Models: []string{model}, Logger: logger})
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
				slog.Bool("cert_pinned", certSHA256 != ""))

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

// servedName returns the name the gateway lists for a catalog model: its
// served_name, or its ID when it has none.
func servedName(load catalogLoader, id string) (string, error) {
	c, err := load()
	if err != nil {
		return "", err
	}
	for _, m := range c.Models {
		if m.ID == id {
			if m.ServedName != "" {
				return m.ServedName, nil
			}
			return m.ID, nil
		}
	}
	return "", fmt.Errorf("model %q is not in the catalog (vramless models list)", id)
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
