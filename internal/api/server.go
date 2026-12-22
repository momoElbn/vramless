// Package api is the gateway's OpenAI-compatible HTTP API (PLAN.md,
// Contracts: Gateway HTTP API): POST /v1/chat/completions, POST
// /v1/completions and GET /v1/models. Every /v1/* request needs the
// client's key; completions go where the router sends them.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/momoElbn/vramless/internal/backend"
	"github.com/momoElbn/vramless/internal/router"
	"github.com/momoElbn/vramless/internal/telemetry"
)

// Response headers (PLAN.md, Contracts: Gateway HTTP API).
const (
	HeaderBackend  = "X-Vramless-Backend"
	HeaderColdWait = "X-Vramless-Cold-Wait-Ms"
	HeaderSession  = "X-Vramless-Session"
)

// Router opens the answer to a completion request; *router.Router in the
// gateway.
type Router interface {
	Open(ctx context.Context, req *backend.Request, keepalive func()) (*router.Answer, error)
}

// Authenticator checks the client's key; *auth.Solo in solo mode.
type Authenticator interface {
	Check(r *http.Request) error
}

// DefaultMaxRequestBytes bounds a request body when Config.MaxRequestBytes
// is zero. It leaves room for a full 1M-token prompt with tool definitions.
const DefaultMaxRequestBytes = 64 << 20

// Config is what the server needs.
type Config struct {
	// Router picks the backend for each completion request. Required.
	Router Router
	// Auth checks every /v1/* request. Required: the gateway never runs
	// open.
	Auth Authenticator
	// Models are the model IDs that GET /v1/models lists: the GPU's, then
	// the hybrid model's when hybrid mode is on.
	Models []string
	// Logger gets one line per request. Nil means slog.Default().
	Logger *slog.Logger
	// MaxRequestBytes bounds a request body. Zero means
	// DefaultMaxRequestBytes.
	MaxRequestBytes int64
	// SessionGap starts a new session after this long without requests.
	// Zero means DefaultSessionGap.
	SessionGap time.Duration
	// Stack is the stack's name, recorded with each request.
	Stack string
	// Version is the gateway's build version, reported by GET /healthz so
	// that `vramless status` can notice a service that still runs an older
	// binary after an upgrade. Empty leaves the field out.
	Version string
	// Meter keeps a usage row for each completion request. Nil means none
	// are kept.
	Meter Recorder
	// Metrics counts requests and serves GET /metrics. Nil means no
	// metrics and no /metrics.
	Metrics *telemetry.Metrics
	// Tracer starts one span per completion request. Nil means no spans.
	Tracer trace.Tracer
	// OnFallback, if set, is called once a fallback answer has started.
	// reason is the router's FallbackReason. A refused fallback that made
	// the request wait for the GPU is not a fallback answer.
	OnFallback func(reason string)
}

// Server is the gateway's HTTP handler.
type Server struct {
	router   Router
	auth     Authenticator
	sessions *sessions
	models   []string
	log      *slog.Logger
	maxBytes int64
	mux      *http.ServeMux

	stack   string
	version string
	meter   Recorder
	metrics *telemetry.Metrics
	tracer  trace.Tracer
	onFall  func(string)
}

// New returns a Server.
func New(cfg Config) (*Server, error) {
	if cfg.Router == nil {
		return nil, errors.New("api: no router")
	}
	if cfg.Auth == nil {
		return nil, errors.New("api: no authenticator")
	}
	s := &Server{
		router:   cfg.Router,
		auth:     cfg.Auth,
		sessions: newSessions(cfg.SessionGap),
		models:   append([]string(nil), cfg.Models...),
		log:      cfg.Logger,
		maxBytes: cfg.MaxRequestBytes,
		mux:      http.NewServeMux(),
		stack:    cfg.Stack,
		version:  cfg.Version,
		meter:    cfg.Meter,
		metrics:  cfg.Metrics,
		tracer:   cfg.Tracer,
		onFall:   cfg.OnFallback,
	}
	if s.tracer == nil {
		s.tracer = telemetry.NoopTracer()
	}
	if s.log == nil {
		s.log = slog.Default()
	}
	if s.maxBytes <= 0 {
		s.maxBytes = DefaultMaxRequestBytes
	}
	s.mux.Handle("/v1/chat/completions", allow(http.MethodPost, s.completion(backend.PathChatCompletions)))
	s.mux.Handle("/v1/completions", allow(http.MethodPost, s.completion(backend.PathCompletions)))
	s.mux.Handle("/v1/models", allow(http.MethodGet, s.listModels))
	s.mux.Handle("/healthz", allow(http.MethodGet, s.healthz))
	if s.metrics != nil {
		// Not under /v1: Prometheus doesn't send the key, and the series
		// hold counts, never prompts or keys.
		s.mux.Handle("/metrics", allow(http.MethodGet, s.metrics.Handler().ServeHTTP))
	}
	s.mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusNotFound, codeNotFound, fmt.Sprintf("no endpoint %s %s", r.Method, r.URL.Path))
	})
	return s, nil
}

// ServeHTTP routes a request and logs it.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	rec := &recorder{ResponseWriter: w}
	defer func() {
		// Also runs when the handler aborts the response with a panic.
		attrs := append([]slog.Attr{
			slog.String("method", r.Method),
			slog.String("path", r.URL.Path),
			slog.Int("status", rec.status),
			slog.Int64("duration_ms", time.Since(start).Milliseconds()),
		}, rec.attrs...)
		s.log.LogAttrs(r.Context(), slog.LevelInfo, "request", attrs...)
	}()
	if r.URL.Path == "/v1" || strings.HasPrefix(r.URL.Path, "/v1/") {
		if err := s.auth.Check(r); err != nil {
			// Before anything else: a request without the key reaches no
			// backend and learns nothing about the gateway.
			annotate(rec, slog.String("error", err.Error()))
			rec.Header().Set("WWW-Authenticate", `Bearer realm="vramless"`)
			writeError(rec, http.StatusUnauthorized, codeInvalidKey, err.Error())
			return
		}
	}
	s.mux.ServeHTTP(rec, r)
}

// completion handles POST /v1/chat/completions and /v1/completions.
func (s *Server) completion(path string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, span := s.tracer.Start(r.Context(), "vramless.completion", trace.WithSpanKind(trace.SpanKindServer),
			trace.WithAttributes(attribute.String("http.request.method", r.Method), attribute.String("url.path", r.URL.Path)))
		r = r.WithContext(ctx)
		c := newCall(time.Now(), span)
		if rec, ok := w.(*recorder); ok {
			rec.call = c
		}
		defer s.finish(w, r, c)

		c.session = s.sessions.id(r)
		w.Header().Set(HeaderSession, c.session)
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, s.maxBytes))
		if err != nil {
			var tooBig *http.MaxBytesError
			if errors.As(err, &tooBig) {
				writeError(w, http.StatusRequestEntityTooLarge, codeTooLarge,
					fmt.Sprintf("the request body is over %d bytes", tooBig.Limit))
				return
			}
			writeError(w, http.StatusBadRequest, codeInvalidRequest, "read the request body: "+err.Error())
			return
		}
		req, err := parseRequest(path, body)
		if err != nil {
			writeError(w, http.StatusBadRequest, codeInvalidRequest, err.Error())
			return
		}
		c.model, c.label, c.stream = req.Model, req.Model, req.Stream
		annotate(w, slog.String("model", req.Model), slog.Bool("stream", req.Stream))

		// While a streamed request waits for the GPU, a comment every 15 s
		// keeps the connection open. The first one sends the status line,
		// so the headers known only later become trailers.
		committed := false
		keepalive := func() {
			if !committed {
				committed = true
				h := w.Header()
				h.Set("Content-Type", backend.ContentTypeEventStream)
				h.Set("Cache-Control", "no-cache")
				w.WriteHeader(http.StatusOK)
			}
			_, _ = io.WriteString(w, ": waiting for the GPU\n\n") // a failed write ends the request's context
			_ = http.NewResponseController(w).Flush()
		}
		ans, err := s.router.Open(r.Context(), req, keepalive)
		if err != nil {
			if r.Context().Err() != nil {
				c.status = statusClientGone
				annotate(w, slog.String("outcome", "client went away"))
				return
			}
			if errors.Is(err, router.ErrUnknownModel) {
				c.label = modelUnknown
			}
			annotate(w, logError(err))
			if committed {
				status, code := routerErrorStatus(err)
				c.status = status
				_, _ = w.Write(streamErrorEvent(status, code, err.Error())) // best effort
				_ = http.NewResponseController(w).Flush()
				return
			}
			writeRouterError(w, err)
			return
		}
		defer ans.Stream.Close()
		c.backend, c.coldWait, c.fallback, c.refused, c.frontier = ans.Backend, ans.ColdWait, ans.FallbackReason, ans.FallbackRefused, ans.FrontierModel

		if ans.FallbackReason != "" && s.onFall != nil {
			s.onFall(ans.FallbackReason)
		}

		attrs := []slog.Attr{slog.String("backend", ans.Backend), slog.Int64("cold_wait_ms", ans.ColdWait.Milliseconds())}
		if ans.FallbackReason != "" {
			attrs = append(attrs, slog.String("fallback_reason", ans.FallbackReason))
		}
		if ans.FallbackRefused != "" {
			attrs = append(attrs, slog.String("fallback_refused", ans.FallbackRefused))
		}
		if ans.FrontierModel != "" {
			attrs = append(attrs, slog.String("frontier_model", ans.FrontierModel))
		}
		if ans.Hybrid {
			attrs = append(attrs, slog.Bool("hybrid", true))
		}
		annotate(w, attrs...)
		prefix := ""
		if committed {
			prefix = http.TrailerPrefix
		}
		w.Header().Set(prefix+HeaderBackend, ans.Backend)
		w.Header().Set(prefix+HeaderColdWait, strconv.FormatInt(ans.ColdWait.Milliseconds(), 10))
		relay(w, r, ans.First, ans.Stream, committed, c)
	}
}

// listModels handles GET /v1/models.
func (s *Server) listModels(w http.ResponseWriter, _ *http.Request) {
	type model struct {
		ID      string `json:"id"`
		Object  string `json:"object"`
		Created int64  `json:"created"`
		OwnedBy string `json:"owned_by"`
	}
	list := struct {
		Object string  `json:"object"`
		Data   []model `json:"data"`
	}{Object: "list", Data: []model{}}
	for _, id := range s.models {
		list.Data = append(list.Data, model{ID: id, Object: "model", OwnedBy: "vramless"})
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(list) // the client may have gone; nothing else to do
}

// healthz handles GET /healthz: the gateway is up, which stack it serves and
// which build runs it. It needs no key, and says nothing about the GPU. A
// gateway older than the version field simply leaves it out.
func (s *Server) healthz(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	body := map[string]string{"status": "ok", "stack": s.stack}
	if s.version != "" {
		body["version"] = s.version
	}
	// The client may have gone; nothing else to do.
	_ = json.NewEncoder(w).Encode(body)
}

// allow answers 405 to any method but method (and HEAD for GET).
func allow(method string, h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != method && (method != http.MethodGet || r.Method != http.MethodHead) {
			w.Header().Set("Allow", method)
			writeError(w, http.StatusMethodNotAllowed, codeMethod, fmt.Sprintf("%s %s: use %s", r.Method, r.URL.Path, method))
			return
		}
		h(w, r)
	}
}

// recorder keeps the status and log attributes of a response.
type recorder struct {
	http.ResponseWriter
	status int
	attrs  []slog.Attr
	call   *call // set by a completion handler
}

func (r *recorder) WriteHeader(code int) {
	if r.status == 0 {
		r.status = code
	}
	r.ResponseWriter.WriteHeader(code)
}

func (r *recorder) Write(p []byte) (int, error) {
	if r.status == 0 {
		r.status = http.StatusOK
	}
	return r.ResponseWriter.Write(p)
}

// Unwrap lets http.ResponseController reach the connection to flush it.
func (r *recorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }

// annotate adds attributes to the request's log line.
func annotate(w http.ResponseWriter, attrs ...slog.Attr) {
	if r, ok := w.(*recorder); ok {
		r.attrs = append(r.attrs, attrs...)
	}
}
