package api

import (
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"sync"
	"time"
)

// DefaultSessionGap is the session_gap default from the config contract.
const DefaultSessionGap = 30 * time.Minute

// maxSessionLen bounds a session ID sent by the client.
const maxSessionLen = 64

// sessions names the coding session a request belongs to, for the
// X-Vramless-Session header: the client's own X-Vramless-Session when it
// sends a valid one, and otherwise the gateway's current session, which
// starts anew after SessionGap without requests. Phase 4 records it with
// each request's usage.
type sessions struct {
	gap time.Duration
	now func() time.Time

	mu   sync.Mutex
	cur  string
	last time.Time
}

func newSessions(gap time.Duration) *sessions {
	if gap <= 0 {
		gap = DefaultSessionGap
	}
	return &sessions{gap: gap, now: time.Now}
}

func (s *sessions) id(r *http.Request) string {
	if h := r.Header.Get(HeaderSession); validSessionID(h) {
		return h
	}
	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cur == "" || now.Sub(s.last) > s.gap {
		s.cur = newSessionID()
	}
	s.last = now
	return s.cur
}

func newSessionID() string {
	var b [8]byte
	_, _ = rand.Read(b[:]) // never fails (crypto/rand docs)
	return "s-" + hex.EncodeToString(b[:])
}

// validSessionID accepts 1 to 64 letters, digits and ._:- so that the
// header is safe to echo and to store.
func validSessionID(s string) bool {
	if s == "" || len(s) > maxSessionLen {
		return false
	}
	for _, c := range []byte(s) {
		ok := c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' ||
			c == '.' || c == '_' || c == ':' || c == '-'
		if !ok {
			return false
		}
	}
	return true
}
