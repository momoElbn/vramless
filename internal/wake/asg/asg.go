// Package asg is the solo-mode state source (PLAN.md, Phase 8): the GPU is an
// Auto Scaling group of 0 or 1. It wakes the GPU by setting the group to 1,
// follows the group and the agent's /healthz, and gives the router a backend
// that reaches whatever instance is there now, with its pinned certificate.
package asg

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ssm"

	"github.com/momoElbn/vramless/internal/agent"
	"github.com/momoElbn/vramless/internal/awsx"
	"github.com/momoElbn/vramless/internal/backend/vllm"
	"github.com/momoElbn/vramless/internal/wake"
)

// Timings. The agent's health is polled every Fast while the GPU is on the way
// up, down or serving; a group at 0 is looked at every Slow.
const (
	DefaultFast = 2 * time.Second
	DefaultSlow = 10 * time.Second
	// describeEvery is how many fast polls go by between two looks at the
	// group while the GPU is ready.
	describeEvery = 5
	// unreachableAfter is how many health checks in a row must go unanswered
	// before a ready GPU counts as gone.
	unreachableAfter = 3
	// wakeSettle is how long after a wake a group that still reads 0 is put
	// down to AWS not having caught up.
	wakeSettle    = 15 * time.Second
	healthTimeout = 5 * time.Second
	agentPort     = 443
	idleMetric    = "vramless_agent_idle_seconds"
)

// Config is what the source needs.
type Config struct {
	ASG awsx.AutoScaling
	EC2 awsx.EC2
	SSM awsx.SSM
	// Stack names the group and the certificate parameter.
	Stack string

	// Port of the agent; zero means 443.
	Port int
	// Fast and Slow are the poll intervals; zero means the defaults.
	Fast, Slow time.Duration
	Logger     *slog.Logger
	// OnInstances, if set, gets the instances that are starting or serving
	// after every look at the group. An error from AWS doesn't call it.
	OnInstances func(context.Context, []Instance)
	Now         func() time.Time
}

// Instance is an instance of the group, with what EC2 and its agent say.
type Instance struct {
	awsx.Instance
	PublicIP string
	Launch   time.Time
	Health   *agent.Health // nil when the agent didn't answer
}

// Status is one look at the stack.
type Status struct {
	State     wake.State
	Group     awsx.Group
	Instances []Instance // starting or serving
}

// Source follows one stack's GPU. It implements wake.StateSource.
type Source struct {
	wake.Broadcaster

	cfg   Config
	group string
	kick  chan struct{}

	pollMu sync.Mutex // one poll at a time; guards the fields below
	cert   string     // the certificate hash last read
	health *http.Client
	pin    string // the hash health is pinned to
	addrs  map[string]awsx.Address
	missed int // health checks in a row that got no answer
	polls  int
	last   Status

	mu     sync.Mutex // guards the fields below
	state  wake.State
	gen    int // raised by Wake, so that an older poll is dropped
	wokeAt time.Time
	ip     string // the instance requests go to, when ready
	pinned string

	followers []*follower // the backends given out
}

var _ wake.StateSource = (*Source)(nil)

// New returns a source in the COLD state. Call Poll once, then Run.
func New(cfg Config) (*Source, error) {
	if cfg.ASG == nil || cfg.EC2 == nil || cfg.SSM == nil || cfg.Stack == "" {
		return nil, errors.New("wake/asg: a dependency is missing")
	}
	if cfg.Port == 0 {
		cfg.Port = agentPort
	}
	if cfg.Fast <= 0 {
		cfg.Fast = DefaultFast
	}
	if cfg.Slow <= 0 {
		cfg.Slow = DefaultSlow
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.Default()
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	return &Source{
		cfg:   cfg,
		group: awsx.GroupName(cfg.Stack),
		kick:  make(chan struct{}, 1),
		addrs: map[string]awsx.Address{},
	}, nil
}

// State implements wake.StateSource.
func (s *Source) State() wake.State {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state
}

// Wake implements wake.StateSource: it sets the group to 1.
func (s *Source) Wake(ctx context.Context) error {
	if err := awsx.SetDesired(ctx, s.cfg.ASG, s.group, 1); err != nil {
		return err
	}
	s.mu.Lock()
	s.gen++
	s.wokeAt = s.cfg.Now()
	if s.state == wake.Cold {
		s.state = wake.Warming
		s.Publish(wake.Warming)
	}
	s.mu.Unlock()
	s.Kick()
	return nil
}

// Kick asks Run to poll now, such as after a request failed.
func (s *Source) Kick() {
	select {
	case s.kick <- struct{}{}:
	default:
	}
}

// Run polls until ctx ends. A failure is logged once until it succeeds or
// fails differently; the state stays as it was.
func (s *Source) Run(ctx context.Context) {
	var failure string
	timer := time.NewTimer(s.interval())
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-s.kick:
			s.pollMu.Lock()
			s.polls = 0 // look at the group, not only at the agent
			s.pollMu.Unlock()
		case <-timer.C:
		}
		switch _, err := s.Poll(ctx); {
		case err == nil:
			failure = ""
		case ctx.Err() != nil:
			return
		case err.Error() != failure:
			failure = err.Error()
			s.cfg.Logger.Warn("check the GPU", slog.String("error", failure))
		}
		timer.Reset(s.interval())
	}
}

func (s *Source) interval() time.Duration {
	if s.State() == wake.Cold {
		return s.cfg.Slow
	}
	return s.cfg.Fast
}

// Poll looks at the stack once and moves to the state it finds.
func (s *Source) Poll(ctx context.Context) (Status, error) {
	s.pollMu.Lock()
	defer s.pollMu.Unlock()

	s.mu.Lock()
	gen, state, wokeAt := s.gen, s.state, s.wokeAt
	s.mu.Unlock()

	st, err := s.look(ctx, state)
	if err != nil {
		return st, err
	}
	// Just after a wake, AWS may still answer with the group at 0.
	if st.State == wake.Cold && !wokeAt.IsZero() && s.cfg.Now().Sub(wokeAt) < wakeSettle && st.Group.Desired == 0 {
		st.State = wake.Warming
	}
	s.apply(gen, st)
	return st, nil
}

// look reads the group, when it is due, and asks the agents how they are.
func (s *Source) look(ctx context.Context, state wake.State) (Status, error) {
	var st Status
	describe := state != wake.Ready || s.polls%describeEvery == 0 || s.missed > 0
	s.polls++
	if describe {
		g, err := awsx.DescribeGroup(ctx, s.cfg.ASG, s.group)
		if err != nil {
			return st, err
		}
		st.Group = g
		for _, i := range g.Live() {
			in := Instance{Instance: i}
			addr, ok := s.addrs[i.ID]
			if !ok {
				addr, err = awsx.InstanceAddress(ctx, s.cfg.EC2, i.ID)
				switch {
				case errors.Is(err, awsx.ErrNotFound): // not visible yet
				case err != nil:
					return st, err
				case addr.PublicIP != "":
					s.addrs[i.ID] = addr
				}
			}
			in.PublicIP, in.Launch = addr.PublicIP, addr.Launch
			st.Instances = append(st.Instances, in)
		}
	} else {
		st.Group = s.last.Group
		st.Instances = slices.Clone(s.last.Instances)
	}

	// At 0 the group wants no instance: one still there is on its way out.
	if st.Group.Desired == 0 {
		st.State = wake.Cold
		s.missed = 0
		if describe && s.cfg.OnInstances != nil {
			s.cfg.OnInstances(ctx, st.Instances)
		}
		s.last = st
		return st, nil
	}

	draining, unreachable := false, false
	st.State = wake.Warming
	for n := range st.Instances {
		in := &st.Instances[n]
		in.Health = nil
		if in.PublicIP == "" {
			continue
		}
		h, err := s.check(ctx, in.PublicIP)
		if err != nil {
			unreachable = true
			s.cfg.Logger.Debug("the agent didn't answer", slog.String("instance", in.ID), slog.String("error", err.Error()))
			continue
		}
		in.Health = &h
		switch h.State {
		case agent.Ready:
			if st.State != wake.Ready {
				st.State = wake.Ready
				s.mu.Lock()
				s.ip, s.pinned = in.PublicIP, s.pin
				s.mu.Unlock()
			}
		case agent.Draining:
			draining = true
		}
	}
	if st.State != wake.Ready && draining {
		st.State = wake.Draining
	}
	// One slow answer doesn't turn requests away.
	if state == wake.Ready && st.State == wake.Warming && unreachable && s.stillThere(st.Instances) {
		if s.missed++; s.missed < unreachableAfter {
			st.State = wake.Ready
		}
	} else {
		s.missed = 0
	}
	if describe && s.cfg.OnInstances != nil {
		s.cfg.OnInstances(ctx, st.Instances)
	}
	s.last = st
	return st, nil
}

// bootAttrs describe the boot of the ready instance: when each step happened,
// in seconds after the launch (PLAN.md, Agent API), so that a cold start can
// be read from the gateway's log.
func bootAttrs(instances []Instance) []any {
	for _, in := range instances {
		if in.Health == nil || in.Health.State != agent.Ready {
			continue
		}
		attrs := []any{slog.String("instance", in.ID), slog.String("type", in.Type), slog.String("az", in.AZ)}
		b := in.Health.Boot
		if b.Launch == nil {
			return attrs
		}
		var steps []any
		for _, step := range []struct {
			name string
			at   *time.Time
		}{{"agent", b.Agent}, {"image", b.Image}, {"weights", b.Weights}, {"ready", b.Ready}} {
			if step.at != nil {
				steps = append(steps, slog.Float64(step.name, step.at.Sub(*b.Launch).Round(100*time.Millisecond).Seconds()))
			}
		}
		return append(attrs, slog.Group("boot_s", steps...))
	}
	return nil
}

// stillThere reports whether the instance requests go to is still listed.
func (s *Source) stillThere(instances []Instance) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.ContainsFunc(instances, func(i Instance) bool { return i.PublicIP == s.ip })
}

func (s *Source) apply(gen int, st Status) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if gen != s.gen || st.State == s.state {
		return
	}
	attrs := []any{slog.String("state", st.State.String()), slog.String("was", s.state.String())}
	if st.State == wake.Ready {
		attrs = append(attrs, bootAttrs(st.Instances)...)
	}
	s.cfg.Logger.Info("GPU state", attrs...)
	s.state = st.State
	s.Publish(st.State)
}

// check asks the agent at ip for its health, trusting only the certificate
// whose hash is in Parameter Store. A new instance has a new certificate, so a
// failed check reads the hash again the next time.
func (s *Source) check(ctx context.Context, ip string) (agent.Health, error) {
	var h agent.Health
	if s.cert == "" {
		out, err := s.cfg.SSM.GetParameter(ctx, &ssm.GetParameterInput{Name: aws.String(awsx.CertParam(s.cfg.Stack))})
		if err != nil {
			return h, fmt.Errorf("read the certificate's hash: %w", err)
		}
		if out.Parameter != nil {
			s.cert = aws.ToString(out.Parameter.Value)
		}
	}
	if s.pin != s.cert || s.health == nil {
		pin, err := vllm.ParseCertSHA256(s.cert)
		if err != nil {
			s.cert = "" // "unset" until an agent has started
			return h, err
		}
		if s.health != nil {
			s.health.CloseIdleConnections()
		}
		s.pin = s.cert
		s.health = &http.Client{Transport: &http.Transport{TLSClientConfig: vllm.PinnedTLS(pin)}, Timeout: healthTimeout}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.url(ip)+"/healthz", nil)
	if err != nil {
		return h, err
	}
	resp, err := s.health.Do(req)
	if err != nil {
		s.cert = ""
		return h, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return h, fmt.Errorf("GET /healthz: HTTP %d", resp.StatusCode)
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&h); err != nil {
		return h, fmt.Errorf("GET /healthz: %w", err)
	}
	return h, nil
}

func (s *Source) url(ip string) string {
	if s.cfg.Port == agentPort {
		return "https://" + ip
	}
	return "https://" + net.JoinHostPort(ip, strconv.Itoa(s.cfg.Port))
}

// Endpoint returns the OpenAI base URL of the instance that is ready, or was
// last, and the hash its certificate must have.
func (s *Source) Endpoint() (baseURL, certSHA256 string, ok bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ip == "" {
		return "", "", false
	}
	return s.url(s.ip) + "/v1", s.pinned, true
}

// Idle asks the agent of a polled instance how long ago its last completion
// request ended, over the same pinned connection. It needs the stack's key.
func (s *Source) Idle(ctx context.Context, i Instance, key string) (time.Duration, error) {
	s.pollMu.Lock()
	defer s.pollMu.Unlock()
	if s.health == nil || i.PublicIP == "" {
		return 0, errors.New("wake/asg: the agent hasn't answered yet")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.url(i.PublicIP)+"/agent/metrics", nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Authorization", "Bearer "+key)
	resp, err := s.health.Do(req)
	if err != nil {
		return 0, fmt.Errorf("GET /agent/metrics: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("GET /agent/metrics: HTTP %d", resp.StatusCode)
	}
	// vLLM's series follow the agent's, so the answer can be long.
	lines := bufio.NewScanner(io.LimitReader(resp.Body, 8<<20))
	for lines.Scan() {
		value, ok := strings.CutPrefix(lines.Text(), idleMetric+" ")
		if !ok {
			continue
		}
		seconds, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
		if err != nil {
			return 0, fmt.Errorf("GET /agent/metrics: %w", err)
		}
		return time.Duration(seconds * float64(time.Second)), nil
	}
	if err := lines.Err(); err != nil {
		return 0, fmt.Errorf("GET /agent/metrics: %w", err)
	}
	return 0, fmt.Errorf("GET /agent/metrics: no %s", idleMetric)
}
