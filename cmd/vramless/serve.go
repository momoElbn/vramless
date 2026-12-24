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
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/momoElbn/vramless/internal/api"
	"github.com/momoElbn/vramless/internal/auth"
	"github.com/momoElbn/vramless/internal/awsx"
	"github.com/momoElbn/vramless/internal/backend"
	"github.com/momoElbn/vramless/internal/backend/bedrock"
	"github.com/momoElbn/vramless/internal/backend/openai"
	"github.com/momoElbn/vramless/internal/backend/pool"
	"github.com/momoElbn/vramless/internal/backend/vllm"
	"github.com/momoElbn/vramless/internal/catalog"
	"github.com/momoElbn/vramless/internal/config"
	"github.com/momoElbn/vramless/internal/meter"
	"github.com/momoElbn/vramless/internal/notify"
	"github.com/momoElbn/vramless/internal/openrouter"
	"github.com/momoElbn/vramless/internal/router"
	"github.com/momoElbn/vramless/internal/team"
	"github.com/momoElbn/vramless/internal/telemetry"
	"github.com/momoElbn/vramless/internal/version"
	"github.com/momoElbn/vramless/internal/wake"
	"github.com/momoElbn/vramless/internal/wake/asg"
)

// envAPIKey holds the stack's API key: clients must send it, and the
// gateway sends it to the backend. It is never written to a file or log.
const envAPIKey = "VRAMLESS_API_KEY" //nolint:gosec // G101: the variable's name, not a credential

// shutdownGrace is how long in-flight requests get to finish on Ctrl-C.
const shutdownGrace = 5 * time.Second

// listenFunc opens the gateway's listener; (*net.ListenConfig).Listen in
// the binary.
type listenFunc func(ctx context.Context, network, addr string) (net.Listener, error)

func newServeCmd(load catalogLoader, listen listenFunc, env cloudEnv) *cobra.Command {
	var backendURL, certSHA256, envFile, logFile string
	cmd := &cobra.Command{
		Use:   "serve",
		Short: "Run the OpenAI-compatible gateway in the foreground",
		Long: `Run the OpenAI-compatible gateway in the foreground, on the current stack's
gateway.listen address (127.0.0.1:4141 by default). Ctrl-C stops it.
"vramless up" runs it for you as a user service.

Every /v1/* request must send the stack's API key as
"Authorization: Bearer <key>", and the gateway sends it to the backend. The key
is VRAMLESS_API_KEY, or else the one in SSM.

The gateway serves the stack that "vramless up" deployed: it wakes the GPU when
a request arrives, follows it, and keeps its security group open to this
machine's public address. It needs AWS credentials.

With --backend-url it forwards to that OpenAI-compatible base URL instead, such
as http://127.0.0.1:8000/v1 for a local vLLM, which it treats as always ready.
No AWS is used and VRAMLESS_API_KEY must be set. --backend-cert-sha256 pins
that backend's TLS certificate (the SHA-256 of its DER encoding, in hex)
instead of checking it against CAs.

While the GPU is off, starting, being reclaimed or full, the stack's frontier
model on Bedrock answers (its fallback, Amazon Ergo 1.0 by default), through the
inference profile its routing picks. In hybrid mode the gateway also serves
the hybrid model, vramless/<hybrid>, which opencode's plan agent asks for: it
always answers from the frontier provider and never wakes the GPU. With
--backend-url there is no fallback and no hybrid model.

Every completion request is recorded in ~/.vramless/usage.db (see
"vramless cost"). Logs are JSON lines on stderr. GET /healthz and GET /metrics
(Prometheus) need no key. Set telemetry.otlp_endpoint in the config (an
OTLP/HTTP base URL, such as http://127.0.0.1:4318) to export one trace span per
request.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			logOut := cmd.ErrOrStderr()
			if logFile != "" {
				// A service has no terminal: the log, and the error that stops the
				// gateway, go to the file.
				f, err := openLogFile(logFile)
				if err != nil {
					return err
				}
				defer f.Close()
				cmd.SetErr(f)
				logOut = f
				hideConsole()
			}
			if envFile != "" {
				if err := applyEnvFile(envFile); err != nil {
					return err
				}
			}
			key := os.Getenv(envAPIKey)
			local := backendURL != ""
			switch {
			case certSHA256 != "" && !local:
				return errors.New("--backend-cert-sha256 pins the certificate of --backend-url: give both")
			case local && key == "":
				_, err := auth.NewSolo(key)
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
			noGPU := stack.NoGPU()
			var model catalog.Model // the GPU's; none for a frontier-only stack
			if noGPU && local {
				return errors.New("stack has gpu: off, so there is no GPU backend for --backend-url to replace")
			}
			if !noGPU {
				if model, err = findModel(load, stack.Model); err != nil {
					return fmt.Errorf("stack %q: %w", stackName, err)
				}
			}
			logger := telemetry.NewLogger(logOut, slog.LevelInfo)
			// The backend is the URL given, started by hand, or the stack's GPU.
			var (
				b        backend.Backend
				states   wake.StateSource = wake.Static(wake.Ready)
				gpu      *asg.Source
				clients  *awsx.Clients
				frontier backend.Backend // nil: no fallback
				// frontierName is the frontier backend's name: bedrock,
				// openrouter or api.
				frontierName string
				hybrid       backend.Backend // nil: hybrid mode off
				hybridName   string
			)
			if local {
				if b, err = vllm.New(vllm.Config{BaseURL: backendURL, APIKey: key, CertSHA256: certSHA256}); err != nil {
					return err
				}
			} else {
				if clients, err = env.aws(cmd.Context(), stack.Region); err != nil {
					return err
				}
				// A user service can't inherit the shell's environment.
				if key == "" {
					key, err = awsx.ReadAPIKey(cmd.Context(), clients.SSM, stackName)
					if errors.Is(err, awsx.ErrNotFound) {
						return fmt.Errorf("stack %q isn't deployed in %s: run `vramless up` (%w)", stackName, stack.Region, err)
					}
					if err != nil {
						return err
					}
				}
			}
			clientAuth, err := auth.NewSolo(key)
			if err != nil {
				return fmt.Errorf("gateway: %w", err)
			}
			dbPath, err := meter.DefaultPath()
			if err != nil {
				return err
			}
			usage, err := meter.OpenSQLite(dbPath)
			if err != nil {
				return fmt.Errorf("usage database: %w", err)
			}
			defer usage.Close()
			// Team mode (Phase 12): when this machine has joined a team, record
			// its requests to the team's table as this member's usage too, and
			// keep the membership alive. The agent and the GPU are unchanged:
			// this is the only thing a shared stack adds to the gateway.
			var teamStore team.Store
			if !local && stack.IsTeam() && stack.Team != nil && clients != nil {
				teamStore = team.NewDynamo(clients.DynamoDB, awsx.TeamTableName(stackName))
				defer teamStore.Close()
			}
			var recorder api.Recorder = usage
			if teamStore != nil {
				recorder = &teamMeter{inner: usage, store: teamStore, user: stack.Team.User, logger: logger}
			}
			switch {
			case !local && noGPU:
				// The frontier model answers everything: the router gets it
				// as the model it serves, with no GPU behind it.
				if hybrid, hybridName, err = frontierBackend(cmd.Context(), load, cfg, stackName, stack, clients, logger); err != nil {
					return err
				}
				b, states = nil, nil
			case !local:
				uptime := &uptimeRecorder{store: usage, stack: stackName, clients: clients, logger: logger, now: env.now}
				if gpu, err = asg.New(asg.Config{
					ASG: clients.ASG, EC2: clients.EC2, SSM: clients.SSM, Stack: stackName,
					Port: env.agentPort, Fast: env.timing.fast, Slow: env.timing.slow,
					Logger: logger, OnInstances: uptime.record,
				}); err != nil {
					return err
				}
				b, states = gpu.Backend(key), gpu
				if stack.Fallback != config.FallbackOff {
					if frontier, frontierName, err = frontierBackend(cmd.Context(), load, cfg, stackName, stack, clients, logger); err != nil {
						return err
					}
				}
				if stack.Hybrid != config.HybridOff {
					if hybrid, hybridName, err = hybridBackend(cmd.Context(), load, cfg, stackName, stack, clients, logger); err != nil {
						return err
					}
				}
			}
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
			var served, hybridModels []string
			var routerModels []string
			var maxConcurrency int
			switch {
			case noGPU:
				hybridModels = []string{hybridServedName(stack.Fallback)}
				served = hybridModels
				routerModels = []string{}
			default:
				served = []string{servedName(model)}
				routerModels = modelNames(model)
				maxConcurrency = model.MaxConcurrency
				if hybrid != nil {
					hybridModels = []string{hybridServedName(stack.Hybrid)}
					served = append(served, hybridModels...)
				}
			}
			rt, err := router.New(router.Config{
				GPU:            b,
				Fallback:       frontier,
				FallbackName:   frontierName,
				Hybrid:         hybrid,
				HybridModels:   hybridModels,
				HybridName:     hybridName,
				Explain:        explainRefusal,
				Classify:       openrouter.Refusal,
				States:         states,
				Models:         routerModels,
				ColdPolicy:     stack.ColdPolicy,
				WaitTimeout:    time.Duration(stack.WaitTimeout),
				MaxConcurrency: maxConcurrency,
				Logger:         logger,
			})
			if err != nil {
				return err
			}
			defer rt.Close()
			// The gateway watches the GPU long after up returned. When the
			// fallback answered while it was starting (or being replaced),
			// the next READY tells the user that new requests moved to it.
			handover := notify.NewHandover(notify.New(env.goos, env.notifyRun), logger, frontierProviderLabel(frontierName))
			h, err := api.New(api.Config{
				Router:     rt,
				Auth:       clientAuth,
				Models:     served,
				Logger:     logger,
				SessionGap: time.Duration(stack.SessionGap),
				Stack:      stackName,
				Version:    version.Get().Version,
				Meter:      recorder,
				Metrics:    telemetry.NewMetrics(),
				Tracer:     tracer,
				OnFallback: handover.FallbackUsed,
			})
			if err != nil {
				return err
			}
			ln, err := listen(cmd.Context(), "tcp", stack.Gateway.Listen)
			if err != nil {
				return fmt.Errorf("gateway: %w", err)
			}
			target := backendURL
			switch {
			case noGPU:
				target = "frontier model " + stack.Fallback + ", no GPU"
			case !local:
				target = awsx.GroupName(stackName) + " in " + stack.Region
			}
			logger.Info("gateway listening",
				slog.String("url", "http://"+ln.Addr().String()+"/v1"),
				slog.String("stack", stackName),
				slog.String("backend", target),
				slog.Bool("cert_pinned", certSHA256 != ""),
				slog.String("usage_db", dbPath),
				slog.Bool("tracing", stack.Telemetry.OTLPEndpoint != ""))

			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
			defer stop()
			if gpu != nil {
				// Looked at once before serving, so that a running GPU is
				// used from the first request. A failure is retried by Run.
				if _, err := gpu.Poll(ctx); err != nil {
					logger.Warn("check the GPU", slog.String("error", err.Error()))
				}
				updater := &awsx.Updater{
					EC2: clients.EC2, Stack: stackName, IP: env.publicIP, Logger: logger,
					Tags: awsx.Tags(stackName, releaseVersion()), Interval: env.timing.ip,
					// The connections to the instance were made from the old
					// network's address.
					OnChange: gpu.NetworkChanged,
				}
				if teamStore != nil {
					updater.Allowed = teamAddresses(teamStore, stack.Team.User, env.now)
				}
				var wg sync.WaitGroup
				defer wg.Wait()
				defer stop()
				wg.Add(3)
				go func() { defer wg.Done(); gpu.Run(ctx) }()
				go func() { defer wg.Done(); handover.Watch(ctx, gpu) }()
				go func() {
					defer wg.Done()
					if teamStore == nil && onATeam(ctx, clients, stack.Region, stackName) {
						logger.Warn("the stack is a team's and this computer isn't on it: run `vramless up --tier team`", slog.String("stack", stackName))
						return
					}
					updater.Run(ctx)
				}()
			}
			// The team side of the gateway (Phase 12): keep this member's
			// membership alive, and tell the person when a team GPU appears in
			// their account. Both are best effort and never block serving.
			if teamStore != nil || clients != nil {
				var wg sync.WaitGroup
				defer wg.Wait()
				defer stop() // also when serving fails, or the wait never ends
				if teamStore != nil {
					wg.Add(1)
					go func() {
						defer wg.Done()
						runTeamHeartbeat(ctx, teamStore, stack.Team.User, logger, teamHeartbeatInterval)
					}()
				}
				if clients != nil && !stack.IsTeam() {
					wg.Add(1)
					go func() {
						defer wg.Done()
						runTeamInvites(ctx, clients, stack.Region, stackName, notify.New(env.goos, env.notifyRun), logger, teamInviteInterval)
					}()
				}
			}
			return serveHTTP(ctx, ln, h, logger, shutdownGrace)
		},
	}
	cmd.Flags().StringVar(&backendURL, "backend-url", "", "forward requests to this OpenAI-compatible base URL, ending in /v1, instead of the stack's GPU")
	cmd.Flags().StringVar(&certSHA256, "backend-cert-sha256", "", "pin the backend's TLS certificate: SHA-256 of its DER encoding, in hex")
	// What a Windows Scheduled Task needs instead of an environment and a redirection
	// (internal/service); `vramless up` sets them, so they stay out of --help.
	cmd.Flags().StringVar(&envFile, "env-file", "", "set the variables in this KEY=VALUE file before starting")
	cmd.Flags().StringVar(&logFile, "log-file", "", "append the log to this file instead of writing it to stderr")
	_ = cmd.Flags().MarkHidden("env-file")
	_ = cmd.Flags().MarkHidden("log-file")
	return cmd
}

// frontierProviderLabel names where the fallback runs for a notification.
// Empty (a stack with no fallback, or --backend-url) means a generic one.
func frontierProviderLabel(name string) string {
	switch name {
	case "bedrock":
		return "Amazon Bedrock"
	case "openrouter":
		return "OpenRouter"
	case "api":
		return "your API"
	}
	return ""
}

// findModel returns the catalog model with the given ID, or the variant that
// lists it in legacy_ids: a stack configured by an older Vramless keeps its
// model.
func findModel(load catalogLoader, id string) (catalog.Model, error) {
	c, err := load()
	if err != nil {
		return catalog.Model{}, err
	}
	if m, ok := c.Find(id); ok {
		return m, nil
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

// frontierBackend is the stack's frontier model, in a pool with its backups
// (D22): the pool moves a refused request on to the next model, and retries
// for a short while once they all refused. The fallback is the person's
// own API when it names one, else the catalog's model through the stack's
// provider (OpenRouter, or Bedrock through the inference profile its
// routing picks). It returns the backend's name for the router.
func frontierBackend(ctx context.Context, load catalogLoader, cfg *config.Config, stackName string, stack config.Stack,
	clients *awsx.Clients, logger *slog.Logger) (backend.Backend, string, error) {
	first, name, err := frontierModel(ctx, load, cfg, stackName, stack, stack.Fallback, "fallback", clients, logger)
	if err != nil {
		return nil, "", err
	}
	members := []pool.Member{{Name: stack.Fallback, Backend: first}}
	if len(stack.Backups) > 0 {
		cat, err := load()
		if err != nil {
			return nil, "", err
		}
		bs, err := backupRoutes(cat, stack)
		if err != nil {
			return nil, "", err
		}
		for _, b := range bs {
			bb, err := bedrock.New(bedrock.Config{Client: clients.Bedrock, Model: b.Fallback, ProfileID: b.Route.ProfileID, Region: b.Route.Region, Credentials: clients.Credentials, Logger: logger})
			if err != nil {
				return nil, "", err
			}
			members = append(members, pool.Member{Name: b.Name, Backend: bb})
			logger.Info("backup", slog.String("model", b.Name), slog.String("profile", b.Route.ProfileID), slog.String("region", b.Route.Region))
		}
	}
	p, err := pool.New(pool.Config{Members: members, Logger: logger})
	if err != nil {
		return nil, "", err
	}
	return p, name, nil
}

// hybridBackend is the stack's hybrid model (Phase 10B), in a pool of its
// own: the pool retries it for a short while when it is busy, and never
// moves a planning request to another model.
func hybridBackend(ctx context.Context, load catalogLoader, cfg *config.Config, stackName string, stack config.Stack,
	clients *awsx.Clients, logger *slog.Logger) (backend.Backend, string, error) {
	cat, err := load()
	if err != nil {
		return nil, "", err
	}
	if _, err := resolveHybrid(cat, cfg, stack); err != nil {
		return nil, "", err
	}
	b, name, err := frontierModel(ctx, load, cfg, stackName, stack, stack.Hybrid, "hybrid", clients, logger)
	if err != nil {
		return nil, "", err
	}
	p, err := pool.New(pool.Config{Members: []pool.Member{{Name: stack.Hybrid, Backend: b}}, Logger: logger})
	if err != nil {
		return nil, "", err
	}
	return p, name, nil
}

// explainRefusal says what a provider's refusal means and what fixes it.
func explainRefusal(cause string) string {
	what, fix := openrouter.CauseText(cause)
	if fix == "" {
		return what
	}
	return what + "; " + fix
}

// frontierModel is one frontier model of the stack alone: name is its
// fallback or its hybrid model (role says which, for the log), the
// person's API of that name or the catalog's model through the stack's
// provider.
func frontierModel(ctx context.Context, load catalogLoader, cfg *config.Config, stackName string, stack config.Stack,
	name, role string, clients *awsx.Clients, logger *slog.Logger) (backend.Backend, string, error) {
	if a, ok := cfg.APIs[name]; ok {
		key, err := awsx.ReadSecret(ctx, clients.SSM, awsx.ProviderAPIKeyParam(stackName, name))
		if err != nil {
			return nil, "", fmt.Errorf("the key of API %s: %w; run `vramless init` to store it again", name, err)
		}
		b, err := openai.New(openai.Config{BaseURL: a.BaseURL, APIKey: key, Model: a.Model})
		if err != nil {
			return nil, "", err
		}
		logger.Info(role, slog.String("api", name), slog.String("model", a.Model), slog.String("location", a.Location))
		return b, meter.BackendAPI, nil
	}
	cat, err := load()
	if err != nil {
		return nil, "", err
	}
	if stack.Provider == config.ProviderOpenRouter {
		fb, ok := cat.Fallbacks[name]
		if !ok || !fb.OnOpenRouter() {
			return nil, "", fmt.Errorf("%s %q isn't offered through OpenRouter: use %s, an API of yours, or off", role, name, strings.Join(cat.OnOpenRouter(), ", "))
		}
		key, err := awsx.ReadSecret(ctx, clients.SSM, awsx.OpenRouterKeyParam(stackName))
		if errors.Is(err, awsx.ErrNotFound) {
			return nil, "", fmt.Errorf("stack %q has no OpenRouter key: run `vramless init` to connect OpenRouter (%w)", stackName, err)
		}
		if err != nil {
			return nil, "", err
		}
		b, err := openai.New(openai.Config{BaseURL: openrouter.BaseURL, APIKey: key, Model: fb.OpenRouter, OpenRouter: true})
		if err != nil {
			return nil, "", err
		}
		logger.Info(role, slog.String("model", name), slog.String("openrouter", fb.OpenRouter))
		return b, meter.BackendOpenRouter, nil
	}
	s := stack
	s.Fallback = name
	fb, route, err := frontierRoute(cat, s)
	if err != nil {
		return nil, "", err
	}
	// A model called in another Region (call_in, D23) is called there.
	b, err := bedrock.New(bedrock.Config{Client: clients.Bedrock, Model: fb, ProfileID: route.ProfileID, Region: route.Region, Credentials: clients.Credentials, Logger: logger})
	if err != nil {
		return nil, "", err
	}
	logger.Info(role, slog.String("model", name), slog.String("profile", route.ProfileID), slog.String("region", route.Region))
	return b, meter.BackendBedrock, nil
}
