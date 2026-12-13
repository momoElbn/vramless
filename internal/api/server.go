// Package api is the gateway's OpenAI-compatible HTTP API (PLAN.md,
// Contracts: Gateway HTTP API): POST /v1/chat/completions, POST
// /v1/completions and GET /v1/models.
package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/momoElbn/vramless/internal/backend"
)

// DefaultMaxRequestBytes bounds a request body when Config.MaxRequestBytes
// is zero. It leaves room for a full 1M-token prompt with tool definitions.
const DefaultMaxRequestBytes = 64 << 20

// Config is what the server needs.
type Config struct {
	// Backend answers completion requests.
	Backend backend.Backend
	// Models are the model IDs that GET /v1/models lists.
	Models []string
	// Logger gets one line per request. Nil means slog.Default().
	Logger *slog.Logger
	// MaxRequestBytes bounds a request body. Zero means
	// DefaultMaxRequestBytes.
	MaxRequestBytes int64
}

// Server is the gateway's HTTP handler.
type Server struct {
	backend  backend.Backend
	models   []string
	log      *slog.Logger
	maxBytes int64
	mux      *http.ServeMux
}

// New returns a Server.
func New(cfg Config) (*Server, error) {
	if cfg.Backend == nil {
		return nil, errors.New("api: no backend")
	}
	s := &Server{
		backend:  cfg.Backend,
		models:   append([]string(nil), cfg.Models...),
		log:      cfg.Logger,
		maxBytes: cfg.MaxRequestBytes,
		mux:      http.NewServeMux(),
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
	s.mux.ServeHTTP(rec, r)
}

// completion handles POST /v1/chat/completions and /v1/completions.
func (s *Server) completion(path string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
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
		annotate(w, slog.String("model", req.Model), slog.Bool("stream", req.Stream))

		st, err := s.backend.Chat(r.Context(), req)
		if err != nil {
			if r.Context().Err() != nil {
				annotate(w, slog.String("outcome", "client went away"))
				return
			}
			annotate(w, logError(err))
			writeBackendError(w, err)
			return
		}
		defer st.Close()
		relay(w, r, st)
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
