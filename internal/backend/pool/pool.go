// Package pool puts several frontier backends behind one: the stack's
// fallback model first, then its backup models (PLAN.md, Contracts: Backend
// state and routing).
//
// A request goes to the member that last answered. When a member refuses it
// before answering (throttled, overloaded, or not open to the account), the
// request moves on to the next member at once and the refusing member rests
// for a while, so the next requests skip it. Only when every member has
// refused does the pool wait: 2, 4, 8, then 16 s, at most MaxWait in all,
// trying every member again after each wait. It then returns the last
// refusal, and the router lets the fallback rest and the request wait for
// the GPU. With one member the pool is just that waiting.
//
// A request whose context says NoWait (the GPU is up but full) gets one pass
// over the members and no waiting: the GPU's queue is the better place for
// it.
package pool

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/momoElbn/vramless/internal/backend"
)

// Defaults.
const (
	DefaultMaxWait = 30 * time.Second // the most a request waits in all
	DefaultRest    = 15 * time.Second // a refusing member's rest without Retry-After
	DefaultRecheck = time.Minute      // how long requests stay off the first member
	// closedRest is the rest of a member the account can't use (403, 404):
	// long, since only the person can change that.
	closedRest = 10 * time.Minute
	maxRest    = 15 * time.Minute
)

// Member is one frontier model of the pool.
type Member struct {
	Name    string // the catalog's name for the model, such as glm-5
	Backend backend.Backend
}

// Config configures a pool.
type Config struct {
	// Members in order: the fallback model, then its backups. At least one.
	Members []Member
	// MaxWait is the most one request waits while every member refuses.
	// Zero means DefaultMaxWait.
	MaxWait time.Duration
	// Rest is how long a refusing member is skipped when it gives no
	// Retry-After. Zero means DefaultRest.
	Rest time.Duration
	// Recheck is how long requests stay on a backup before trying the
	// first member again. Zero means DefaultRecheck.
	Recheck time.Duration
	// Logger gets a line each time a request moves on. Nil means
	// slog.Default().
	Logger *slog.Logger

	now   func() time.Time
	sleep func(context.Context, time.Duration) error
}

// Pool is a backend.Backend over its members.
type Pool struct {
	cfg Config
	log *slog.Logger

	mu    sync.Mutex
	cur   int       // the member that last answered
	moved time.Time // when cur left the first member
	rest  []time.Time
}

// Answered is implemented by the streams the pool returns: the name of the
// member that answered.
type Answered interface {
	FrontierModel() string
}

// New returns a pool.
func New(cfg Config) (*Pool, error) {
	if len(cfg.Members) == 0 {
		return nil, errors.New("pool: no members")
	}
	seen := map[string]bool{}
	for _, m := range cfg.Members {
		if m.Name == "" || m.Backend == nil {
			return nil, errors.New("pool: a member needs a name and a backend")
		}
		if seen[m.Name] {
			return nil, fmt.Errorf("pool: %s is listed twice", m.Name)
		}
		seen[m.Name] = true
	}
	if cfg.MaxWait <= 0 {
		cfg.MaxWait = DefaultMaxWait
	}
	if cfg.Rest <= 0 {
		cfg.Rest = DefaultRest
	}
	if cfg.Recheck <= 0 {
		cfg.Recheck = DefaultRecheck
	}
	if cfg.now == nil {
		cfg.now = time.Now
	}
	if cfg.sleep == nil {
		cfg.sleep = sleepCtx
	}
	log := cfg.Logger
	if log == nil {
		log = slog.Default()
	}
	return &Pool{cfg: cfg, log: log, rest: make([]time.Time, len(cfg.Members))}, nil
}

// Names returns the members' names, in order.
func (p *Pool) Names() []string {
	out := make([]string, len(p.cfg.Members))
	for i, m := range p.cfg.Members {
		out[i] = m.Name
	}
	return out
}

// Chat sends req to the members as the package says.
func (p *Pool) Chat(ctx context.Context, req *backend.Request) (backend.Stream, error) {
	var (
		last    error
		waited  time.Duration
		rounds  int
		noWait  = backend.NoWait(ctx)
		members = p.cfg.Members
	)
	for {
		start := p.start()
		for k := range members {
			i := (start + k) % len(members)
			if rounds == 0 && p.resting(i) {
				continue
			}
			st, err := members[i].Backend.Chat(ctx, req)
			if err == nil {
				p.answered(i)
				return &answered{Stream: st, name: members[i].Name}, nil
			}
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			d, ok := p.refusal(err)
			if !ok {
				return nil, err
			}
			last = err
			p.restFor(i, d)
			if next := (i + 1) % len(members); len(members) > 1 && k < len(members)-1 {
				p.log.Info("frontier model refused; trying the next one",
					slog.String("model", members[i].Name), slog.String("next", members[next].Name), slog.String("error", backend.Snippet([]byte(err.Error()), 160)))
			}
		}
		if noWait {
			break
		}
		wait := backoff(rounds)
		if waited+wait > p.cfg.MaxWait {
			break
		}
		if err := p.cfg.sleep(ctx, wait); err != nil {
			return nil, err
		}
		waited += wait
		rounds++
	}
	if last == nil {
		// Every member was resting and the request may not wait.
		return nil, &backend.HTTPError{StatusCode: 429, RetryAfter: strconv.Itoa(int(p.cfg.Rest.Seconds())),
			Body: []byte(`{"error":{"message":"every frontier model is busy","type":"rate_limit_error","code":"frontier_busy"}}`)}
	}
	return nil, last
}

// Health is the first member's.
func (p *Pool) Health(ctx context.Context) error { return p.cfg.Members[0].Backend.Health(ctx) }

func (p *Pool) start() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.cur != 0 && p.cfg.now().Sub(p.moved) >= p.cfg.Recheck {
		return 0
	}
	return p.cur
}

func (p *Pool) answered(i int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if i != p.cur {
		if p.cur == 0 || i == 0 {
			p.moved = p.cfg.now()
		}
		p.cur = i
	}
	p.rest[i] = time.Time{}
}

func (p *Pool) resting(i int) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.cfg.now().Before(p.rest[i])
}

func (p *Pool) restFor(i int, d time.Duration) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.rest[i] = p.cfg.now().Add(d)
}

// refusal says whether err lets the request move on to another member, and
// how long the member rests. A bad request (400, 413, 422 …) doesn't move:
// every member would refuse it too.
func (p *Pool) refusal(err error) (time.Duration, bool) {
	var he *backend.HTTPError
	if !errors.As(err, &he) {
		return p.cfg.Rest, true // the member couldn't be reached
	}
	switch {
	case he.StatusCode == http.StatusTooManyRequests || he.StatusCode == http.StatusRequestTimeout || he.StatusCode >= http.StatusInternalServerError:
		if s, err := strconv.Atoi(strings.TrimSpace(he.RetryAfter)); err == nil && s > 0 {
			return min(time.Duration(s)*time.Second, maxRest), true
		}
		return p.cfg.Rest, true
	case he.StatusCode == http.StatusUnauthorized || he.StatusCode == http.StatusForbidden || he.StatusCode == http.StatusNotFound:
		return closedRest, true
	}
	return 0, false
}

// backoff is the wait after the nth round in which every member refused:
// 2, 4, 8, then 16 s.
func backoff(n int) time.Duration { return time.Duration(2<<min(n, 3)) * time.Second }

func sleepCtx(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

type answered struct {
	backend.Stream
	name string
}

func (a *answered) FrontierModel() string { return a.name }
