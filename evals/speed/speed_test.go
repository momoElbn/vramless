package speed

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/momoElbn/vramless/evals"
	"github.com/momoElbn/vramless/evals/internal/chat"
)

// writer is a model that waits, then writes pieces of ten tokens.
func writer(t *testing.T, wait, pause time.Duration, pieces int) *chat.Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			StreamOptions map[string]bool `json:"stream_options"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || !req.StreamOptions["continuous_usage_stats"] {
			t.Errorf("stream_options = %v, %v", req.StreamOptions, err)
		}
		time.Sleep(wait)
		for i := range pieces {
			fmt.Fprintf(w, `data: {"choices":[{"delta":{"content":"x"}}],"usage":{"completion_tokens":%d}}`+"\n\n", 10*(i+1))
			w.(http.Flusher).Flush()
			time.Sleep(pause)
		}
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	t.Cleanup(srv.Close)
	return &chat.Client{BaseURL: srv.URL, HTTP: srv.Client()}
}

func TestRun(t *testing.T) {
	suite := evals.SpeedSuite{Repeats: 3, Tokens: 100, Prompt: "Write."}
	s, err := Run(t.Context(), writer(t, 100*time.Millisecond, 20*time.Millisecond, 10), suite, time.Minute, chat.Patience{})
	if err != nil {
		t.Fatal(err)
	}
	// Ten tokens every 20 ms are 500 a second. A busy machine is slower, never
	// much faster.
	if len(s.Runs) != 3 || s.TokensPerSP50 < 50 || s.TokensPerSP50 > 600 || s.TTFTP95S < 0.1 || s.TTFTP95S > 5 {
		t.Errorf("%+v", s)
	}
	limits := evals.Limits{SpeedMaxTTFTP95S: 10, SpeedMinTokensPerS: 30}
	if p := s.Problems(limits); len(p) != 0 {
		t.Errorf("a fast model: %v", p)
	}
	limits = evals.Limits{SpeedMaxTTFTP95S: 0.05, SpeedMinTokensPerS: 10_000}
	if p := strings.Join(s.Problems(limits), "; "); !strings.Contains(p, "first token") || !strings.Contains(p, "tokens a second") {
		t.Errorf("a slow model: %q", p)
	}
}

func TestRunRefusesAShortAnswer(t *testing.T) {
	if s, err := Run(t.Context(), writer(t, 0, 0, 2), evals.SpeedSuite{Repeats: 1, Tokens: 100, Prompt: "Write."}, time.Minute, chat.Patience{}); err == nil {
		t.Errorf("20 tokens gave %+v", s)
	}
}

func TestPercentile(t *testing.T) {
	v := []float64{5, 1, 4, 2, 3}
	if a, b := percentile(v, 0.5), percentile(v, 0.95); a != 3 || b != 5 {
		t.Errorf("p50 %v, p95 %v", a, b)
	}
}

// moody is a model whose n-th request answer decides: a status to fail with,
// or 0 and the wait before the first token.
func moody(t *testing.T, answer func(n int) (status int, wait time.Duration)) (*chat.Client, *atomic.Int32) {
	t.Helper()
	var n atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		status, wait := answer(int(n.Add(1)))
		if status != 0 {
			http.Error(w, "the GPU isn't ready", status)
			return
		}
		time.Sleep(wait)
		for i := range 10 {
			fmt.Fprintf(w, `data: {"choices":[{"delta":{"content":"x"}}],"usage":{"completion_tokens":%d}}`+"\n\n", 10*(i+1))
			w.(http.Flusher).Flush()
			time.Sleep(5 * time.Millisecond)
		}
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	t.Cleanup(srv.Close)
	return &chat.Client{BaseURL: srv.URL, HTTP: srv.Client()}, &n
}

// The first answer after a quiet time can carry a start: it isn't timed.
func TestRunWarmsUpFirst(t *testing.T) {
	client, n := moody(t, func(n int) (int, time.Duration) {
		if n == 1 {
			return 0, time.Second
		}
		return 0, 0
	})
	s, err := Run(t.Context(), client, evals.SpeedSuite{Repeats: 3, Tokens: 100, Prompt: "Write."}, time.Minute, chat.Patience{})
	if err != nil || len(s.Runs) != 3 || s.TTFTP95S >= 0.5 || n.Load() != 4 {
		t.Errorf("%+v, %v after %d requests; want three quick runs after one that isn't timed", s, err, n.Load())
	}
}

func TestRunWaitsForTheServer(t *testing.T) {
	trouble := func(n int) (int, time.Duration) {
		if n == 3 {
			return http.StatusServiceUnavailable, 0
		}
		return 0, 0
	}
	client, _ := moody(t, trouble)
	patience := chat.Patience{Waits: []time.Duration{time.Millisecond}}
	if s, err := Run(t.Context(), client, evals.SpeedSuite{Repeats: 3, Tokens: 100, Prompt: "Write."}, time.Minute, patience); err != nil || len(s.Runs) != 3 {
		t.Errorf("%+v, %v; want three runs, one of them sent again", s, err)
	}
	client, _ = moody(t, trouble)
	if s, err := Run(t.Context(), client, evals.SpeedSuite{Repeats: 3, Tokens: 100, Prompt: "Write."}, time.Minute, chat.Patience{}); err == nil {
		t.Errorf("a 503 without patience gave %+v", s)
	}
}
