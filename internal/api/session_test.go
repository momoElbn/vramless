package api

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestSessions(t *testing.T) {
	now := time.Date(2026, 12, 13, 9, 0, 0, 0, time.UTC)
	s := newSessions(30 * time.Minute)
	s.now = func() time.Time { return now }
	req := func(header string) *http.Request {
		r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/v1/chat/completions", nil)
		if header != "" {
			r.Header.Set(HeaderSession, header)
		}
		return r
	}

	first := s.id(req(""))
	if !strings.HasPrefix(first, "s-") || !validSessionID(first) {
		t.Fatalf("session ID %q", first)
	}
	now = now.Add(29 * time.Minute)
	if got := s.id(req("")); got != first {
		t.Errorf("within the gap: %q, want %q", got, first)
	}
	now = now.Add(29 * time.Minute) // the gap counts from the last request
	if got := s.id(req("")); got != first {
		t.Errorf("29 min after the last request: %q, want %q", got, first)
	}
	now = now.Add(31 * time.Minute)
	second := s.id(req(""))
	if second == first {
		t.Error("no new session after the gap")
	}

	// The client's own session ID wins when it is valid.
	if got := s.id(req("opencode:abc-1.2_3")); got != "opencode:abc-1.2_3" {
		t.Errorf("client session = %q", got)
	}
	for _, bad := range []string{"has space", "new\nline", "<script>", strings.Repeat("a", 65)} {
		if got := s.id(req(bad)); got != second {
			t.Errorf("invalid client session %q gave %q, want the gateway's %q", bad, got, second)
		}
	}
}

func TestSessionHeaderOnEveryCompletion(t *testing.T) {
	gw := newGateway(t, failing(errors.New("boom")))
	r := post(t, gw.URL+"/v1/chat/completions", streamReq)
	if r.status != http.StatusBadGateway || !validSessionID(r.header.Get(HeaderSession)) {
		t.Errorf("status %d, %s = %q", r.status, HeaderSession, r.header.Get(HeaderSession))
	}
}
