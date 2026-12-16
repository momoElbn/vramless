// Package openai is the Backend for a frontier model behind an
// OpenAI-compatible API (PLAN.md, Phase 10A): OpenRouter, or the person's
// own endpoint. It uses the vllm backend's HTTP and SSE code with the
// system's certificate checks, renames the model both ways, and, for
// OpenRouter, asks only for providers that keep nothing and don't collect
// data.
package openai

import (
	"bytes"
	"context"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/momoElbn/vramless/internal/backend"
	"github.com/momoElbn/vramless/internal/backend/vllm"
)

// maxBody bounds a non-streamed answer, which is read whole to rename its
// model.
const maxBody = 32 << 20

// Config says where the API is and which model to ask for.
type Config struct {
	// BaseURL is the API's OpenAI base URL, https://…/v1.
	BaseURL string
	// APIKey is the provider's key, sent only to BaseURL.
	APIKey string
	// Model is the provider's name for the model; the client's name is set
	// back on every answer.
	Model string
	// OpenRouter adds OpenRouter's provider filter to every request:
	// zero retention, no data collection, and only providers that take all
	// of the request's parameters.
	OpenRouter bool
	// RootCAs replaces the system's CAs; nil keeps them (tests set it).
	RootCAs *x509.CertPool
}

// Backend sends requests to an OpenAI-compatible API.
type Backend struct {
	inner      *vllm.Backend
	model      string
	openRouter bool
}

var _ backend.Backend = (*Backend)(nil)

// New checks cfg and returns a Backend.
func New(cfg Config) (*Backend, error) {
	u, err := url.Parse(cfg.BaseURL)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return nil, fmt.Errorf("frontier API %q: want an https:// base URL", cfg.BaseURL)
	}
	if cfg.APIKey == "" {
		return nil, errors.New("frontier API: no key")
	}
	if strings.TrimSpace(cfg.Model) == "" {
		return nil, errors.New("frontier API: no model")
	}
	// No CertSHA256: the system's CAs check the provider's certificate.
	inner, err := vllm.New(vllm.Config{BaseURL: cfg.BaseURL, APIKey: cfg.APIKey, RootCAs: cfg.RootCAs})
	if err != nil {
		return nil, err
	}
	return &Backend{inner: inner, model: cfg.Model, openRouter: cfg.OpenRouter}, nil
}

// ProviderFilter is what every OpenRouter request asks of the provider
// (VRAMLESS.md §6): zero data retention, no data collection, every
// parameter honoured. A request no provider can serve that way fails rather
// than going elsewhere.
var ProviderFilter = map[string]any{"zdr": true, "data_collection": "deny", "require_parameters": true}

// Chat sends req with the provider's model name.
func (b *Backend) Chat(ctx context.Context, req *backend.Request) (backend.Stream, error) {
	body, err := b.rewriteRequest(req.Body)
	if err != nil {
		return nil, err
	}
	r := *req
	r.Body = body
	st, err := b.inner.Chat(ctx, &r)
	var he *backend.HTTPError
	if errors.As(err, &he) && (he.StatusCode == http.StatusUnauthorized || he.StatusCode == http.StatusForbidden) {
		// The provider refused Vramless's key: opencode would take a 401 for
		// its own key, so it gets a 502 that says whose key it is.
		return nil, &backend.HTTPError{StatusCode: http.StatusBadGateway,
			Body: []byte(`{"error":{"message":"the frontier provider refused the key Vramless has for it (HTTP ` + strconv.Itoa(he.StatusCode) + `): run vramless init to connect it again","type":"provider_auth"}}`)}
	}
	if err != nil {
		return nil, err
	}
	if backend.IsEventStream(st.ContentType()) {
		return &events{Stream: st, model: req.Model}, nil
	}
	return &whole{Stream: st, model: req.Model}, nil
}

// Health lists the API's models.
func (b *Backend) Health(ctx context.Context) error { return b.inner.Health(ctx) }

// CloseIdleConnections drops the connections kept for reuse.
func (b *Backend) CloseIdleConnections() { b.inner.CloseIdleConnections() }

func (b *Backend) rewriteRequest(body []byte) ([]byte, error) {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(body, &m); err != nil {
		return nil, fmt.Errorf("frontier API: the request isn't a JSON object: %w", err)
	}
	model, err := json.Marshal(b.model)
	if err != nil {
		return nil, err
	}
	m["model"] = model
	if b.openRouter {
		f, err := json.Marshal(ProviderFilter)
		if err != nil {
			return nil, err
		}
		m["provider"] = f // a client's own provider field never loosens the filter
	}
	out, err := json.Marshal(m)
	if err != nil {
		return nil, fmt.Errorf("frontier API: %w", err)
	}
	return out, nil
}

// rewriteAnswer sets the client's model name on an answer object and turns
// OpenRouter's reasoning field into reasoning_content, the field the
// gateway's other backends stream; reasoning_details is dropped.
func rewriteAnswer(obj []byte, model string) []byte {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(obj, &m); err != nil {
		return obj // not an object: passed on as it is
	}
	if _, ok := m["model"]; ok {
		if v, err := json.Marshal(model); err == nil {
			m["model"] = v
		}
	}
	if raw, ok := m["choices"]; ok {
		var choices []map[string]json.RawMessage
		if json.Unmarshal(raw, &choices) == nil {
			for _, c := range choices {
				for _, k := range []string{"delta", "message"} {
					if part, ok := c[k]; ok {
						c[k] = renameReasoning(part)
					}
				}
			}
			if v, err := json.Marshal(choices); err == nil {
				m["choices"] = v
			}
		}
	}
	out, err := json.Marshal(m)
	if err != nil {
		return obj
	}
	return out
}

func renameReasoning(part json.RawMessage) json.RawMessage {
	var p map[string]json.RawMessage
	if json.Unmarshal(part, &p) != nil {
		return part
	}
	if r, ok := p["reasoning"]; ok {
		if _, has := p["reasoning_content"]; !has && string(r) != "null" {
			p["reasoning_content"] = r
		}
		delete(p, "reasoning")
	}
	delete(p, "reasoning_details")
	out, err := json.Marshal(p)
	if err != nil {
		return part
	}
	return out
}

// events renames the model in each SSE event.
type events struct {
	backend.Stream
	model string
}

func (s *events) Next() ([]byte, error) {
	ev, err := s.Stream.Next()
	if err != nil {
		return ev, err
	}
	data, ok := backend.EventData(ev)
	if !ok || !bytes.HasPrefix(bytes.TrimSpace(data), []byte("{")) {
		return ev, nil // a comment, [DONE], or not JSON
	}
	return append(append([]byte("data: "), rewriteAnswer(data, s.model)...), '\n', '\n'), nil
}

// whole reads a non-streamed answer whole, then renames its model.
type whole struct {
	backend.Stream
	model string
	done  bool
}

func (s *whole) Next() ([]byte, error) {
	if s.done {
		return nil, io.EOF
	}
	s.done = true
	var buf bytes.Buffer
	for {
		part, err := s.Stream.Next()
		buf.Write(part)
		if buf.Len() > maxBody {
			return nil, fmt.Errorf("frontier API: the answer is over %d MiB", maxBody>>20)
		}
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
	}
	if buf.Len() == 0 {
		return nil, io.EOF
	}
	return rewriteAnswer(buf.Bytes(), s.model), nil
}
