// Package vllm is the Backend for any OpenAI-compatible server: vLLM behind
// vramless-agent on the GPU instance, or a local server for development.
package vllm

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/momoElbn/vramless/internal/backend"
)

// ErrCertMismatch is returned when the server's certificate isn't the
// pinned one.
var ErrCertMismatch = errors.New("the server's TLS certificate does not match the pinned SHA-256")

// maxErrorBody bounds the error body kept from a failed request.
const maxErrorBody = 64 << 10

// readChunk is the most a non-streamed answer returns per Next.
const readChunk = 32 << 10

// Config says where the server is and how to reach it.
type Config struct {
	// BaseURL is the OpenAI base URL, ending in /v1 by convention:
	// https://203.0.113.7/v1, or http://127.0.0.1:8000/v1 for a local
	// server. Request paths such as /chat/completions are appended to it.
	BaseURL string
	// APIKey is sent as "Authorization: Bearer <key>". Empty sends none.
	APIKey string
	// CertSHA256 pins the server's TLS certificate: the SHA-256 of its DER
	// encoding, in hex (upper or lower case, colons allowed). When it is
	// set, the certificate must match it and isn't checked against any CA,
	// which is how the agent's self-signed certificate is trusted. Empty
	// uses the system's CAs.
	CertSHA256 string
	// RootCAs, when set and CertSHA256 isn't, replaces the system's CAs
	// (tests use it to trust their own server).
	RootCAs *x509.CertPool
}

// Backend sends requests to an OpenAI-compatible server.
type Backend struct {
	base   string // BaseURL without a trailing slash
	key    string
	client *http.Client
}

var _ backend.Backend = (*Backend)(nil)

// New checks cfg and returns a Backend.
func New(cfg Config) (*Backend, error) {
	u, err := url.Parse(cfg.BaseURL)
	if err != nil {
		return nil, fmt.Errorf("backend URL: %w", err)
	}
	switch {
	case u.Scheme != "http" && u.Scheme != "https":
		return nil, fmt.Errorf("backend URL %q: want http:// or https://", cfg.BaseURL)
	case u.Host == "":
		return nil, fmt.Errorf("backend URL %q: no host", cfg.BaseURL)
	case u.User != nil:
		return nil, errors.New("backend URL: don't put credentials in the URL; the API key comes from VRAMLESS_API_KEY")
	case u.RawQuery != "" || u.Fragment != "":
		return nil, fmt.Errorf("backend URL %q: no query or fragment allowed", cfg.BaseURL)
	}
	if cfg.APIKey != "" && u.Scheme == "http" && !isLoopback(u.Hostname()) {
		return nil, fmt.Errorf("backend URL %q: refusing to send the API key over plain HTTP to a host that isn't this machine; use https://", cfg.BaseURL)
	}

	transport, ok := http.DefaultTransport.(*http.Transport)
	if !ok {
		return nil, errors.New("http.DefaultTransport is not an *http.Transport")
	}
	transport = transport.Clone()
	// No gzip: a compressed stream can hold events back in the
	// decompressor, and answers are small next to their prompts.
	transport.DisableCompression = true
	// A connection that went dead without a word, such as one from a network
	// this machine left, is found by probes in about half a minute, and the
	// request on it fails, instead of waiting for minutes on a silent socket.
	transport.DialContext = (&net.Dialer{
		Timeout:         30 * time.Second,
		KeepAliveConfig: net.KeepAliveConfig{Enable: true, Idle: keepAliveIdle, Interval: keepAliveInterval, Count: keepAliveProbes},
	}).DialContext
	transport.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: cfg.RootCAs}
	if cfg.CertSHA256 != "" {
		if u.Scheme != "https" {
			return nil, fmt.Errorf("backend URL %q: a pinned certificate needs https://", cfg.BaseURL)
		}
		pin, err := ParseCertSHA256(cfg.CertSHA256)
		if err != nil {
			return nil, err
		}
		transport.TLSClientConfig = PinnedTLS(pin)
	}

	return &Backend{
		base: strings.TrimSuffix(u.String(), "/"),
		key:  cfg.APIKey,
		// No overall timeout: answers stream for as long as the model
		// writes. The request's context ends them.
		client: &http.Client{Transport: transport},
	}, nil
}

// ParseCertSHA256 decodes a certificate fingerprint written in hex, with or
// without colons, in either case.
func ParseCertSHA256(s string) ([sha256.Size]byte, error) {
	var pin [sha256.Size]byte
	b, err := hex.DecodeString(strings.ReplaceAll(strings.TrimSpace(s), ":", ""))
	if err != nil || len(b) != sha256.Size {
		return pin, fmt.Errorf("certificate SHA-256 %q: want %d hex digits", s, 2*sha256.Size)
	}
	copy(pin[:], b)
	return pin, nil
}

// PinnedTLS trusts exactly the certificate whose SHA-256 is pin, whatever
// its issuer and names.
func PinnedTLS(pin [sha256.Size]byte) *tls.Config {
	check := func(leaf []byte) error {
		if got := sha256.Sum256(leaf); got != pin {
			return fmt.Errorf("%w: got %x", ErrCertMismatch, got)
		}
		return nil
	}
	return &tls.Config{
		MinVersion: tls.VersionTLS13, // the agent is ours, and Go speaks TLS 1.3
		// The chain and names aren't checked against CAs: the agent's
		// certificate is self-signed, and the checks below accept only the
		// pinned one.
		InsecureSkipVerify: true, //nolint:gosec // G402: replaced by the pin check in VerifyPeerCertificate and VerifyConnection
		VerifyPeerCertificate: func(rawCerts [][]byte, _ [][]*x509.Certificate) error {
			if len(rawCerts) == 0 {
				return fmt.Errorf("%w: the server sent no certificate", ErrCertMismatch)
			}
			return check(rawCerts[0])
		},
		// VerifyPeerCertificate is skipped on resumed sessions. Resumption
		// is off, and VerifyConnection, which runs on every connection,
		// checks the pin again in case that ever changes.
		SessionTicketsDisabled: true,
		VerifyConnection: func(cs tls.ConnectionState) error {
			if len(cs.PeerCertificates) == 0 {
				return fmt.Errorf("%w: the server sent no certificate", ErrCertMismatch)
			}
			return check(cs.PeerCertificates[0].Raw)
		},
	}
}

const (
	keepAliveIdle     = 10 * time.Second
	keepAliveInterval = 5 * time.Second
	keepAliveProbes   = 3
)

// CloseIdleConnections drops the connections kept for reuse, so that the next
// request makes a new one. A connection made on a network this machine has
// left is dead, and the request that tried it would fail.
func (b *Backend) CloseIdleConnections() { b.client.CloseIdleConnections() }

// Chat posts req to the server.
func (b *Backend) Chat(ctx context.Context, req *backend.Request) (backend.Stream, error) {
	hreq, err := http.NewRequestWithContext(ctx, http.MethodPost, b.base+req.Path, bytes.NewReader(req.Body))
	if err != nil {
		return nil, fmt.Errorf("vllm: %w", err)
	}
	hreq.Header.Set("Content-Type", "application/json")
	if req.Stream {
		hreq.Header.Set("Accept", backend.ContentTypeEventStream)
	} else {
		hreq.Header.Set("Accept", "application/json")
	}
	b.authorize(hreq)
	resp, err := b.client.Do(hreq)
	if err != nil {
		return nil, fmt.Errorf("vllm: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		defer resp.Body.Close()
		body, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrorBody)) // best effort: the status is the error
		return nil, &backend.HTTPError{StatusCode: resp.StatusCode, RetryAfter: resp.Header.Get("Retry-After"), Body: body}
	}
	s := &stream{body: resp.Body, contentType: resp.Header.Get("Content-Type")}
	if backend.IsEventStream(s.contentType) {
		s.events = backend.NewEventReader(resp.Body)
	}
	return s, nil
}

// Health asks the server for its model list.
func (b *Backend) Health(ctx context.Context) error {
	hreq, err := http.NewRequestWithContext(ctx, http.MethodGet, b.base+"/models", nil)
	if err != nil {
		return fmt.Errorf("vllm health: %w", err)
	}
	b.authorize(hreq)
	resp, err := b.client.Do(hreq)
	if err != nil {
		return fmt.Errorf("vllm health: %w", err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxErrorBody)) // lets the connection be reused
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("vllm health: GET /models answered HTTP %d", resp.StatusCode)
	}
	return nil
}

func (b *Backend) authorize(r *http.Request) {
	if b.key != "" {
		r.Header.Set("Authorization", "Bearer "+b.key)
	}
}

type stream struct {
	body        io.ReadCloser
	contentType string
	events      *backend.EventReader // nil unless the answer is an event stream
	eof         bool
}

func (s *stream) ContentType() string { return s.contentType }

func (s *stream) Close() error { return s.body.Close() }

func (s *stream) Next() ([]byte, error) {
	if s.events != nil {
		ev, err := s.events.Next()
		if err != nil && !errors.Is(err, io.EOF) {
			return nil, fmt.Errorf("vllm: read answer: %w", err)
		}
		return ev, err
	}
	if s.eof {
		return nil, io.EOF
	}
	buf := make([]byte, readChunk)
	for {
		n, err := s.body.Read(buf)
		if errors.Is(err, io.EOF) {
			s.eof = true
			if n > 0 {
				return buf[:n], nil
			}
			return nil, io.EOF
		}
		if err != nil {
			return nil, fmt.Errorf("vllm: read answer: %w", err)
		}
		if n > 0 {
			return buf[:n], nil
		}
	}
}

func isLoopback(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
