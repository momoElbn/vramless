package agent

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/momoElbn/vramless/internal/auth"
)

// stateHeader tells the gateway why a 503 came.
const stateHeader = "X-Vramless-State"

// retryAfter is the Retry-After of a 503, in seconds.
const retryAfter = "5"

// Health is the body of GET /healthz (PLAN.md, Contracts: Agent API).
type Health struct {
	State    State  `json:"state"`
	Inflight int    `json:"inflight"`
	Model    string `json:"model"`
	UptimeS  int64  `json:"uptime_s"` // since the instance was launched
	Boot     Boot   `json:"boot"`
	// Mirror is how much of the weights the agent has copied into the bucket
	// so far; null when no copy is running (done, or not needed).
	Mirror *Progress `json:"mirror"`
	// Copy is how much of the model the agent has copied from the bucket to
	// the instance's disk, for an engine that reads local files (llama.cpp);
	// null when no copy is running.
	Copy *Progress `json:"copy"`
	// EngineExits says the engine has exited with a failure, and how often;
	// null when it hasn't. A crash-looping engine looks like a slow load
	// otherwise: systemd restarts it every few seconds.
	EngineExits *EngineExits `json:"engine_exits"`
}

// EngineExits is how the engine has failed since the instance started.
type EngineExits struct {
	// Count is the failed exits, from vramless-engine's unit.
	Count int `json:"count"`
	// Status is the last exit's status or signal, as systemd reports it.
	Status string `json:"status"`
	// Last is the last lines the engine wrote before it exited.
	Last string `json:"last"`
}

// Boot is when each step of the instance's boot happened; null until it has.
type Boot struct {
	Launch  *time.Time `json:"launch"`
	Agent   *time.Time `json:"agent"`
	Image   *time.Time `json:"image"`
	Weights *time.Time `json:"weights"`
	Ready   *time.Time `json:"ready"`
}

// handler serves the agent's API.
func (a *Agent) handler(clientAuth *auth.Solo, vllm *url.URL) http.Handler {
	proxy := &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(vllm)
			// The engine runs on loopback: the client's key stops here, and
			// the engine's own, if it takes one, goes instead.
			pr.Out.Header.Del("Authorization")
			a.engineAuth(pr.Out)
		},
		Transport:     a.transport,
		FlushInterval: -1, // every event leaves as soon as it arrives
		ErrorLog:      slog.NewLogLogger(a.logger.Handler(), slog.LevelWarn),
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			if r.Context().Err() != nil {
				return // the client left
			}
			a.logger.Warn("vLLM request failed", slog.String("error", err.Error()))
			writeError(w, http.StatusBadGateway, "backend_error", "vLLM did not answer")
		},
	}
	authed := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if err := clientAuth.Check(r); err != nil {
				w.Header().Set("WWW-Authenticate", "Bearer")
				writeError(w, http.StatusUnauthorized, "invalid_api_key", err.Error())
				return
			}
			next.ServeHTTP(w, r)
		})
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", a.serveHealth)
	mux.Handle("GET /agent/metrics", authed(http.HandlerFunc(a.serveMetrics)))
	mux.Handle("/v1/", authed(a.serveProxy(proxy)))
	return mux
}

func (a *Agent) serveProxy(proxy http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Only completions restart the idle clock: a health check that
		// lists the models must not keep the instance on.
		release, state := a.life.admit(r.Method == http.MethodPost)
		if release == nil {
			a.metrics.requests.WithLabelValues(strconv.Itoa(http.StatusServiceUnavailable)).Inc()
			w.Header().Set(stateHeader, string(state))
			w.Header().Set("Retry-After", retryAfter)
			writeError(w, http.StatusServiceUnavailable, "gpu_unavailable", "the GPU is "+string(state))
			return
		}
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		// Deferred: the proxy panics with http.ErrAbortHandler when an
		// answer breaks midway.
		defer func() {
			release()
			a.metrics.requests.WithLabelValues(strconv.Itoa(rec.status)).Inc()
		}()
		proxy.ServeHTTP(rec, r)
	})
}

func (a *Agent) serveHealth(w http.ResponseWriter, _ *http.Request) {
	state, inflight := a.life.snapshot()
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	// The client may have gone; there is nothing else to do about it.
	_ = json.NewEncoder(w).Encode(Health{
		State:       state,
		Inflight:    inflight,
		Model:       a.cfg.Model,
		UptimeS:     int64(a.now().Sub(a.life.launch) / time.Second),
		Boot:        a.bootTimes(),
		Mirror:      a.mirror.progress.snapshot(),
		Copy:        a.copy.progress.snapshot(),
		EngineExits: a.engineExits(),
	})
}

// serveMetrics writes the agent's series followed by vLLM's. The names can't
// clash: the agent's all start with vramless_agent_.
func (a *Agent) serveMetrics(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	if err := a.metrics.write(w); err != nil {
		a.logger.Warn("write metrics", slog.String("error", err.Error()))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), healthTimeout)
	defer cancel()
	body, err := a.getVLLM(ctx, "/metrics")
	if err != nil {
		return // vLLM isn't up: the agent's series are the answer
	}
	defer body.Close()
	_, _ = io.Copy(w, body) // as above
}

// getVLLM asks vLLM for path and returns the body of a 200.
func (a *Agent) getVLLM(ctx context.Context, path string) (io.ReadCloser, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.vllmURL+path, nil)
	if err != nil {
		return nil, err
	}
	// Strata's /metrics is JSON unless Prometheus' text is asked for; vLLM
	// and llama.cpp send the text anyway.
	req.Header.Set("Accept", "text/plain; version=0.0.4")
	a.engineAuth(req)
	resp, err := a.transport.RoundTrip(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		_ = resp.Body.Close()
		return nil, errors.New("vLLM answered " + resp.Status)
	}
	return resp.Body, nil
}

// engineAuth adds the engine's key to a request for it, when it takes one.
// The file is read each time: the engine's script makes it once the agent
// runs, and it is small.
func (a *Agent) engineAuth(r *http.Request) {
	if a.cfg.EngineKeyFile == "" {
		return
	}
	key, err := os.ReadFile(a.cfg.EngineKeyFile)
	if err != nil {
		return // not made yet: the engine isn't started either
	}
	if k := strings.TrimSpace(string(key)); k != "" {
		r.Header.Set("Authorization", "Bearer "+k)
	}
}

// writeError sends an OpenAI error JSON.
func writeError(w http.ResponseWriter, status int, code, msg string) {
	typ := "server_error"
	if status == http.StatusUnauthorized {
		typ = "authentication_error"
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	// The client may have gone; there is nothing else to do about it.
	_ = json.NewEncoder(w).Encode(map[string]any{
		"error": map[string]any{"message": msg, "type": typ, "param": nil, "code": code},
	})
}

// statusRecorder remembers the status of a proxied answer.
type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(status int) {
	if status >= 200 { // not an informational response
		r.status = status
	}
	r.ResponseWriter.WriteHeader(status)
}

// Unwrap lets http.ResponseController reach Flush.
func (r *statusRecorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }
