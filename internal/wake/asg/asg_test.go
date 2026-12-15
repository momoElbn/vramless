package asg_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/momoElbn/vramless/internal/agent"
	"github.com/momoElbn/vramless/internal/awsx"
	"github.com/momoElbn/vramless/internal/awsx/awsfake"
	"github.com/momoElbn/vramless/internal/backend"
	"github.com/momoElbn/vramless/internal/wake"
	"github.com/momoElbn/vramless/internal/wake/asg"
)

const key = "test-key"

// fakeAgent is an agent behind a self-signed certificate.
type fakeAgent struct {
	srv *httptest.Server

	conns atomic.Int32 // connections accepted

	mu    sync.Mutex
	state agent.State
	down  bool
	boot  agent.Boot
}

func newFakeAgent(t *testing.T) *fakeAgent {
	t.Helper()
	a := &fakeAgent{state: agent.Starting}
	a.srv = httptest.NewUnstartedServer(http.HandlerFunc(a.serve))
	a.srv.Config.ConnState = func(_ net.Conn, s http.ConnState) {
		if s == http.StateNew {
			a.conns.Add(1)
		}
	}
	a.srv.Config.ErrorLog = slog.NewLogLogger(slog.DiscardHandler, slog.LevelError)
	a.srv.StartTLS()
	t.Cleanup(a.srv.Close)
	return a
}

func (a *fakeAgent) set(state agent.State, down bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.state, a.down = state, down
}

func (a *fakeAgent) serve(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	state, down, boot := a.state, a.down, a.boot
	a.mu.Unlock()
	if down {
		w.WriteHeader(http.StatusBadGateway)
		return
	}
	if r.URL.Path != "/healthz" && r.Header.Get("Authorization") != "Bearer "+key {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	switch r.URL.Path {
	case "/healthz":
		_ = json.NewEncoder(w).Encode(agent.Health{State: state, Model: "dev-tiny", Boot: boot})
	case "/agent/metrics":
		_, _ = io.WriteString(w, "# TYPE vramless_agent_idle_seconds gauge\nvramless_agent_idle_seconds 90.5\nvllm_other 1\n")
	case "/v1/chat/completions":
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"ok":true}`)
	default:
		http.NotFound(w, r)
	}
}

func (a *fakeAgent) certSHA256() string {
	sum := sha256.Sum256(a.srv.Certificate().Raw)
	return hex.EncodeToString(sum[:])
}

func (a *fakeAgent) port(t *testing.T) int {
	t.Helper()
	_, p, err := net.SplitHostPort(a.srv.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	n, err := strconv.Atoi(p)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

type fixture struct {
	cloud *awsfake.Cloud
	agent *fakeAgent
	src   *asg.Source
	now   time.Time
	seen  [][]asg.Instance
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	f := &fixture{cloud: awsfake.New("ca-central-1"), agent: newFakeAgent(t), now: time.Now()}
	f.cloud.Deploy("dev", []string{"c7i.xlarge"}, "1")
	f.cloud.Update(func() { f.cloud.Params[awsx.CertParam("dev")] = f.agent.certSHA256() })
	src, err := asg.New(asg.Config{
		ASG: f.cloud, EC2: f.cloud, SSM: f.cloud, Stack: "dev", Port: f.agent.port(t),
		Logger:      slog.New(slog.DiscardHandler),
		Now:         func() time.Time { return f.now },
		OnInstances: func(_ context.Context, i []asg.Instance) { f.seen = append(f.seen, i) },
	})
	if err != nil {
		t.Fatal(err)
	}
	f.src = src
	return f
}

func (f *fixture) poll(t *testing.T, want wake.State) asg.Status {
	t.Helper()
	st, err := f.src.Poll(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if st.State != want || f.src.State() != want {
		t.Fatalf("state = %s (source %s), want %s", st.State, f.src.State(), want)
	}
	return st
}

func drain(ch <-chan wake.State) []wake.State {
	var out []wake.State
	for {
		select {
		case s := <-ch:
			out = append(out, s)
		default:
			return out
		}
	}
}

func TestSourceFollowsTheGroupAndTheAgent(t *testing.T) {
	f := newFixture(t)
	states, stop := f.src.Subscribe()
	defer stop()

	f.poll(t, wake.Cold)
	if _, _, ok := f.src.Endpoint(); ok {
		t.Error("an endpoint before any instance was ready")
	}

	if err := f.src.Wake(context.Background()); err != nil {
		t.Fatal(err)
	}
	if g, _ := f.cloud.Group(awsx.GroupName("dev")); g.Desired != 1 {
		t.Fatalf("desired = %d after Wake", g.Desired)
	}
	if got := f.src.State(); got != wake.Warming {
		t.Errorf("state = %s after Wake", got)
	}

	st := f.poll(t, wake.Warming)
	if len(st.Instances) != 1 || st.Instances[0].PublicIP != "127.0.0.1" || st.Instances[0].Launch.IsZero() ||
		st.Instances[0].Health == nil || st.Instances[0].Health.State != agent.Starting {
		t.Fatalf("instances = %+v", st.Instances)
	}

	f.agent.set(agent.Ready, false)
	st = f.poll(t, wake.Ready)
	url, cert, ok := f.src.Endpoint()
	if !ok || cert != f.agent.certSHA256() || url != f.agent.srv.URL+"/v1" {
		t.Errorf("Endpoint() = %q, %q, %v", url, cert, ok)
	}

	idle, err := f.src.Idle(context.Background(), st.Instances[0], key)
	if err != nil || idle != 90500*time.Millisecond {
		t.Errorf("Idle() = %s, %v", idle, err)
	}
	if _, err := f.src.Idle(context.Background(), st.Instances[0], "wrong"); err == nil {
		t.Error("Idle with another key answered")
	}

	f.agent.set(agent.Draining, false)
	f.poll(t, wake.Draining)

	if err := awsx.SetDesired(context.Background(), f.cloud, awsx.GroupName("dev"), 0); err != nil {
		t.Fatal(err)
	}
	f.now = f.now.Add(time.Minute)
	f.poll(t, wake.Cold)

	want := []wake.State{wake.Warming, wake.Ready, wake.Draining, wake.Cold}
	if got := drain(states); !slices.Equal(got, want) {
		t.Errorf("published %v, want %v", got, want)
	}
	if len(f.seen) == 0 || len(f.seen[len(f.seen)-1]) != 0 {
		t.Errorf("OnInstances saw %v: the last call should have none", f.seen)
	}
}

// The log line of a GPU that turns ready says how its boot went.
func TestSourceLogsTheBootOfTheReadyInstance(t *testing.T) {
	var logs bytes.Buffer
	f := newFixture(t)
	src, err := asg.New(asg.Config{
		ASG: f.cloud, EC2: f.cloud, SSM: f.cloud, Stack: "dev", Port: f.agent.port(t),
		Logger: slog.New(slog.NewJSONHandler(&logs, nil)), Now: func() time.Time { return f.now },
	})
	if err != nil {
		t.Fatal(err)
	}
	f.src = src
	launch := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	at := func(d time.Duration) *time.Time { v := launch.Add(d); return &v }
	f.agent.mu.Lock()
	f.agent.boot = agent.Boot{Launch: at(0), Agent: at(40 * time.Second), Image: at(150 * time.Second), Weights: at(45 * time.Second), Ready: at(250 * time.Second)}
	f.agent.mu.Unlock()
	if err := f.src.Wake(context.Background()); err != nil {
		t.Fatal(err)
	}
	f.agent.set(agent.Ready, false)
	f.poll(t, wake.Ready)

	var line struct {
		Msg, State, Instance, Type, AZ string
		Boot                           map[string]float64 `json:"boot_s"`
	}
	for _, l := range strings.Split(strings.TrimSpace(logs.String()), "\n") {
		if strings.Contains(l, `"state":"READY"`) {
			if err := json.Unmarshal([]byte(l), &line); err != nil {
				t.Fatal(err)
			}
		}
	}
	want := map[string]float64{"agent": 40, "image": 150, "weights": 45, "ready": 250}
	if line.Instance == "" || line.Type != "c7i.xlarge" || !maps.Equal(line.Boot, want) {
		t.Errorf("READY line = %+v\n%s", line, logs.String())
	}
}

func TestSourceStaysWarmingRightAfterAWake(t *testing.T) {
	f := newFixture(t)
	// AWS hasn't caught up: the group still reads 0.
	f.cloud.Update(func() {
		f.cloud.OnDesired = func(name string, _ int) {
			f.cloud.Update(func() { f.cloud.Groups[name].Desired, f.cloud.Groups[name].Instances = 0, nil })
		}
	})
	if err := f.src.Wake(context.Background()); err != nil {
		t.Fatal(err)
	}
	f.poll(t, wake.Warming)
	f.now = f.now.Add(time.Minute)
	f.poll(t, wake.Cold)
}

func TestSourceToleratesAFewMissedChecks(t *testing.T) {
	f := newFixture(t)
	f.agent.set(agent.Ready, false)
	if err := f.src.Wake(context.Background()); err != nil {
		t.Fatal(err)
	}
	f.poll(t, wake.Ready)

	f.agent.set(agent.Ready, true)
	f.poll(t, wake.Ready)
	f.poll(t, wake.Ready)
	f.poll(t, wake.Warming)
	f.agent.set(agent.Ready, false)
	f.poll(t, wake.Ready)
}

func TestSourceDoesNotTrustAnotherCertificate(t *testing.T) {
	f := newFixture(t)
	f.agent.set(agent.Ready, false)
	wrong := sha256.Sum256([]byte("someone else"))
	f.cloud.Update(func() { f.cloud.Params[awsx.CertParam("dev")] = hex.EncodeToString(wrong[:]) })
	if err := f.src.Wake(context.Background()); err != nil {
		t.Fatal(err)
	}
	st := f.poll(t, wake.Warming)
	if st.Instances[0].Health != nil {
		t.Error("read the health of an agent with another certificate")
	}
	// The agent publishes its hash: the next check reads it again.
	f.cloud.Update(func() { f.cloud.Params[awsx.CertParam("dev")] = f.agent.certSHA256() })
	f.poll(t, wake.Ready)
}

func TestSourceReportsErrorsAndKeepsItsState(t *testing.T) {
	f := newFixture(t)
	f.cloud.Update(func() { f.cloud.Errors["DescribeAutoScalingGroups"] = errors.New("expired token") })
	if _, err := f.src.Poll(context.Background()); err == nil {
		t.Fatal("want an error")
	}
	if len(f.seen) != 0 {
		t.Error("OnInstances was called although AWS didn't answer")
	}
	f.cloud.Update(func() {
		delete(f.cloud.Errors, "DescribeAutoScalingGroups")
		delete(f.cloud.Groups, awsx.GroupName("dev"))
	})
	if _, err := f.src.Poll(context.Background()); !errors.Is(err, awsx.ErrNotFound) {
		t.Errorf("a stack that isn't deployed: %v", err)
	}
}

func TestBackendSendsToTheReadyInstance(t *testing.T) {
	f := newFixture(t)
	b := f.src.Backend(key)
	req := &backend.Request{Path: backend.PathChatCompletions, Model: "dev-tiny", Body: []byte(`{}`)}
	if _, err := b.Chat(context.Background(), req); err == nil {
		t.Fatal("answered without an instance")
	}

	f.agent.set(agent.Ready, false)
	if err := f.src.Wake(context.Background()); err != nil {
		t.Fatal(err)
	}
	f.poll(t, wake.Ready)
	st, err := b.Chat(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	part, err := st.Next()
	if err != nil || string(part) != `{"ok":true}` {
		t.Errorf("answer = %q, %v", part, err)
	}
}

func TestBackendDropsItsConnectionsWhenTheNetworkChanges(t *testing.T) {
	f := newFixture(t)
	f.agent.set(agent.Ready, false)
	if err := f.src.Wake(context.Background()); err != nil {
		t.Fatal(err)
	}
	f.poll(t, wake.Ready)
	b := f.src.Backend(key)
	req := &backend.Request{Path: backend.PathChatCompletions, Model: "dev-tiny", Body: []byte(`{}`)}
	chat := func() {
		t.Helper()
		st, err := b.Chat(context.Background(), req)
		if err != nil {
			t.Fatal(err)
		}
		for {
			if _, err := st.Next(); err != nil {
				break
			}
		}
		_ = st.Close()
	}
	chat()
	before := f.agent.conns.Load()
	chat()
	if got := f.agent.conns.Load(); got != before {
		t.Fatalf("a second request made %d new connections, want it to reuse the first", got-before)
	}
	f.src.NetworkChanged()
	chat()
	if got := f.agent.conns.Load(); got != before+1 {
		t.Errorf("after a network change %d new connections, want 1", got-before)
	}
}

func TestRunPollsUntilStopped(t *testing.T) {
	f := newFixture(t)
	f.agent.set(agent.Ready, false)
	states, stop := f.src.Subscribe()
	defer stop()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); f.src.Run(ctx) }()

	if err := f.src.Wake(ctx); err != nil {
		t.Fatal(err)
	}
	for ready := false; !ready; {
		select {
		case s := <-states:
			ready = s == wake.Ready
		case <-time.After(10 * time.Second):
			t.Fatal("never ready")
		}
	}
	cancel()
	<-done
}
