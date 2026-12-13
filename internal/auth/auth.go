// Package auth checks the client's key (PLAN.md, Phase 3; step ① of the
// flow view). In solo mode every /v1/* request needs
// "Authorization: Bearer <key>" matching VRAMLESS_API_KEY.
package auth

import (
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"net/http"
	"strings"
)

// Errors from Check. Both are answered with 401.
var (
	ErrMissingKey = errors.New("missing API key: send Authorization: Bearer <VRAMLESS_API_KEY>")
	ErrWrongKey   = errors.New("wrong API key")
	ErrNoKey      = errors.New("no API key configured: set VRAMLESS_API_KEY")
)

// Solo checks requests against the stack's one key.
type Solo struct {
	sum [sha256.Size]byte
}

// NewSolo returns a checker for key. An empty key is refused, so the
// gateway never runs open.
func NewSolo(key string) (*Solo, error) {
	if key == "" {
		return nil, ErrNoKey
	}
	return &Solo{sum: sha256.Sum256([]byte(key))}, nil
}

// Check returns nil when r carries the key. The comparison takes the same
// time whatever the key sent: both sides are hashed first, so neither the
// content nor the length leaks.
func (s *Solo) Check(r *http.Request) error {
	h := r.Header.Get("Authorization")
	scheme, key, ok := strings.Cut(h, " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") {
		return ErrMissingKey
	}
	key = strings.TrimSpace(key)
	if key == "" {
		return ErrMissingKey
	}
	got := sha256.Sum256([]byte(key))
	if subtle.ConstantTimeCompare(got[:], s.sum[:]) != 1 {
		return ErrWrongKey
	}
	return nil
}
