package agent

import (
	"crypto/tls"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"

	"github.com/momoElbn/vramless/internal/backend"
	"github.com/momoElbn/vramless/internal/backend/vllm"
)

// readAll drains a streamed answer.
func readAll(t *testing.T, s backend.Stream) string {
	t.Helper()
	var got strings.Builder
	for {
		ev, err := s.Next()
		got.Write(ev)
		if errors.Is(err, io.EOF) {
			return got.String()
		}
		if err != nil {
			t.Fatalf("read the answer: %v", err)
		}
	}
}

// openStream starts a completion and returns once its first event arrived.
func openStream(t *testing.T, a *testAgent) backend.Stream {
	t.Helper()
	s, err := a.chat()
	if err != nil {
		t.Fatalf("chat: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	ev, err := s.Next()
	if err != nil || string(ev) != firstEvent {
		t.Fatalf("first event = %q, %v", ev, err)
	}
	return s
}

func TestIdleTimerFiresOnce(t *testing.T) {
	a := startAgent(t).ready()
	release := a.vllm.holdAnswers()
	s := openStream(t, a)

	// Far past the idle timeout, with a request in flight.
	a.clock.Advance(time.Hour)
	settle()
	if n := a.asg.count(); n != 0 {
		t.Fatalf("turned off with a request in flight (%d calls)", n)
	}
	if h := a.health(); h.State != Ready || h.Inflight != 1 {
		t.Fatalf("health = %+v, want ready with 1 in flight", h)
	}

	release()
	if got := readAll(t, s); got != lastEvent {
		t.Fatalf("rest of the answer = %q", got)
	}
	eventually(t, "the request to end", func() bool { return a.health().Inflight == 0 })

	// Idleness counts from the end of the request, not from readiness.
	a.clock.Advance(a.cfg.IdleTimeout - time.Second)
	settle()
	if n := a.asg.count(); n != 0 {
		t.Fatalf("turned off before the idle timeout (%d calls)", n)
	}
	a.clock.Advance(time.Second)
	eventually(t, "the scale-down", func() bool { return a.asg.count() == 1 })
	a.clock.Advance(time.Minute)
	settle()
	if n := a.asg.count(); n != 1 {
		t.Fatalf("SetDesiredCapacity called %d times, want once", n)
	}

	a.asg.mu.Lock()
	call := a.asg.calls[0]
	a.asg.mu.Unlock()
	if aws.ToString(call.AutoScalingGroupName) != testGroup || call.DesiredCapacity == nil || *call.DesiredCapacity != 0 {
		t.Errorf("call = group %q, capacity %v", aws.ToString(call.AutoScalingGroupName), call.DesiredCapacity)
	}
	if h := a.health(); h.State != Draining {
		t.Errorf("state = %s, want draining while the group turns it off", h.State)
	}
}

func TestOnlyCompletionsRestartTheIdleClock(t *testing.T) {
	a := startAgent(t).ready()
	a.clock.Advance(a.cfg.IdleTimeout - time.Minute)
	// A health check, a metrics scrape and a wrong key: none is use.
	if err := a.backend(testKey).Health(t.Context()); err != nil {
		t.Fatalf("health: %v", err)
	}
	a.request(http.MethodGet, "/agent/metrics", testKey)
	a.request(http.MethodPost, "/v1/chat/completions", "wrong")
	settle()
	a.clock.Advance(time.Minute)
	eventually(t, "the scale-down", func() bool { return a.asg.count() == 1 })
}

func TestMaxUptimeFires(t *testing.T) {
	a := startAgent(t).ready()
	release := a.vllm.holdAnswers()
	defer release()
	openStream(t, a)

	a.clock.Advance(a.cfg.MaxUptime - 2*time.Minute) // a minute short, counted from the launch
	settle()
	if n := a.asg.count(); n != 0 {
		t.Fatalf("turned off before max_uptime (%d calls)", n)
	}
	a.clock.Advance(time.Minute)
	eventually(t, "the scale-down", func() bool { return a.asg.count() == 1 })

	_, err := a.chat()
	var he *backend.HTTPError
	if !errors.As(err, &he) || he.StatusCode != http.StatusServiceUnavailable {
		t.Errorf("a new request got %v, want 503", err)
	}
}

func TestBootTimeout(t *testing.T) {
	a := startAgent(t, func(a *testAgent) { a.vllm.healthy = false })
	// Booting isn't idleness.
	a.clock.Advance(a.cfg.IdleTimeout * 2)
	settle()
	if n := a.asg.count(); n != 0 {
		t.Fatalf("turned off while booting (%d calls)", n)
	}
	if h := a.health(); h.State != Starting {
		t.Fatalf("state = %s, want starting", h.State)
	}
	status, header, body := a.request(http.MethodPost, "/v1/chat/completions", testKey)
	if status != http.StatusServiceUnavailable || header.Get(stateHeader) != "starting" || header.Get("Retry-After") == "" {
		t.Errorf("while starting: HTTP %d, %v, %s", status, header, body)
	}
	a.clock.Advance(bootTimeout)
	eventually(t, "the scale-down", func() bool { return a.asg.count() == 1 })
}

func TestFailedScaleDownIsTriedAgain(t *testing.T) {
	a := startAgent(t, func(a *testAgent) { a.asg.fail = 2 }).ready()
	a.clock.Advance(a.cfg.IdleTimeout)
	for call := 1; call <= 3; call++ {
		eventually(t, "the next call", func() bool { return a.asg.count() == call })
		settle()
		if n := a.asg.count(); n != call {
			t.Fatalf("%d calls before the retry delay passed, want %d", n, call)
		}
		a.clock.Advance(scaleDownRetry)
	}
	settle()
	if n := a.asg.count(); n != 3 {
		t.Errorf("%d calls, want 2 failures and 1 success", n)
	}
}

func TestStillRunningAfterScaleDownServesAgain(t *testing.T) {
	a := startAgent(t).ready()
	a.clock.Advance(a.cfg.IdleTimeout)
	eventually(t, "the scale-down", func() bool { return a.asg.count() == 1 })

	// The group was set back to 1 before it acted: nothing turns us off.
	a.clock.Advance(scaleDownGrace)
	eventually(t, "ready again", func() bool { return a.health().State == Ready })
	a.clock.Advance(a.cfg.IdleTimeout)
	eventually(t, "another scale-down", func() bool { return a.asg.count() == 2 })
}

func TestSpotNoticeDrains(t *testing.T) {
	a := startAgent(t).ready()
	release := a.vllm.holdAnswers()
	s := openStream(t, a)

	a.imds.interrupt()
	eventually(t, "draining", func() bool { return a.health().State == Draining })

	status, header, body := a.request(http.MethodPost, "/v1/chat/completions", testKey)
	if status != http.StatusServiceUnavailable || header.Get("X-Vramless-State") != "draining" {
		t.Errorf("a new request got HTTP %d with state %q: %s", status, header.Get("X-Vramless-State"), body)
	}
	if !strings.Contains(body, `"code":"gpu_unavailable"`) {
		t.Errorf("body = %s, want an OpenAI error", body)
	}

	// The request in flight finishes.
	release()
	if got := readAll(t, s); got != lastEvent {
		t.Errorf("rest of the answer = %q", got)
	}

	// The group must stay at 1, or no replacement starts.
	a.clock.Advance(a.cfg.MaxUptime * 2)
	settle()
	if n := a.asg.count(); n != 0 {
		t.Errorf("turned off after a Spot notice (%d calls)", n)
	}
}

func TestBearerKey(t *testing.T) {
	a := startAgent(t).ready()
	for _, tc := range []struct{ method, path, key string }{
		{http.MethodPost, "/v1/chat/completions", ""},
		{http.MethodPost, "/v1/chat/completions", "wrong"},
		{http.MethodGet, "/v1/models", "wrong"},
		{http.MethodGet, "/agent/metrics", ""},
	} {
		status, header, body := a.request(tc.method, tc.path, tc.key)
		if status != http.StatusUnauthorized || header.Get("WWW-Authenticate") != "Bearer" || !strings.Contains(body, `"code":"invalid_api_key"`) {
			t.Errorf("%s %s with key %q: HTTP %d %s", tc.method, tc.path, tc.key, status, body)
		}
	}
	a.vllm.mu.Lock()
	defer a.vllm.mu.Unlock()
	for _, h := range a.vllm.auth {
		if h != "" {
			t.Errorf("vLLM was sent the Authorization header %q", h)
		}
	}
}

func TestPublishedHashPinsTheCertificate(t *testing.T) {
	a := startAgent(t).ready()
	if got := readAll(t, openStream(t, a)); got != lastEvent {
		t.Errorf("answer = %q", got)
	}
	other, err := vllm.New(vllm.Config{BaseURL: a.url + "/v1", APIKey: testKey, CertSHA256: strings.Repeat("ab", 32)})
	if err != nil {
		t.Fatal(err)
	}
	if err := other.Health(t.Context()); !errors.Is(err, vllm.ErrCertMismatch) {
		t.Errorf("another pin: %v, want a mismatch", err)
	}
	old := &tls.Dialer{Config: &tls.Config{InsecureSkipVerify: true, MaxVersion: tls.VersionTLS12}} //nolint:gosec // G402: shows that TLS 1.2 is refused
	conn, err := old.DialContext(t.Context(), "tcp", strings.TrimPrefix(a.url, "https://"))
	if err == nil {
		_ = conn.Close()
		t.Error("the agent accepted TLS 1.2")
	}
}

func TestHealthz(t *testing.T) {
	a := startAgent(t).ready()
	eventually(t, "the weights", func() bool { return a.health().Boot.Weights != nil })
	h := a.health()
	if h.Model != "dev-tiny" || h.UptimeS != 60 {
		t.Errorf("health = %+v, want model dev-tiny, 60 s after launch", h)
	}
	if h.Boot.Launch == nil || !h.Boot.Launch.Equal(launchTime) || h.Boot.Agent == nil || h.Boot.Ready == nil {
		t.Errorf("boot = %+v", h.Boot)
	}
	if h.Boot.Image != nil {
		t.Errorf("boot.image = %v before the image was pulled", h.Boot.Image)
	}
	_, _, body := a.request(http.MethodGet, "/healthz", "")
	for _, field := range []string{`"state":"ready"`, `"inflight":0`, `"model":"dev-tiny"`, `"uptime_s":60`, `"boot":{"launch":"2026-12-14T10:00:00Z"`, `"image":null`} {
		if !strings.Contains(body, field) {
			t.Errorf("healthz = %s, want %s", body, field)
		}
	}
}

func TestHealthzReportsTheMirror(t *testing.T) {
	a := startAgent(t).ready()
	eventually(t, "the copy to end", func() bool { return a.health().Boot.Weights != nil })
	if m := a.health().Mirror; m != nil {
		t.Errorf("mirror = %+v with no copy running", m)
	}
	_, _, body := a.request(http.MethodGet, "/healthz", "")
	if !strings.Contains(body, `"mirror":null`) {
		t.Errorf("healthz = %s, want mirror null", body)
	}
	a.agent.mirror.progress.begin(1000, 250)
	if m := a.health().Mirror; m == nil || *m != (Progress{Copied: 250, Total: 1000}) {
		t.Errorf("mirror = %+v, want 250 of 1000", m)
	}
	_, _, body = a.request(http.MethodGet, "/healthz", "")
	if !strings.Contains(body, `"mirror":{"copied":250,"total":1000}`) {
		t.Errorf("healthz = %s", body)
	}
	a.agent.mirror.progress.end()
}

func TestMetricsHoldTheAgentAndVLLM(t *testing.T) {
	a := startAgent(t).ready()
	readAll(t, openStream(t, a))
	eventually(t, "the request to be counted", func() bool {
		_, _, body := a.request(http.MethodGet, "/agent/metrics", testKey)
		return strings.Contains(body, `vramless_agent_requests_total{status="200"} 1`)
	})
	_, _, body := a.request(http.MethodGet, "/agent/metrics", testKey)
	for _, series := range []string{
		"vramless_agent_inflight 0", "vramless_agent_ready 1", "vramless_agent_draining 0",
		"vramless_agent_spot_notice 0", "vramless_agent_idle_seconds 0", "vramless_agent_uptime_seconds 60",
		"vllm:num_requests_running 0",
	} {
		if !strings.Contains(body, series+"\n") {
			t.Errorf("metrics lack %q:\n%s", series, body)
		}
	}
}

func TestUnhealthyVLLM(t *testing.T) {
	a := startAgent(t).ready()
	a.vllm.setHealthy(false)
	eventually(t, "starting again", func() bool { return a.health().State == Starting })
	// It was ready once, so the idle timer still turns the instance off.
	a.clock.Advance(a.cfg.IdleTimeout)
	eventually(t, "the scale-down", func() bool { return a.asg.count() == 1 })
}

// Strata serves nothing without a key and answers /health before its model is
// loaded: the agent sends the engine's key, made on the instance, and waits
// for "loaded": true.
func TestEngineWithAKey(t *testing.T) {
	keyFile := filepath.Join(t.TempDir(), "engine-key")
	if err := os.WriteFile(keyFile, []byte("engine-secret\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	a := startAgent(t, func(a *testAgent) {
		a.cfg.EngineKeyFile = keyFile
		a.vllm.health = `{"status":"ok","loaded":false,"service":"strata"}`
	})
	time.Sleep(50 * time.Millisecond) // many health checks
	if st := a.health().State; st == Ready {
		t.Fatal("ready before the engine's model is loaded")
	}
	a.vllm.mu.Lock()
	a.vllm.health = `{"status":"ok","loaded":true,"service":"strata"}`
	a.vllm.mu.Unlock()
	a.ready()

	readAll(t, openStream(t, a))
	if _, _, body := a.request(http.MethodGet, "/agent/metrics", testKey); !strings.Contains(body, "vllm:num_requests_running 0") {
		t.Errorf("metrics lack the engine's:\n%s", body)
	}
	a.vllm.mu.Lock()
	defer a.vllm.mu.Unlock()
	for _, h := range a.vllm.auth {
		if h != "Bearer engine-secret" {
			t.Fatalf("the engine was sent the Authorization header %q, want its own key", h)
		}
	}
	if !strings.Contains(a.vllm.accept, "text/plain") {
		t.Errorf("/metrics was asked for with Accept %q: Strata answers JSON unless text/plain is asked for", a.vllm.accept)
	}
}

// A crash-looping engine is told apart from a slow load: the engine's unit
// records each failed exit, and /healthz counts them (#22).
func TestHealthzReportsEngineExits(t *testing.T) {
	a := startAgent(t).ready()
	if e := a.health().EngineExits; e != nil {
		t.Errorf("engine_exits = %+v before any failure", e)
	}
	_, _, body := a.request(http.MethodGet, "/healthz", "")
	if !strings.Contains(body, `"engine_exits":null`) {
		t.Errorf("healthz = %s, want engine_exits null", body)
	}
	dir := filepath.Dir(a.agent.cfg.WeightsReady)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, engineExitsFile), []byte("1765000000 exited 1\n1765000010 exited 1\n1765000020 exited 1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, engineLastFile), []byte("cudaMalloc failed: out of memory\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	e := a.health().EngineExits
	if e == nil || e.Count != 3 || e.Status != "exited 1" || e.Last != "cudaMalloc failed: out of memory" {
		t.Errorf("engine_exits = %+v, want 3 exits and the last words", e)
	}
	// Long last words are cut from the front.
	if err := os.WriteFile(filepath.Join(dir, engineLastFile), []byte(strings.Repeat("x", 5000)), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := a.health().EngineExits.Last; len(got) > maxLastBytes+len("…") {
		t.Errorf("last = %d bytes, want at most %d", len(got), maxLastBytes)
	}
}
