package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/momoElbn/vramless/internal/app"
	"github.com/momoElbn/vramless/internal/awsx"
	"github.com/momoElbn/vramless/internal/config"
	"github.com/momoElbn/vramless/internal/meter"
	"github.com/momoElbn/vramless/internal/private"
	"github.com/momoElbn/vramless/internal/tf"
	"github.com/momoElbn/vramless/internal/wake"
	"github.com/momoElbn/vramless/internal/wake/asg"
)

var _ app.GPU = (*stackGPU)(nil)

// process is the part of *exec.Cmd stackGPU uses; the tests replace it.
type process interface {
	Wait() error
	Kill() error
}

// stackGPU is the app's graphics card: it runs `vramless up` and `vramless
// down` as children of this CLI, and reports what AWS, the agent and those
// children say. It loads the stack at every call, so a config change is seen.
type stackGPU struct {
	env  cloudEnv
	load catalogLoader
	flag string // the --stack value
	log  string // ~/.vramless/app-gpu.log, where up and down write

	start func(args []string, out *os.File) (process, error)

	coding  codingLoader // the models' scores; nil: none
	scoring sync.Mutex   // held while AWS is asked for the regions' scores
	saving  sync.Mutex   // held while the settings are saved
	gateway sync.Mutex   // held while the gateway is started or stopped
	closed  bool         // the window is closing: no gateway is started; under gateway
	started func()       // after an up that worked; nil: nothing to do
	unused  func() bool  // the person works without the stack (D75); nil: they don't

	mu         sync.Mutex
	starting   bool    // a Start is under way, from its check to its up's end
	running    process // that up; nil before it runs and once a Stop took it
	signInLog  string  // why the credentials don't work, as last logged
	failure    string  // why the last up failed, until the next Start or Stop
	kept       bool    // failure is why it couldn't be deleted from AWS
	stopping   bool
	restarting bool   // stopping, to start again with other settings
	moved      string // the stack the person moved to in the window; empty: none
	copied     bool   // this start has copied the weights into the bucket, or is at it
}

func newStackGPU(env cloudEnv, load catalogLoader, flag string) *stackGPU {
	home, err := env.home()
	if err != nil {
		home = "."
	}
	return &stackGPU{
		env:   env,
		load:  load,
		flag:  flag,
		log:   filepath.Join(home, ".vramless", "app-gpu.log"),
		start: gpuStart(env),
	}
}

// gpuStart starts this executable with args, writing to out. The file goes
// to the child directly, not through a pipe, so it finishes even if the app
// closes.
func gpuStart(env cloudEnv) func(args []string, out *os.File) (process, error) {
	return func(args []string, out *os.File) (process, error) {
		exe, err := env.executable()
		if err != nil {
			return nil, fmt.Errorf("this executable: %w", err)
		}
		cmd := exec.Command(exe, args...) //nolint:noctx // it outlives the request and the app
		hideChild(cmd)
		cmd.Stdout = out
		cmd.Stderr = out
		if err := cmd.Start(); err != nil {
			return nil, err
		}
		return cmdProcess{cmd}, nil
	}
}

// cmdProcess is *exec.Cmd as a process: Wait is the command's, Kill the
// child's, since exec.Cmd has no Kill of its own.
type cmdProcess struct{ *exec.Cmd }

func (c cmdProcess) Kill() error { return c.Process.Kill() }

// startLog opens the log the next up or down writes to, truncated.
func (g *stackGPU) startLog() (*os.File, error) {
	if err := private.MkdirAll(filepath.Dir(g.log)); err != nil {
		return nil, fmt.Errorf("make %s: %w", filepath.Dir(g.log), err)
	}
	return os.OpenFile(g.log, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
}

// Status never fails: a problem is in the status itself.
func (g *stackGPU) Status(ctx context.Context) app.GPUStatus {
	st := g.status(ctx)
	if g.unused == nil || !g.unused() {
		return st
	}
	switch st.State {
	case "starting", "ready", "stopping":
		return st // AWS bills it, whoever turned it on
	}
	none := app.GPUStatus{State: "none", TodayUSD: st.TodayUSD}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.kept {
		none.Problem = g.failure
	}
	return none
}

// status is the stack's, also while the person works without it.
func (g *stackGPU) status(ctx context.Context) app.GPUStatus {
	st := app.GPUStatus{}
	r, err := g.env.loadStack(g.which())
	if err != nil {
		st.State = "unknown"
		st.Problem = err.Error()
		return st
	}
	st.TodayUSD = g.todayUSD(ctx, r)
	if r.stack.NoGPU() {
		st.State = "none"
		g.mu.Lock()
		st.Problem = g.failure // the gateway didn't start
		g.mu.Unlock()
		return st
	}
	_, isUp, derr := tf.Deployed(r.dir)
	if derr != nil || !isUp {
		g.notDeployed(r, &st)
		st.NoGateway = !g.gatewayAnswers(ctx, r)
		return st
	}
	unknown := func(err error) app.GPUStatus {
		out := g.orSignIn(ctx, err)
		var needs app.Needs
		return app.GPUStatus{State: "unknown", Problem: out.Error(), SignIn: errors.As(out, &needs), TodayUSD: st.TodayUSD}
	}
	clients, src, err := g.source(ctx, r)
	if err != nil {
		return unknown(err)
	}
	polled, err := src.Poll(ctx)
	if err == nil {
		g.logSignIn(nil)
	}
	if errors.Is(err, awsx.ErrNotFound) {
		g.notDeployed(r, &st)
		st.NoGateway = !g.gatewayAnswers(ctx, r) // not before AWS has everything
		return st
	}
	if err != nil {
		return unknown(err)
	}

	var state string
	switch polled.State {
	case wake.Cold:
		state = "off"
	case wake.Warming:
		state = "starting"
	case wake.Ready:
		state = "ready"
	case wake.Draining:
		state = "stopping"
	default:
		state = "unknown"
	}
	g.mu.Lock()
	starting, stopping, restarting, failure := g.starting, g.stopping, g.restarting, g.failure
	g.mu.Unlock()
	away := g.away(r)
	if r.stack.IsTeam() {
		st.Team = "connected"
		if away && !starting {
			st.Team = "away"
		}
	}
	switch {
	case stopping:
		state = "stopping"
	case starting && (polled.State != wake.Ready || restarting):
		// Our own up is under way; AWS agreeing changes nothing.
		state = "starting"
	case away && starting: // the GPU is on for the others, and this computer connects
		state = "starting"
	case away: // whatever it does for the others
		state, st.Problem = "off", failure
	case failure != "" && (polled.State != wake.Ready || r.stack.IsTeam()):
		st.Problem = failure
	}
	st.State = state
	if polled.State == wake.Warming && len(polled.Instances) == 0 {
		if msg := lastFailure(ctx, clients, r.name, g.env.now().Add(-10*time.Minute)); msg != "" {
			st.Note = msg
		}
	}
	if state != "starting" {
		g.mu.Lock()
		g.copied = false // the next start has its own steps
		g.mu.Unlock()
	} else {
		cpu, now := cpuTypes(g.load, r.stack.Model), polled
		g.mu.Lock()
		if restarting { // what runs is the old one, on its way out
			now = asg.Status{}
		}
		st.Boot = bootStep(now, cpu, starting, g.copied, g.env.now())
		if st.Boot.Step == "copy" {
			g.copied = true
		}
		g.mu.Unlock()
		if st.Boot.Step == "gpu" && st.Boot.Refused == "" {
			st.Boot.Refused = refusal(st.Note, polled.Group.Instances)
		}
		if text := crashing(st.Boot); text != "" {
			st.Problem = text
		}
	}
	st.Model = r.stack.Model
	st.Place = city(r.stack.Region)
	if m, err := findModel(g.load, r.stack.Model); err == nil {
		st.Model = m.ID
		if tier := strings.TrimSpace(string(m.Tier)); tier != "" {
			st.Place = capitalize(tier) + " in " + city(r.stack.Region)
		}
	}
	if state == "ready" {
		g.idle(ctx, clients, r, src, polled.Instances, &st)
	}
	return st
}

// source reads the stack's GPU from AWS and from its agent.
func (g *stackGPU) source(ctx context.Context, r stackRef) (*awsx.Clients, *asg.Source, error) {
	clients, err := g.env.awsClients(ctx, r.stack.Region)
	if err != nil {
		return nil, nil, err
	}
	src, err := asg.New(asg.Config{
		ASG: clients.ASG, EC2: clients.EC2, SSM: clients.SSM, Stack: r.name,
		Port: g.env.agentPort, Logger: slog.New(slog.DiscardHandler),
	})
	return clients, src, err
}

// Keep gives a GPU that runs another whole idle timeout.
func (g *stackGPU) Keep(ctx context.Context) error {
	r, err := g.env.loadStack(g.which())
	if err != nil {
		return err
	}
	if r.stack.NoGPU() {
		return errors.New("this stack has no GPU")
	}
	clients, src, err := g.source(ctx, r)
	if err != nil {
		return g.orSignIn(ctx, err)
	}
	polled, err := src.Poll(ctx)
	if err != nil {
		return g.orSignIn(ctx, err)
	}
	i := slices.IndexFunc(polled.Instances, func(i asg.Instance) bool { return i.Health != nil })
	if polled.State != wake.Ready || i < 0 {
		return errors.New("the GPU isn't on any more")
	}
	key, err := awsx.ReadAPIKey(ctx, clients.SSM, r.name)
	if err != nil {
		return err
	}
	if err := src.Keep(ctx, polled.Instances[i], key); err != nil {
		return fmt.Errorf("keep the GPU on: %w", err)
	}
	return nil
}

// gatewayAnswers says whether the stack's gateway runs. It is asked only of a
// stack that isn't in AWS: keepGateway starts none for it (D106).
func (g *stackGPU) gatewayAnswers(ctx context.Context, r stackRef) bool {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	name, err := g.env.gatewayStack(ctx, gatewayBaseURL(r.stack.Gateway.Listen))
	return err == nil && name == r.name
}

// notDeployed is the status of a stack that isn't in AWS: being created by
// this app's own first up, or not there, with why that up failed.
func (g *stackGPU) notDeployed(r stackRef, st *app.GPUStatus) {
	g.mu.Lock()
	defer g.mu.Unlock()
	st.State = "not_deployed"
	st.Problem = g.failure
	if g.stopping { // being removed
		st.State = "stopping"
	}
	if g.starting {
		st.State, st.Model, st.Boot = "starting", r.stack.Model, &app.GPUBoot{Step: "aws"}
		st.Place = city(r.stack.Region)
		if m, err := findModel(g.load, r.stack.Model); err == nil {
			st.Place = capitalize(string(m.Tier)) + " in " + st.Place
		}
	}
}

// idle fills in the idle seconds and the busy note, as `status`'s Idle row.
// On any failure the seconds are left out.
func (g *stackGPU) idle(ctx context.Context, clients *awsx.Clients, r stackRef, src *asg.Source, instances []asg.Instance, st *app.GPUStatus) {
	key, err := awsx.ReadAPIKey(ctx, clients.SSM, r.name)
	if err != nil {
		return
	}
	timeout := time.Duration(r.stack.IdleTimeout)
	if deployed, _, err := tf.Deployed(r.dir); err == nil {
		if d, err := time.ParseDuration(deployed.IdleTimeout); err == nil {
			timeout = d
		}
	}
	i := slices.IndexFunc(instances, func(i asg.Instance) bool { return i.Health != nil })
	if i < 0 {
		return // the agent didn't answer
	}
	idle, err := src.Idle(ctx, instances[i], key)
	if err != nil {
		return
	}
	if n := instances[i].Health.Inflight; n > 0 {
		if n == 1 {
			st.Note = "busy with 1 request"
		} else {
			st.Note = fmt.Sprintf("busy with %d requests", n)
		}
		return
	}
	left := int(max(timeout-idle, 0).Round(time.Second).Seconds())
	st.IdleLeft = &left
	st.IdleFull = int(timeout.Seconds())
}

// todayUSD is what the GPU and the frontier models cost today, as `status`
// computes it, or nil when the usage database can't say. Never 0: null is
// what the interface shows for an unknown cost.
func (g *stackGPU) todayUSD(ctx context.Context, r stackRef) *float64 {
	now := g.env.now().UTC()
	midnight := now.Truncate(24 * time.Hour)
	path, err := meter.DefaultPath()
	if err != nil {
		return nil
	}
	var reqs []meter.Request
	var ups []meter.Uptime
	if _, err := os.Stat(path); err == nil {
		store, err := meter.OpenSQLite(path)
		if err != nil {
			return nil
		}
		defer store.Close()
		filter := meter.Filter{Stack: r.name, Since: midnight, Until: now}
		if reqs, err = store.Requests(ctx, filter); err != nil {
			return nil
		}
		if ups, err = store.Uptimes(ctx, filter); err != nil {
			return nil
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	rep := meter.Summarize(r.name, midnight, now, meter.ByNone, meter.Prices{}, reqs, ups)
	if rep.GPU.UnpricedHours > 0 {
		return nil
	}
	frontier := rep.Total.FrontierCostUSD
	if rep.Total.FrontierRequests > 0 && frontier == nil {
		// Frontier requests with no price yet: read the prices once.
		prices, err := frontierPrices(ctx, g.load, r.cfg, r.stack, g.env.frontier.openRouter)
		if err != nil {
			return nil
		}
		rep = meter.Summarize(r.name, midnight, now, meter.ByNone, prices, reqs, ups)
		if frontier = rep.Total.FrontierCostUSD; frontier == nil {
			return nil
		}
	}
	total := rep.GPU.CostUSD
	if frontier != nil {
		total += *frontier
	}
	if total == 0 {
		return nil
	}
	return &total
}

// Start runs `vramless up` for the stack and returns once it is under way.
// It isn't tied to ctx: closing the app must not stop the start.
func (g *stackGPU) Start(ctx context.Context) error {
	st := g.status(ctx)
	r, err := g.env.loadStack(g.which())
	if err != nil {
		return err
	}
	switch {
	case st.State == "off":
	case st.State == "not_deployed" && config.Configured(r.path, r.name): // saved in the setup, to start later
		if out := g.signedOut(ctx); out != nil {
			return out
		}
	case st.State == "not_deployed":
		return errors.New("the GPU isn't set up yet: choose it in the setup first")
	default:
		return fmt.Errorf("the GPU is %s", st.State)
	}
	cat, err := g.load()
	if err != nil {
		return err
	}
	if err := g.enoughQuota(ctx, cat, r.stack); err != nil {
		return err
	}
	// The frontier model answers from now on, not only once AWS is prepared. A
	// failure is up's to report.
	kctx, cancel := context.WithTimeout(ctx, gatewayAtMost)
	defer cancel()
	_ = g.keepGateway(kctx, false)
	return g.up()
}

// whenGateway calls do once the stack's gateway answers, unless ended comes first.
func (g *stackGPU) whenGateway(r stackRef, ended <-chan struct{}, do func()) {
	tick := time.NewTicker(cmp.Or(g.env.timing.step, 3*time.Second))
	defer tick.Stop()
	for {
		select {
		case <-ended:
			return
		case <-tick.C:
			if gatewayCurrent(context.Background(), g.env, r) {
				do()
				return
			}
		}
	}
}

// gatewayAtMost is how long a Start waits for the gateway.
const gatewayAtMost = 10 * time.Second

// up runs `vramless up` in the background. It also creates the stack in AWS
// the first time: only for a stack that the person set up.
func (g *stackGPU) up() error {
	r, err := g.env.loadStack(g.which())
	if err != nil {
		return err
	}
	g.gateway.Lock()
	err = g.claim(context.Background(), r)
	g.gateway.Unlock()
	if err != nil {
		return err
	}
	g.mu.Lock()
	if g.starting || g.stopping {
		g.mu.Unlock()
		return errors.New("the GPU is starting or stopping already")
	}
	g.starting, g.failure, g.kept, g.copied = true, "", false, false
	g.mu.Unlock()
	failed := func(err error) error {
		g.mu.Lock()
		g.starting = false
		g.mu.Unlock()
		return fmt.Errorf("start the GPU: %w", err)
	}

	out, err := g.startLog()
	if err != nil {
		return failed(err)
	}
	args := []string{"up", "--stack", r.name, "--yes", "--no-code", "--on-capacity", "wait", "--keep-gateway"}
	saved := modTime(r.path)
	p, err := g.start(args, out)
	if err != nil {
		_ = out.Close()
		return failed(err)
	}
	g.mu.Lock()
	stopped := g.stopping // a Stop came between the check and here
	if !stopped {
		g.running = p
	}
	g.mu.Unlock()
	if stopped {
		_ = p.Kill()
	}
	ended := make(chan struct{})
	if g.started != nil && !g.env.services(r.home).Installed(r.name) {
		// The first start: the gateway is there long before the GPU, and with it
		// the frontier model.
		go g.whenGateway(r, ended, g.started)
	}
	go func() {
		werr := p.Wait()
		close(ended)
		_ = out.Close()
		g.mu.Lock()
		defer g.mu.Unlock()
		if g.running != p {
			return // a Stop ended it: not a failure
		}
		g.running, g.starting = nil, false
		if werr != nil {
			// What up says is the reason; the exit error is the fallback.
			if line := g.logged(); line != "" {
				g.failure = line
			} else {
				g.failure = werr.Error()
			}
			return
		}
		if !modTime(r.path).Equal(saved) {
			go g.applySaved(context.Background()) // it started with the settings of before
		} else if g.started != nil {
			go g.started()
		}
	}()
	return nil
}

func modTime(path string) time.Time {
	info, err := os.Stat(path)
	if err != nil {
		return time.Time{}
	}
	return info.ModTime()
}

// Stop kills a running start (that isn't a failure) and brings the stack
// down, waiting for it or for ctx.
func (g *stackGPU) Stop(ctx context.Context) error {
	r, err := g.env.loadStack(g.which())
	if err != nil {
		return err
	}
	if r.stack.NoGPU() {
		return errors.New("this stack has no GPU to stop")
	}
	_, isUp, derr := tf.Deployed(r.dir)
	if derr != nil || !isUp {
		return errors.New("the GPU isn't set up in AWS")
	}
	ended, err := g.down("--stack", r.name, "--keep-gateway")
	if err != nil {
		return err
	}
	defer func() {
		g.mu.Lock()
		g.stopping = false
		g.mu.Unlock()
	}()
	select {
	case err := <-ended:
		if err != nil {
			return fmt.Errorf("the GPU didn't stop: %w", err)
		}
		return nil
	case <-ctx.Done():
		return ctx.Err() // it goes on in the background
	}
}

// down kills a running start (that isn't a failure) and runs `vramless down`
// with args. The GPU is stopping from here on, until the caller says that it no
// longer is; ended gets why it failed, or nil.
func (g *stackGPU) down(args ...string) (ended <-chan error, err error) {
	g.mu.Lock()
	if g.stopping {
		g.mu.Unlock()
		return nil, errors.New("the GPU is stopping already")
	}
	p := g.running
	g.stopping, g.starting, g.running, g.failure, g.kept = true, false, nil, "", false
	g.mu.Unlock()
	defer func() {
		if err != nil {
			g.mu.Lock()
			g.stopping = false
			g.mu.Unlock()
		}
	}()
	if p != nil {
		_ = p.Kill()
	}
	out, err := g.startLog()
	if err != nil {
		return nil, err
	}
	pr, err := g.start(append([]string{"down"}, args...), out)
	if err != nil {
		_ = out.Close()
		return nil, fmt.Errorf("stop the GPU: %w", err)
	}
	done := make(chan error, 1)
	go func() {
		err := pr.Wait()
		_ = out.Close()
		if err != nil {
			if line := g.logged(); line != "" {
				err = errors.New(line)
			}
		}
		done <- err
	}()
	return done, nil
}

// logged is the reason the last up or down gave for failing, from its log.
func (g *stackGPU) logged() string {
	data, err := os.ReadFile(g.log)
	if err != nil {
		return ""
	}
	return logProblem(data)
}

// capitalize upper-cases the first letter, for a tier such as "budget".
func capitalize(s string) string {
	r := []rune(s)
	if len(r) > 0 {
		r[0] = unicode.ToUpper(r[0])
	}
	return string(r)
}
