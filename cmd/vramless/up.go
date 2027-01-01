package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/url"
	"os"
	"os/signal"
	"path"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/momoElbn/vramless/internal/agent"
	"github.com/momoElbn/vramless/internal/awsx"
	"github.com/momoElbn/vramless/internal/catalog"
	"github.com/momoElbn/vramless/internal/config"
	"github.com/momoElbn/vramless/internal/opencode"
	"github.com/momoElbn/vramless/internal/pricing"
	"github.com/momoElbn/vramless/internal/service"
	"github.com/momoElbn/vramless/internal/stackstate"
	"github.com/momoElbn/vramless/internal/tf"
	"github.com/momoElbn/vramless/internal/ui"
	"github.com/momoElbn/vramless/internal/version"
	"github.com/momoElbn/vramless/internal/wake"
	"github.com/momoElbn/vramless/internal/wake/asg"
)

const (
	// envOpencodeConfig is opencode's inline config, merged over its files for
	// that one process.
	envOpencodeConfig = "OPENCODE_CONFIG_CONTENT"
)

// tierModel returns the catalog model a --tier name selects: the tier's
// variant with the largest context, the one a tier means by default.
func tierModel(c *catalog.Catalog, tier string) (catalog.Model, bool) {
	var best catalog.Model
	found := false
	for _, m := range c.Models {
		if m.Tier != catalog.Tier(tier) || !m.Enabled() {
			continue
		}
		if !found || m.Context > best.Context {
			best, found = m, true
		}
	}
	return best, found
}

// timing is how often and how long the commands poll; zero means the default.
type timing struct {
	fast, slow time.Duration // the GPU's state
	ip         time.Duration // the public address
	step       time.Duration // other waits, such as for an instance to stop
	boot       time.Duration // the longest wait for the model to be ready
	mirror     time.Duration // the longest wait for the weights
	gateway    time.Duration // the longest wait for the gateway to answer
}

func (t timing) withDefaults() timing {
	for _, d := range []struct {
		v   *time.Duration
		def time.Duration
	}{
		{&t.fast, asg.DefaultFast}, {&t.slow, asg.DefaultSlow}, {&t.ip, awsx.UpdateInterval},
		// The agent gives up on a boot after an hour.
		{&t.step, 5 * time.Second}, {&t.boot, 65 * time.Minute}, {&t.mirror, time.Hour}, {&t.gateway, 30 * time.Second},
	} {
		if *d.v <= 0 {
			*d.v = d.def
		}
	}
	return t
}

type upOptions struct {
	stack, model, fallback string
	hybrid                 string
	// tier selects a catalog tier's model (budget, premium, team);
	// empty keeps the stack's model.
	tier                string
	chaos               bool
	yes, noCode, dryRun bool
	verbose             bool
	// teamUpdate lets up change what a team's GPU runs, for everyone (Phase 12).
	teamUpdate bool
	// member is the answer to the team questions when up starts again for the
	// team's own stack (askTeam), and base that stack, or the person's own,
	// as the config has it or new.
	member *config.Team
	base   *config.Stack
	// onCapacity says what to do when AWS has no Spot capacity for the GPU:
	// wait, premium (the premium tier) or stop. Empty asks on a terminal and
	// waits otherwise.
	onCapacity string
	// gatewayKept: this is the desktop app's up, which runs the gateway itself.
	gatewayKept bool
	// gpu is "off" for a stack with no GPU (Phase 10D), "on" to give it one
	// back; empty keeps the stack as it is.
	gpu string
	// daysPerWeek and hoursPerDay answer the usage questions; 0 asks.
	daysPerWeek, hoursPerDay int
}

func newUpCmd(load catalogLoader, env cloudEnv) *cobra.Command {
	var o upOptions
	cmd := &cobra.Command{
		Use:   "up",
		Short: "Create what is missing, wake the GPU and open opencode",
		Long: `Start a coding session. "up" creates whatever is missing of the stack in your
AWS account, starts the gateway as a user service, wakes the GPU, waits until
the model is ready and opens opencode on it. Run again, it skips what already
exists.

The GPU turns itself off after idle_timeout without a request; "vramless down"
turns it off at once.

opencode is started with the API key and the Vramless model in its own
environment only: your default model and your shell are left alone.

--model, --fallback and --hybrid are saved in the stack's config, so that the
next "up" and the gateway use them. --dry-run shows what would be created and
what is billed, and changes nothing in AWS.

With --hybrid <frontier model> (hybrid mode), opencode's plan agent answers
from that frontier model, through the stack's provider, and its build agent
from the GPU: planning never wakes the GPU, and is billed per token. It needs
opencode ` + opencode.AgentModelsSince.String() + ` or later; an older one uses the GPU's model for every agent.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
			defer stop()
			return runUp(ctx, cmd, load, env, o)
		},
	}
	f := cmd.Flags()
	f.StringVar(&o.stack, "stack", "", "stack to bring up (default VRAMLESS_STACK, else dev)")
	f.StringVar(&o.model, "model", "", "catalog model to serve (see vramless models list)")
	f.StringVar(&o.tier, "tier", "", "catalog tier to serve: budget, premium or team (see vramless models)")
	f.BoolVar(&o.teamUpdate, "team-update", false, "change the team's shared GPU to this computer's settings and Vramless version, for every member; refused while a teammate is connected")
	f.StringVar(&o.gpu, "gpu", "", "on or off: off serves a frontier model only, with no GPU (the fallback's name picks the model)")
	f.StringVar(&o.onCapacity, "on-capacity", "", "when AWS has no Spot capacity for the GPU: wait, premium (switch to the premium tier; from a team, your own GPU), budget (from a team, your own GPU) or stop (default: ask on a terminal, else wait)")
	f.StringVar(&o.fallback, "fallback", "", "frontier model that answers while the GPU is off (see `vramless models`), your API's name, or off")
	f.StringVar(&o.hybrid, "hybrid", "", "frontier model that answers opencode's plan agent (see `vramless models`), your API's name, or off")
	f.BoolVarP(&o.yes, "yes", "y", false, "don't ask before creating or starting anything billed")
	f.BoolVar(&o.noCode, "no-code", false, "stop before opening opencode")
	f.BoolVar(&o.gatewayKept, "keep-gateway", false, "don't start a gateway again that is current")
	_ = f.MarkHidden("keep-gateway") // the desktop app's; it exists: the line above made it
	f.BoolVar(&o.chaos, "chaos", false, "add the FIS experiment that interrupts the GPU's Spot instance, to test the fallback; an up without it removes it")
	f.BoolVar(&o.dryRun, "dry-run", false, "show the plan and what is billed, without applying")
	f.IntVar(&o.daysPerWeek, "days-per-week", 0, "days a week you code with AI, for the cost estimate (default 5)")
	f.IntVar(&o.hoursPerDay, "hours-per-day", 0, "hours a day you code with AI, for the cost estimate (default 4)")
	f.BoolVarP(&o.verbose, "verbose", "v", false, "show every detail: the Terraform plan, the instance IDs, what is written where")
	return cmd
}

// deployment is everything `up` decided before touching AWS.
type deployment struct {
	stackRef
	model   catalog.Model
	profile catalog.GPUProfile
	catalog *catalog.Catalog
	// configChanged is set when the flags changed the stack's config.
	configChanged bool
	// contextOverride is set when VRAMLESS_CONTEXT chose the context.
	contextOverride bool
	// instanceTypeOverride is set when VRAMLESS_INSTANCE_TYPE narrowed the
	// profile to one instance type.
	instanceTypeOverride bool
	// frontier is the stack's frontier model; route is the inference profile
	// its routing picks on Bedrock; via names where it runs (Bedrock,
	// OpenRouter or your API <name>). Unset with the fallback off.
	frontier catalog.Fallback
	route    catalog.Route
	backups  []backup // the fallback's backups, through Bedrock (D22)
	via      string
	// hybrid is the model that answers opencode's plan agent; nil with
	// hybrid mode off.
	hybrid *frontierUse
	// frontierOnly is a stack with no GPU (Phase 10D): model, profile and
	// hybrid are unset, and frontier is the model that answers everything.
	frontierOnly bool
	// shared is the setup a team already runs with, which this up uses as it
	// is; nil for a solo stack, a new team, and --team-update (Phase 12).
	shared *tf.Vars
	// member is the place on the team the person just chose; nil when nothing
	// was asked.
	member *config.Team
	// chaos adds the FIS experiment template that interrupts the Spot
	// instance (--chaos).
	chaos bool
	// spot is the Spot price range of the profile's instance types, as the
	// compact view shows it next to the instance step; empty when AWS gave
	// no price.
	spot string
	// onCapacity is asked once, when AWS fails to start the GPU: "wait",
	// "budget", "premium" or "stop".
	onCapacity func() (string, error)
	// watchLaunch has an up that doesn't wait for the model look whether AWS
	// has a GPU at all, so that onCapacity is asked then too.
	watchLaunch bool
}

// setSolo makes a team's stack one person's in the config. The membership
// stays there: settleTeam refuses the up when the team exists, and --tier team
// then resumes it.
func (d *deployment) setSolo() {
	if !d.stack.IsTeam() {
		return
	}
	s := d.cfg.Stacks[d.name]
	s.Mode, d.stack.Mode = config.ModeSolo, config.ModeSolo
	d.cfg.Stacks[d.name] = s
	d.configChanged = true
}

func (d deployment) gpu() bool { return !d.frontierOnly && d.model.Tier != catalog.TierTrial }

// prepare reads the config and applies the flags to the stack, creating it
// when it is new.
func prepare(load catalogLoader, env cloudEnv, o upOptions, out io.Writer) (deployment, error) {
	d := deployment{chaos: o.chaos}
	var err error
	if o.tier != "" && o.model != "" {
		return d, errors.New("--tier selects a tier's model: give --tier or --model, not both")
	}
	if d.path, err = config.DefaultPath(); err != nil {
		return d, err
	}
	if d.cfg, err = config.Load(d.path); err != nil {
		return d, err
	}
	d.name = env.stackName(o.stack)
	before, known := d.cfg.Stacks[d.name]
	s := before
	if o.base != nil {
		s, known = *o.base, config.Configured(d.path, d.name)
		dropDefault(d.cfg, d.path)
	} else if !known {
		s = config.Defaults()
		fmt.Fprintf(out, "New stack %q, with the default settings.\n", d.name)
	}
	// The frontier-only conflict is a flag question, answered before the tier
	// is resolved: --gpu off takes no GPU model, whichever it names.
	if o.gpu == string(config.GPUOff) && (o.model != "" || o.tier != "") {
		return d, errors.New("--model and --tier choose a GPU model; with --gpu off the frontier model is named by --fallback")
	}
	if o.tier != "" {
		cat, err := load()
		if err != nil {
			return d, err
		}
		m, ok := tierModel(cat, o.tier)
		if !ok {
			return d, fmt.Errorf("--tier %q: use budget, premium or team", o.tier)
		}
		o.model = m.ID
		if m.Tier == catalog.TierTeam {
			// The team tier is a shared stack: mode: team, so the gateway and
			// the team commands treat it as one (Phase 12).
			s.Mode = config.ModeTeam
		}
	}
	if o.model != "" {
		s.Model = o.model
	}
	if o.fallback != "" {
		s.Fallback = o.fallback
		if o.fallback == config.FallbackOff && s.ColdPolicy == config.ColdFallback {
			s.ColdPolicy = config.ColdWait
			fmt.Fprintln(out, "Without a fallback, requests wait for the GPU (cold_policy: wait).")
		}
	}
	if o.hybrid != "" {
		s.Hybrid = o.hybrid
	}
	switch o.gpu {
	case "":
	case string(config.GPUOn):
		s.GPU = ""
	case string(config.GPUOff):
		if o.model != "" || o.tier != "" {
			return d, errors.New("--model and --tier choose a GPU model; with --gpu off the frontier model is named by --fallback")
		}
		if o.hybrid != "" && o.hybrid != config.HybridOff {
			return d, errors.New("--gpu off and --hybrid split the work between a GPU and a frontier model: they don't go together")
		}
		if o.fallback == config.FallbackOff {
			return d, errors.New("--gpu off: the frontier model answers everything, so --fallback can't be off")
		}
		s.GPU, s.Hybrid = config.GPUOff, config.HybridOff
		if s.Fallback == config.FallbackOff {
			s.Fallback = config.Defaults().Fallback
		}
	default:
		return d, fmt.Errorf("--gpu %q: use on or off", o.gpu)
	}
	d.cfg.Stacks[d.name] = s
	if err := d.cfg.Validate(); err != nil {
		return d, err
	}
	d.configChanged = !known || !reflect.DeepEqual(before, s)
	if d.stack, err = env.current(d.cfg, d.name); err != nil {
		return d, err
	}
	// Solo and team stacks are both brought up here; a team stack is the same
	// shared GPU plus the team table and a membership (Phase 12). Validate
	// above has already refused any other mode.
	if d.home, err = env.home(); err != nil {
		return d, fmt.Errorf("find home directory: %w", err)
	}
	d.dir = tf.StackDir(d.home, d.name)

	if d.catalog, err = load(); err != nil {
		return d, err
	}
	if v := env.getenv(envInstanceType); v != "" && d.stack.NoGPU() {
		return d, fmt.Errorf("%s=%q: stack %q has no GPU, no instance type to choose", envInstanceType, v, d.name)
	}
	if d.stack.NoGPU() {
		// No GPU model, profile or hybrid: the fallback's model answers all.
		d.frontierOnly = true
		d.setSolo()
		d.frontier, d.route, d.backups, d.via, err = resolveFallback(d.catalog, d.cfg, d.stack)
		return d, err
	}
	if d.model, err = findModel(load, d.stack.Model); err != nil {
		return d, fmt.Errorf("stack %q: %w", d.name, err)
	}
	if !d.model.Enabled() {
		return d, fmt.Errorf("model %s can't be deployed yet: its weights and image aren't pinned in this release; use `vramless up --tier budget` meanwhile", d.model.ID)
	}
	// A stack is a team's because someone asked for it (--tier team, or the
	// tier question), not because of its model: one person can have the 96 GB
	// GPU alone, as before Phase 12. The other tiers have no team.
	if d.model.Tier != catalog.TierTeam {
		d.setSolo()
	}
	if d.frontier, d.route, d.backups, d.via, err = resolveFallback(d.catalog, d.cfg, d.stack); err != nil {
		return d, err
	}
	if d.stack.Hybrid != config.HybridOff {
		h, err := resolveHybrid(d.catalog, d.cfg, d.stack)
		if err != nil {
			return d, err
		}
		d.hybrid = &h
	}
	if v := env.getenv(envContext); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 4096 {
			return d, fmt.Errorf("%s=%q: want a number of tokens, at least 4096", envContext, v)
		}
		d.model = d.model.WithContext(n)
		d.contextOverride = true
	}
	d.profile = d.model.Profile()
	if v := env.getenv(envInstanceType); v != "" {
		if !slices.Contains(d.profile.InstanceTypes, v) {
			return d, fmt.Errorf("%s=%q: model %s runs on %s, not %s", envInstanceType, v, d.model.ID, strings.Join(d.profile.InstanceTypes, ", "), v)
		}
		// Only this run's copy: the profile in the catalog and the stack's
		// config keep all their types.
		d.profile.InstanceTypes = []string{v}
		d.instanceTypeOverride = true
	}
	return d, nil
}

// resolveFallback finds the stack's fallback: the model, the inference
// profile its routing picks on Bedrock, its backups there, and where it runs
// (Bedrock, OpenRouter or your API <name>), with the stack's own context and
// max_output in place of the catalog's when it sets them. All are unset with
// the fallback off.
func resolveFallback(cat *catalog.Catalog, cfg *config.Config, stack config.Stack) (fb catalog.Fallback, route catalog.Route, backups []backup, via string, err error) {
	fb, route, backups, via, err = findFallback(cat, cfg, stack)
	if err != nil {
		return fb, route, backups, via, err
	}
	fb, err = withStackLimits(fb, cfg, stack)
	return fb, route, backups, via, err
}

// withStackLimits applies the stack's context and max_output to the model's
// limits, which are what opencode is told. A context above the model's own
// maximum is refused, and so is a context without a max_output when the
// catalog has none for the model: opencode takes both or neither.
func withStackLimits(fb catalog.Fallback, cfg *config.Config, stack config.Stack) (catalog.Fallback, error) {
	if stack.Context == 0 && stack.MaxOutput == 0 {
		return fb, nil
	}
	if _, isAPI := cfg.APIs[stack.Fallback]; isAPI {
		return fb, errors.New("context and max_output in the stack are for a catalog model; for your own API, set them in its apis entry")
	}
	ctx, out := stack.Context, stack.MaxOutput
	if ctx == 0 {
		ctx = fb.Context
	}
	if out == 0 {
		out = fb.MaxOutput
	}
	switch {
	case ctx == 0:
		return fb, fmt.Errorf("max_output is set, but the catalog has no context for %s: set context too", fb.Name)
	case fb.Context > 0 && ctx > fb.Context:
		return fb, fmt.Errorf("context %d is above %s's maximum, %d", ctx, fb.Name, fb.Context)
	case out == 0:
		return fb, fmt.Errorf("the catalog has no max_output for %s, and opencode takes both limits or neither: set max_output too", fb.Name)
	case out >= ctx:
		return fb, fmt.Errorf("max_output %d must be below context %d (the catalog's max_output for %s is %d)", out, ctx, fb.Name, fb.MaxOutput)
	}
	fb.Context, fb.MaxOutput = ctx, out
	return fb, nil
}

// findFallback is resolveFallback with the catalog's limits.
func findFallback(cat *catalog.Catalog, cfg *config.Config, stack config.Stack) (fb catalog.Fallback, route catalog.Route, backups []backup, via string, err error) {
	if stack.Fallback == config.FallbackOff {
		return fb, route, nil, "", nil
	}
	a, isAPI := cfg.APIs[stack.Fallback]
	switch {
	case isAPI:
		return catalog.Fallback{Name: a.Model}, route, nil, "your API " + stack.Fallback, nil
	case stack.Provider == config.ProviderOpenRouter:
		fb, ok := cat.Fallbacks[stack.Fallback]
		if !ok || !fb.OnOpenRouter() {
			return fb, route, nil, "", fmt.Errorf("fallback %q isn't offered through OpenRouter: use %s, an API of yours, or off", stack.Fallback, strings.Join(cat.OnOpenRouter(), ", "))
		}
		return fb, route, nil, "OpenRouter", nil
	}
	if fb, route, err = frontierRoute(cat, stack); err != nil {
		return fb, route, nil, "", err
	}
	if backups, err = backupRoutes(cat, stack); err != nil {
		return fb, route, nil, "", err
	}
	return fb, route, backups, "Bedrock", nil
}

// noticeAnswer is what follows from the notice of a model named by --model.
type noticeAnswer int

const (
	noticeAccepted noticeAnswer = iota // or there is no notice to show
	noticeRefused                      // the stack exists: it stays as it is
	noticeRestart                      // the stack's first up: ask what to serve
)

// askNotice shows the notice of the model --model switches the stack to, and
// asks whether to go on. With no one to ask (--yes, --dry-run, no terminal)
// it prints the notice and goes on. The guided setup asks for itself.
func askNotice(ctx context.Context, u *ui.UI, load catalogLoader, env cloudEnv, in io.Reader, out io.Writer, o upOptions) (noticeAnswer, error) {
	if o.model == "" {
		return noticeAccepted, nil
	}
	cat, err := load()
	if err != nil {
		return noticeAccepted, err
	}
	m, ok := cat.Find(o.model)
	if !ok || !m.Enabled() || m.Notice == "" {
		return noticeAccepted, nil // prepare refuses a model that can't be deployed
	}
	path, err := config.DefaultPath()
	if err != nil {
		return noticeAccepted, err
	}
	name := env.stackName(o.stack)
	known := config.Configured(path, name)
	if known {
		cfg, err := config.Load(path)
		if err != nil {
			return noticeAccepted, err
		}
		if cfg.Stacks[name].Model == m.ID {
			return noticeAccepted, nil // answered when it was chosen
		}
	}
	ask := &asker{ctx: ctx, p: env.ask(in, out), interactive: env.terminal(in) && !o.yes && !o.dryRun}
	if !ask.interactive {
		u.Notef("%s", noticeText(m))
	}
	yes, err := confirmNotice(ask, m)
	switch {
	case err != nil:
		return noticeAccepted, err
	case yes:
		return noticeAccepted, nil
	case known:
		return noticeRefused, nil
	}
	return noticeRestart, nil
}

// needsSetup reports whether this up is the first of its stack and no flag
// says what to serve: the person has not chosen anything yet.
func needsSetup(env cloudEnv, o upOptions) bool {
	if o.model != "" || o.tier != "" || o.fallback != "" || o.hybrid != "" || o.gpu != "" {
		return false
	}
	path, err := config.DefaultPath()
	if err != nil {
		return false
	}
	return !config.Configured(path, env.stackName(o.stack))
}

// envContext overrides the model's context for one run, as the budget
// model's context sweep does. It is never saved.
const envContext = "VRAMLESS_CONTEXT"

// envInstanceType narrows the stack's GPU profile to one of its instance
// types for one run, as the budget tier's live checks do. It is never saved,
// and it must name one of the profile's types.
const envInstanceType = "VRAMLESS_INSTANCE_TYPE"

// vars are the Terraform inputs of the deployment. The /32 rule is not one of
// them: the CLI and the gateway own it.
func (d deployment) vars(bucket string, createBucket bool, agentSHA string) tf.Vars {
	m := d.model
	// The engine's arguments, but --host and --port. vLLM is told where the
	// weights are and the names it answers to; llama.cpp only the names, as
	// its args name the model's file. Strata's are its image's settings,
	// and it answers to any name.
	names := []string{servedName(m)}
	if servedName(m) != m.ID {
		names = append(names, m.ID)
	}
	var args []string
	switch m.EngineName() {
	case catalog.EngineLlamaCpp:
		args = []string{"--alias", strings.Join(names, ",")}
	case catalog.EngineStrata:
	default:
		args = append([]string{"--model", "s3://" + bucket + "/models/" + m.HFRepo + "/" + m.Revision + "/", "--served-model-name"}, names...)
	}
	// The Terraform module reads gpu_profile only to tell a CPU stack from a
	// GPU one ("cpu" has no GPU); dev-tiny, the CPU model, is the CPU one.
	gpuProfile := "gpu"
	if m.Tier == catalog.TierTrial {
		gpuProfile = "cpu"
	}
	return tf.Vars{
		Stack:           d.name,
		Region:          d.stack.Region,
		VramlessVersion: releaseVersion(),
		GPUProfile:      gpuProfile,
		InstanceTypes:   d.profile.InstanceTypes,
		RootGB:          d.profile.RootGB,
		SpotAllocation:  d.profile.SpotAllocation,
		ModelRepo:       m.HFRepo,
		ModelRevision:   m.Revision,
		ServedName:      servedName(m),
		Engine:          string(m.EngineName()),
		EngineImage:     m.Image,
		ModelFiles:      m.Files,
		EngineLinks:     m.Links,
		EngineArgs:      append(args, m.Args...),
		AgentSHA256:     agentSHA,
		IdleTimeout:     d.stack.IdleTimeout.String(),
		MaxUptime:       d.stack.MaxUptime.String(),
		CreateBucket:    createBucket,
		EnableChaos:     d.chaos,
		// The team tier adds the stack's DynamoDB team table (Phase 12).
		Team: d.stack.IsTeam(),
	}
}

// planVars are the Terraform inputs up plans with: the deployment's, or the
// ones a team already runs with, so that joining it changes nothing.
func (d deployment) planVars(bucket string, createBucket bool, agentSHA string) tf.Vars {
	if d.shared == nil {
		return d.vars(bucket, createBucket, agentSHA)
	}
	v := *d.shared
	v.CreateBucket = createBucket
	return v
}

// chaosNote says how to start the FIS experiment --chaos created.
func chaosNote(u *ui.UI, stack, region string) {
	name := "vramless-" + stack + "-spot-interruption"
	u.Notef("The Spot interruption experiment is ready (FIS template %s). Its ID:", name)
	u.Notef("  aws fis list-experiment-templates --region %s --query \"experimentTemplates[?tags.Name=='%s'].id\" --output text", region, name)
	u.Notef("Starting it gives the GPU its two-minute notice; FIS bills each action:")
	u.Notef("  aws fis start-experiment --region %s --experiment-template-id <ID>", region)
}

// mirrorMarker is the object written once a model's weights are all mirrored.
func mirrorMarker(m catalog.Model) string {
	return "models/" + m.HFRepo + "/" + m.Revision + ".complete"
}

// weightsMirrored reports whether the bucket holds the files the model uses:
// the revision's marker exists and, when the model uses part of the
// repository, its list has a file for each pattern. A marker written for
// other files of the repository doesn't count.
func weightsMirrored(ctx context.Context, bucket awsx.Bucket, m catalog.Model) (bool, error) {
	data, err := bucket.Get(ctx, mirrorMarker(m))
	if errors.Is(err, awsx.ErrNotFound) {
		return false, nil
	}
	if err != nil || len(m.Files) == 0 {
		return err == nil, err
	}
	var list struct {
		Files []struct {
			Path string `json:"path"`
		} `json:"files"`
	}
	if json.Unmarshal(data, &list) != nil {
		return false, nil // the agent mirrors again what it can't read
	}
	for _, p := range m.Files {
		if !slices.ContainsFunc(list.Files, func(f struct {
			Path string `json:"path"`
		}) bool {
			ok, _ := path.Match(p, f.Path)
			return ok
		}) {
			return false, nil
		}
	}
	return true, nil
}

// accountFile records which account a stack's Terraform state belongs to.
const accountFile = "account"

// checkSameTarget refuses to plan a stack over the state of another region or
// account: Terraform would lose track of what it created there.
func checkSameTarget(d deployment, account string) error {
	deployed, hasState, err := tf.Deployed(d.dir)
	if err != nil || !hasState {
		return err
	}
	if deployed.Region != "" && deployed.Region != d.stack.Region {
		return fmt.Errorf("stack %q is deployed in %s, not %s: run `VRAMLESS_REGION=%s vramless down --remove` first",
			d.name, deployed.Region, d.stack.Region, deployed.Region)
	}
	old, err := os.ReadFile(filepath.Join(d.dir, accountFile))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if was := strings.TrimSpace(string(old)); was != account {
		return fmt.Errorf("stack %q is deployed in the AWS account ********%s, and these credentials belong to another one: switch back with AWS_PROFILE, or run `vramless down --remove` with that account first",
			d.name, was[max(len(was)-4, 0):])
	}
	return nil
}

// groupResource is the address of the instance group in the stack's Terraform.
const groupResource = "aws_autoscaling_group.gpu"

// checkStateHasTheGroup refuses to apply when the stack's instance group is in
// AWS but not in this machine's Terraform state: another machine ran `up` for
// a stack of the same name. Terraform would try to create the stack's role,
// log group and parameters again, fail on the ones that exist, and leave a
// half-built second network behind.
func checkStateHasTheGroup(stack, group string, resources []string) error {
	if slices.Contains(resources, groupResource) {
		return nil
	}
	if len(resources) == 0 {
		return fmt.Errorf("stack %q is already set up in AWS (its instance group %s is there), but there is no Terraform state for it in S3: "+
			"an older Vramless set it up and kept the state on that computer. Run `vramless up` there with this version, which moves the state to S3, and then here. "+
			"Or give this computer a stack of its own: `$env:VRAMLESS_STACK = \"name\"` in PowerShell, `export VRAMLESS_STACK=name` elsewhere, then `vramless init` again", stack, group)
	}
	return fmt.Errorf("stack %q is already set up in AWS (its instance group %s is there), but its state in S3 holds %d resources and not that group: an earlier failed attempt left them. "+
		"`vramless down --remove` deletes them, and the stack's API key with them; or give this computer a stack of its own with VRAMLESS_STACK and run `vramless init` again",
		stack, group, len(resources))
}

func runUp(ctx context.Context, cmd *cobra.Command, load catalogLoader, env cloudEnv, o upOptions) error {
	in, out, errOut := cmd.InOrStdin(), cmd.OutOrStdout(), cmd.ErrOrStderr()
	env.timing = env.timing.withDefaults()
	u := env.output(out)
	u.SetVerbose(o.verbose)
	// A step still running when up stops is marked as what failed.
	defer u.Stop()
	say := sayer(u)
	if err := validUsage(o); err != nil {
		return err
	}
	switch o.onCapacity {
	case "", "wait", "budget", "premium", "stop":
	default:
		return fmt.Errorf("--on-capacity %q: use wait, budget, premium or stop", o.onCapacity)
	}
	// The first up of a stack, with no flag saying what to serve, runs the
	// same guided setup as init: tier, frontier help and provider, with the
	// recommended answer first, so that Enter all the way works.
	guided := false
	if !o.yes && !o.dryRun && env.terminal(in) && needsSetup(env, o) {
		if err := runInit(ctx, in, out, load, env, initOptions{stack: o.stack, fromUp: true, saved: &o.stack}); err != nil {
			return err
		}
		guided = true
		u.Linef("")
	}
	switch answer, err := askNotice(ctx, u, load, env, in, out, o); {
	case err != nil:
		return err
	case answer == noticeRefused:
		u.Notef("Nothing was changed: the stack keeps its model.")
		return nil
	case answer == noticeRestart:
		// The first up of the stack: from the first question, as if no model
		// had been named.
		if err := runInit(ctx, in, out, load, env, initOptions{stack: o.stack, fallback: o.fallback, hybrid: o.hybrid, fromUp: true, saved: &o.stack}); err != nil {
			return err
		}
		o.model, o.gpu, guided = "", "", true
		u.Linef("")
	}
	d, err := prepare(load, env, o, u.Details())
	if err != nil {
		return err
	}
	if d.frontierOnly {
		return runUpFrontierOnly(ctx, cmd, env, o, d, u, guided)
	}
	// Every up opens with the headline, then small boxes for what it serves:
	// the model and the frontier models that help it. The sentences that
	// explain them are in the plain output and --verbose.
	if u.Pretty() && !guided { // a guided setup showed them
		u.Headline(version.Get().Short())
		u.Cards(upCards(d)...)
		u.Linef("")
	}
	u.Detailf("Stack %s in %s, model %s\n", d.name, d.stack.Region, d.model.ID)
	if d.instanceTypeOverride {
		u.Detailf("Instance type %s for this run only (%s).\n", d.profile.InstanceTypes[0], envInstanceType)
	}

	// What can be checked on this machine comes before anything in AWS.
	services := env.services(d.home)
	var opencodePath string
	if !o.dryRun {
		if !services.Supported() {
			return service.ErrUnsupported
		}
		if !o.noCode {
			if opencodePath, err = checkOpencode(ctx, env.opencodeEnv); err != nil {
				return err
			}
		}
	}
	agentData, _, agentErr := env.agentBinary()
	if agentErr != nil && !o.dryRun {
		return agentErr
	}

	clients, err := env.awsClients(ctx, d.stack.Region)
	if err != nil {
		return err
	}
	d.onCapacity = capacityChoice(ctx, u, env, clients, in, out, o, d)
	d.watchLaunch = d.stack.IsTeam() && (env.terminal(in) && !o.yes || o.onCapacity != "")
	check := u.Step(say("Checking your account", "Checking the account:"))
	account, checks := awsx.Preflight(ctx, clients, awsx.Requirements{
		InstanceTypes: d.profile.InstanceTypes, GPU: d.gpu(), Service: !o.dryRun,
	})
	if err := reportAccount(u, check, checks); err != nil {
		return err
	}
	// Before the state is looked for: it is in this region's bucket.
	if err := checkSameTarget(d, account); err != nil {
		return err
	}
	// A stack the account has and this computer doesn't may be someone else's.
	ask := &asker{ctx: ctx, p: env.ask(in, out), interactive: env.terminal(in) && !o.yes && !o.dryRun}
	if o.base == nil {
		name, err := askWhose(ctx, ask, env, clients, account, d.stack.Region, d.cfg, d.path, d.name, d.stack.IsTeam())
		if err != nil {
			return err
		}
		if name != d.name {
			base := stackIn(d.cfg, d.path, name, d.stack)
			lostFrontier(u, d.stack, base, name)
			u.Notef("Yours is stack %s · `%s` from now on", name, nextAfterInit(name))
			o.stack, o.base = name, &base
			u.Linef("")
			return runUp(ctx, cmd, load, env, o)
		}
	}
	// Joining a team asks which context, before anything is made.
	again, err := askTeam(ctx, u, ask, env, clients, account, &d, &o)
	if err != nil {
		return err
	}
	if again {
		u.Linef("")
		return runUp(ctx, cmd, load, env, o)
	}
	// A stack that is a team's in the account is the team's here too, with
	// the settings it runs with.
	if err := settleTeam(ctx, u, clients, account, &d, o); err != nil {
		return err
	}
	// A team tier joins the account's team, or creates it when there is none
	// (Phase 12). A team under another name is refused, naming the command
	// that joins it.
	if err := checkTeamDiscovery(ctx, u, clients, account, &d); err != nil {
		return err
	}
	// The state is in the account's state bucket, where every computer finds
	// it. With no bucket yet (a first setup), nothing is made before the
	// question below: the plan starts from nothing, and the bucket is made
	// once the answer is yes.
	stateOpts := stackstate.Options{
		Account: account, Region: d.stack.Region, Stack: d.name, Dir: d.dir, Version: releaseVersion(), ReadOnly: o.dryRun,
		GroupExists: func(ctx context.Context) (bool, error) {
			_, err := awsx.DescribeGroup(ctx, clients.ASG, awsx.GroupName(d.name))
			switch {
			case err == nil:
				return true, nil
			case errors.Is(err, awsx.ErrNotFound):
				return false, nil
			}
			return false, err
		},
	}
	store, err := stackstate.Prepare(ctx, clients.S3, stateOpts)
	if err != nil {
		return err
	}
	if store != nil && store.Moved {
		u.Notef("%s", say("The stack's state moved from this computer to S3: any computer signed in to this account can use the stack now",
			fmt.Sprintf("The Terraform state of stack %s moved from this computer to s3://%s: any computer signed in to this account can run up and down on it.", d.name, store.Bucket.Name)))
	}
	if d.stack.Fallback != config.FallbackOff {
		frontierCheck(ctx, u, clients, d)
	}
	if d.hybrid != nil {
		hybridStatement(ctx, u, clients, d.name, *d.hybrid)
	}
	switch {
	case d.model.Tier == catalog.TierBudget:
		budgetContext(u, d)
	case d.contextOverride:
		u.Notef("%s: %s tokens of context for this run (%s), and up to %s per answer.", envContext, thousands(d.model.Context), d.model.ContextArg(), thousands(d.model.MaxOutput))
	}

	planning := u.Step(say("Preparing the AWS setup", "\nPlanning the AWS setup (terraform plan)..."))
	var remote *tf.Remote
	if store != nil {
		r := store.Remote()
		r.NoLock = o.dryRun
		remote = &r
	}
	runner, err := env.terraform(ctx, d.home, d.name, remote, u.Details())
	if err != nil {
		return err
	}
	resources, err := runner.Resources(ctx)
	if err != nil {
		return err
	}
	bucket := awsx.Bucket{S3: clients.S3, Name: awsx.BucketName(account, d.stack.Region), Account: account}
	exists, err := bucket.Exists(ctx)
	if err != nil {
		return err
	}
	// A bucket this stack made stays in its state; one that is there already,
	// from another stack or kept by `down --remove`, is only used.
	inState := slices.ContainsFunc(resources, func(a string) bool { return strings.HasPrefix(a, "aws_s3_bucket.models") })
	agentSHA := ""
	if agentErr == nil {
		agentSHA = awsx.SHA256(agentData)
	}
	plan, err := runner.Plan(ctx, d.planVars(bucket.Name, inState || !exists, agentSHA))
	if err != nil {
		return fmt.Errorf("%w (Terraform's output is in %s)", err, tf.LogPath(d.dir))
	}

	if d.shared != nil && plan.Changes() && !unfinished(plan) {
		// The settings are the team's, so what differs is this version's
		// Terraform. Applying it could replace the GPU under a teammate, and
		// theirs would then change it back.
		u.Notef("The team's GPU was set up by Vramless %s and keeps that setup; this computer has %s · `vramless up --team-update` updates it for everyone", d.shared.VramlessVersion, releaseVersion())
		plan = tf.Plan{}
	}

	groupName := awsx.GroupName(d.name)
	running := false
	group, err := awsx.DescribeGroup(ctx, clients.ASG, groupName)
	switch {
	case err == nil:
		running = group.Desired > 0 && len(group.Live()) > 0
	case !errors.Is(err, awsx.ErrNotFound):
		return err
	}
	if err == nil {
		if err := checkStateHasTheGroup(d.name, groupName, resources); err != nil {
			return err
		}
	}
	mirrored := false
	if exists {
		if mirrored, err = weightsMirrored(ctx, bucket, d.model); err != nil {
			return err
		}
	}
	if d.shared != nil && !mirrored && running && !o.dryRun {
		return fmt.Errorf("the weights of team %s are still being copied, from the computer that set it up: run `vramless up` again in a few minutes. If that computer stopped, `vramless up --team-update` starts the copy again", d.name)
	}
	planning.Hide()
	printPlan(u.Details(), plan)

	// The first setup, and a dry run, say what a month costs; an up that
	// only starts the instance says what an hour does.
	fresh := len(resources) == 0
	interactive := env.terminal(in) && !o.yes
	if fresh || o.dryRun {
		var use *usage
		prices, priceErr := pricing.Now(ctx, clients, d.profile.InstanceTypes)
		if priceErr == nil {
			got, err := askUsage(ctx, u, env.ask(in, out), o, interactive)
			if err != nil {
				return err
			}
			use = &got
		}
		if priceErr == nil {
			d.spot = spotRange(prices)
		}
		u.Linef("")
		showCost(u, d, mirrored, use, prices, priceErr)
	} else if plan.Changes() || !running {
		d.spot = hourlyNote(ctx, u, clients, d)
	}

	if o.dryRun {
		printSteps(out, d, mirrored, services, o.noCode)
		if agentErr != nil {
			u.Notef("\nNote: %v", agentErr)
		}
		u.Notef("\nDry run: nothing was created, started or changed in AWS.")
		return nil
	}

	// A GPU that already runs what is wanted costs nothing more to use.
	if plan.Changes() || !running {
		question := "Start the instance?"
		switch {
		case fresh:
			question = say("Set it up and start the instance?", "Create this and start the instance?")
		case plan.Changes() && o.teamUpdate:
			question = "Update the team's GPU and start it? This changes it for every member."
		case plan.Changes():
			question = say("Update the AWS setup and start the instance?", "Create this and start the instance?")
		}
		u.Linef("")
		if err := env.confirm(in, out, o.yes, question); err != nil {
			return err
		}
	}
	if d.configChanged {
		if err := config.Save(d.path, d.cfg); err != nil {
			return err
		}
		u.Detailf("Saved %s", d.path)
	}

	// The gateway would wake the GPU under our feet while it is replaced.
	mirrorFirst := d.gpu() && !mirrored
	if mirrorFirst || (running && plan.Changes()) {
		if err := services.Remove(ctx, d.name); err != nil {
			return err
		}
	}

	key, created, err := awsx.EnsureAPIKey(ctx, clients.SSM, d.name, releaseVersion())
	if err != nil {
		return err
	}
	if created {
		u.Detailf("Made an API key, stored in SSM as %s", awsx.APIKeyParam(d.name))
	}

	if plan.Changes() {
		if store == nil {
			// The first setup in this account and region, and the answer was
			// yes: the state bucket is made, and the plan is made again against it.
			stateOpts.Create = true
			if store, err = stackstate.Prepare(ctx, clients.S3, stateOpts); err != nil {
				return err
			}
			r := store.Remote()
			if runner, err = env.terraform(ctx, d.home, d.name, &r, u.Details()); err != nil {
				return err
			}
			if _, err = runner.Plan(ctx, d.planVars(bucket.Name, inState || !exists, agentSHA)); err != nil {
				return fmt.Errorf("%w (Terraform's output is in %s)", err, tf.LogPath(d.dir))
			}
		}
		if err := os.WriteFile(filepath.Join(d.dir, accountFile), []byte(account+"\n"), 0o600); err != nil {
			return err
		}
		title := say("Updating the AWS setup", "Creating the AWS setup (terraform apply); this takes a few minutes...")
		if fresh {
			title = say("Creating the AWS setup", title)
		}
		apply := u.Step(title)
		apply.Detail("a few minutes")
		if err := runner.Apply(ctx); err != nil {
			apply.Fail(say("The AWS setup failed", "The AWS setup failed."))
			return fmt.Errorf("%w (Terraform's output is in %s; run `vramless up` again, or `vramless down --remove` to undo)", err, tf.LogPath(d.dir))
		}
		apply.Done(say("AWS setup ready", "AWS setup is up to date."))
	}
	if d.chaos {
		chaosNote(u, d.name, d.stack.Region)
	}

	// The team table exists now (this up made it, or it was already there):
	// join or resume on it, and reserve the member's context (Phase 12).
	teamCtx, err := joinTeam(ctx, u, env, clients, &d)
	if err != nil {
		return err
	}

	tags := awsx.Tags(d.name, releaseVersion())
	tagging := url.Values{}
	for k, v := range tags {
		tagging.Set(k, v)
	}
	// A team's instance checks its agent against the recorded checksum: only
	// that very agent may be written where it looks.
	if d.shared == nil || d.shared.VramlessVersion == releaseVersion() && d.shared.AgentSHA256 == agentSHA {
		agentKey := "agent/" + releaseVersion() + "/vramless-agent"
		uploaded, err := bucket.Upload(ctx, agentKey, agentData, tagging.Encode())
		if err != nil {
			return err
		}
		if uploaded {
			u.Detailf("Uploaded the agent to s3://%s/%s", bucket.Name, agentKey)
		}
	}

	if err := openPort(ctx, u, env, clients, d); err != nil {
		return err
	}

	var others []string // teammates on the GPU now
	if d.shared != nil {
		if others, err = activeTeammates(ctx, clients, d); err != nil {
			return err
		}
	}
	if len(others) == 0 {
		if err := replaceOutdated(ctx, u, env, clients, groupName); err != nil {
			return err
		}
	}
	if mirrorFirst {
		if err := mirrorWeights(ctx, u, env, clients, bucket, d); err != nil {
			return err
		}
	}

	connect := u.Step(say("Connecting opencode", "\nConnecting opencode..."))
	var hybrid *opencode.Model
	if d.hybrid != nil {
		hybrid = hybridModel(*d.hybrid)
	}
	// The team tier tells opencode the context the member reserved, not the
	// server's measured maximum: the server keeps running at the maximum, and
	// the member's limit is what opencode plans around and the slot they hold
	// (Phase 12).
	opencodeModel := d.model
	if teamCtx > 0 {
		opencodeModel.Context = int(teamCtx)
		opencodeModel.MaxOutput = catalog.MaxOutputFor(int(teamCtx))
	}
	planModel := ""
	if note, err := configureOpencode(ctx, env.opencodeEnv, d.stack, opencodeModel, hybrid, false, u.Details(), errOut); err != nil {
		if !o.noCode {
			return err
		}
		connect.Hide()
		u.Alertf("opencode's config was not changed: %v", err)
	} else {
		connect.Done(say("opencode connected", ""))
		switch {
		case note != "":
			u.Alertf("%s", note)
		case hybrid != nil:
			planModel = "vramless/" + hybrid.ID
		}
	}
	if err := gatewayForUp(ctx, u, env, d, o.gatewayKept); err != nil {
		return err
	}
	if err := releaseGPU(d.dir); err != nil {
		return err
	}
	// With the fallback taking cold requests, opencode needn't wait for the
	// model: the frontier model answers until the gateway sees it ready.
	// --no-code still waits, for the scripts that need the model.
	wait := wakeAndWait
	if !o.noCode && d.stack.ColdPolicy == config.ColdFallback && d.stack.Fallback != config.FallbackOff {
		wait = wakeOnly
	}
	if err := wait(ctx, u, env, clients, d); err != nil {
		var sw errSwitchTier
		switch {
		case errors.As(err, &sw) && d.stack.IsTeam():
			return moveOffTeam(ctx, cmd, load, env, u, clients, services, account, d, o, sw.tier)
		case errors.As(err, &sw):
			// Turned off first, so that the other tier starts from nothing.
			if err := turnOff(ctx, env, clients, awsx.GroupName(d.name)); err != nil {
				return err
			}
			u.Linef("")
			u.Notef("Switching to the premium tier (%s).", sw.model)
			next := o
			next.model, next.tier, next.onCapacity = sw.model, "", "wait" // once
			return runUp(ctx, cmd, load, env, next)
		case errors.Is(err, errStopWaiting) && len(others) > 0:
			u.Linef("")
			u.Donef("Stopped waiting. The team's GPU still starts when AWS has capacity, for %s, and turns itself off when idle.", strings.Join(others, ", "))
			return nil
		case errors.Is(err, errStopWaiting):
			if err := turnOff(ctx, env, clients, awsx.GroupName(d.name)); err != nil {
				return err
			}
			u.Linef("")
			u.Donef("Stopped. Nothing is running or billed. Try again later: `vramless up`")
			return nil
		}
		return err
	}

	if o.noCode {
		printClientSetup(u, d)
		return nil
	}
	u.Linef("")
	u.Notef("%s", say("Opening opencode…", "Opening opencode..."))
	environ, err := opencodeEnviron(env.environ(), key, "vramless/"+servedName(d.model), planModel)
	if err != nil {
		fmt.Fprintf(errOut, "warning: %v\n", err)
	}
	// --standalone: a private server, which gets this environment. The
	// background service keeps the one it was started with.
	if err := env.launch(ctx, opencodePath, []string{"--standalone"}, environ, in, out, errOut); err != nil {
		return fmt.Errorf("opencode: %w", err)
	}
	u.Linef("")
	u.Notef(say("The GPU turns itself off after %s without a request · `vramless down` turns it off now",
		"The GPU turns itself off after %s without a request; `vramless down` turns it off now."), d.stack.IdleTimeout)
	return nil
}

// sayer picks the words for the compact view or for a plain output.
func sayer(u *ui.UI) func(pretty, plain string) string {
	return func(pretty, plain string) string {
		if u.Pretty() {
			return pretty
		}
		return plain
	}
}

// reportAccount ends the account step. The compact view shows one line when
// all is well, and the problems only; elsewhere every check is listed.
// budgetContext says what the budget model is and how much context it has,
// before anything is applied: on its smaller GPU a longer context is slower,
// so the context is chosen from a measurement (scripts/check-budget-model.sh).
func budgetContext(u *ui.UI, d deployment) {
	build := "quantized"
	if b, ok := d.model.Setting("MODEL"); ok {
		build = b
	}
	what := fmt.Sprintf("The budget model is %s (%s) on one GPU (%s), served by %s", d.model.Family, build, strings.Join(d.profile.InstanceTypes, ", "), d.model.EngineTitle())
	if d.contextOverride {
		u.Detailf("%s, with %s tokens of context for this run (%s) and up to %s per answer.", what, thousands(d.model.Context), envContext, thousands(d.model.MaxOutput))
		return
	}
	if d.model.Context == 0 {
		u.Alertf("%s. Its context isn't measured yet: scripts/check-budget-model.sh measures it, and until then %s chooses it and opencode isn't told a limit.", what, d.model.EngineTitle())
		return
	}
	u.Detailf("%s, with %s tokens of context as measured and up to %s per answer.", what, thousands(d.model.Context), thousands(d.model.MaxOutput))
}

// thousands writes n with a comma between groups of three digits.
func thousands(n int) string {
	s := strconv.Itoa(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

func reportAccount(u *ui.UI, step *ui.Step, checks []awsx.Check) error {
	failed := 0
	var problems []awsx.Check
	for _, c := range checks {
		if c.Problem != "" {
			problems = append(problems, c)
			if !c.Warning {
				failed++
			}
		}
	}
	if u.Pretty() {
		if failed > 0 {
			step.Fail("Your account isn't ready")
		} else {
			step.Done("Account ready")
		}
		showChecks(u, problems)
	} else {
		step.Hide()
		showChecks(u, checks)
	}
	if failed > 0 {
		return fmt.Errorf("%d check(s) failed; fix them and run `vramless up` again", failed)
	}
	return nil
}

// checkOpencode returns the path of an opencode `up` can open.
func checkOpencode(ctx context.Context, env opencodeEnv) (string, error) {
	v, err := opencode.DetectVersion(ctx, env.look, env.run)
	if errors.Is(err, opencode.ErrNotInstalled) {
		return "", fmt.Errorf("%w: install opencode %d.x (https://opencode.ai/docs), or use --no-code", err, opencode.SupportedMajor)
	}
	if err != nil {
		return "", fmt.Errorf("find the opencode version: %w", err)
	}
	if err := v.Check(); err != nil {
		return "", fmt.Errorf("%w; install opencode %d.x, or use --no-code", err, opencode.SupportedMajor)
	}
	return env.look("opencode")
}

// opencodeEnviron is environ with the API key and the model for one opencode
// process, and in hybrid mode the plan agent's model (planModel; "" leaves
// it alone). They go in its inline config, which wins over its files and
// changes none of them.
func opencodeEnviron(environ []string, key, model, planModel string) ([]string, error) {
	var out []string
	inline, existing := map[string]any{}, ""
	for _, kv := range environ {
		switch name, value, _ := strings.Cut(kv, "="); name {
		case envAPIKey:
		case envOpencodeConfig:
			existing = value
		default:
			out = append(out, kv)
		}
	}
	var warning error
	if existing != "" && json.Unmarshal([]byte(existing), &inline) != nil {
		// Theirs is left as it is; only the model selection is lost.
		return append(out, envAPIKey+"="+key, envOpencodeConfig+"="+existing),
			fmt.Errorf("%s isn't plain JSON, so the model isn't selected: pick %s in opencode with /models%s", envOpencodeConfig, model, planNote(planModel))
	}
	if inline == nil {
		inline = map[string]any{}
	}
	inline["model"] = model
	if planModel != "" {
		agents, _ := inline["agent"].(map[string]any)
		if agents == nil {
			agents = map[string]any{}
		}
		plan, _ := agents["plan"].(map[string]any)
		if plan == nil {
			plan = map[string]any{}
		}
		plan["model"] = planModel
		agents["plan"] = plan
		inline["agent"] = agents
	}
	data, err := json.Marshal(inline)
	if err != nil {
		return nil, fmt.Errorf("opencode config: %w", err)
	}
	return append(out, envAPIKey+"="+key, envOpencodeConfig+"="+string(data)), warning
}

// planNote asks for the plan agent's model by hand, when there is one.
func planNote(planModel string) string {
	if planModel == "" {
		return ""
	}
	return ", and " + planModel + " for the plan agent"
}

// showChecks prints the results and returns how many checks failed.
func showChecks(u *ui.UI, checks []awsx.Check) (failed int) {
	for _, c := range checks {
		switch {
		case c.Problem == "":
			u.Pass(c.Name, c.Detail)
		case c.Warning:
			u.Warn(c.Name, c.Problem, c.Fix)
		default:
			failed++
			u.Fail(c.Name, c.Problem, c.Fix)
		}
	}
	return failed
}

func printPlan(out io.Writer, p tf.Plan) {
	if !p.Changes() {
		fmt.Fprintln(out, "The AWS setup is already there; nothing to create.")
		return
	}
	fmt.Fprintf(out, "Plan: %d to create, %d to change, %d to delete\n", len(p.Create), len(p.Update), len(p.Delete))
	for _, group := range []struct {
		sign      string
		addresses []string
	}{{"+", p.Create}, {"~", p.Update}, {"-", p.Delete}} {
		for _, a := range slices.Sorted(slices.Values(group.addresses)) {
			fmt.Fprintf(out, "  %s %s\n", group.sign, a)
		}
	}
}

func printSteps(out io.Writer, d deployment, mirrored bool, services service.Manager, noCode bool) {
	steps := []string{
		"make the API key in SSM, if it has none",
		"terraform apply",
		"upload vramless-agent to the models bucket",
		"open port 443 to this machine's public address only",
	}
	if d.stack.IsTeam() {
		steps[3] = "open port 443 to the team members' public addresses only"
		steps = slices.Insert(steps, 2, "join the team, or reconnect to it")
	}
	if d.gpu() && !mirrored {
		steps = append(steps, "copy the model's weights into the bucket on a short-lived CPU instance")
	}
	steps = append(steps, "add the vramless provider to opencode's config")
	if services.Supported() {
		where := services.Path(d.name)
		if services.GOOS == "windows" {
			where = "the Scheduled Task " + services.Name(d.name)
		}
		steps = append(steps, "install and start the gateway ("+where+")")
	} else {
		steps = append(steps, "install the gateway as a user service (not possible on this system)")
	}
	steps = append(steps, "wake the instance and wait for the model")
	if !noCode {
		steps = append(steps, "open opencode")
	}
	fmt.Fprintln(out, "\nSteps:")
	for i, s := range steps {
		fmt.Fprintf(out, "  %d. %s\n", i+1, s)
	}
}

// replaceOutdated turns off an instance made from an older launch template,
// or of a type the group no longer chooses, so that the wake starts one with
// the current settings.
func replaceOutdated(ctx context.Context, u *ui.UI, env cloudEnv, clients *awsx.Clients, name string) error {
	g, err := awsx.DescribeGroup(ctx, clients.ASG, name)
	if err != nil {
		return err
	}
	// An instance of a type the group no longer chooses, such as the CPU
	// instance that copied the weights, is outdated too.
	outdated := slices.ContainsFunc(g.Live(), func(i awsx.Instance) bool {
		return i.TemplateVersion != g.TemplateVersion ||
			len(g.InstanceTypes) > 0 && !slices.Contains(g.InstanceTypes, i.Type)
	})
	if !outdated {
		return nil
	}
	say := sayer(u)
	step := u.Step(say("Turning off the instance with the old settings", "The running instance has the old settings; turning it off first..."))
	if err := turnOff(ctx, env, clients, name); err != nil {
		return err
	}
	step.Done(say("Old instance off", ""))
	return nil
}

// turnOff sets the group to 0 and waits until no instance is starting or
// serving.
func turnOff(ctx context.Context, env cloudEnv, clients *awsx.Clients, name string) error {
	if err := awsx.SetDesired(ctx, clients.ASG, name, 0); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, env.timing.boot)
	defer cancel()
	for {
		g, err := awsx.DescribeGroup(ctx, clients.ASG, name)
		if err != nil {
			return err
		}
		if len(g.Live()) == 0 {
			return nil
		}
		if err := sleep(ctx, env.timing.step); err != nil {
			return fmt.Errorf("waiting for %s to stop: %w", name, err)
		}
	}
}

// waitForLast waits until the stack's last GPU has left when the account's Spot
// quota has no room for another beside it: it counts until AWS has turned it
// off, and a group whose start was refused asks less and less often. A quota
// that can't be read, or a GPU that takes too long to leave, is no reason to
// wait: AWS then answers.
func waitForLast(ctx context.Context, u *ui.UI, env cloudEnv, clients *awsx.Clients, d deployment) error {
	if d.model.Tier == catalog.TierTrial { // a CPU has another quota
		return nil
	}
	var step *ui.Step
	need := int32(0)
	start := env.now()
	for {
		g, err := awsx.DescribeGroup(ctx, clients.ASG, awsx.GroupName(d.name))
		if err != nil {
			return ctx.Err()
		}
		if len(g.Instances) == 0 || len(g.Live()) > 0 {
			break
		}
		if need == 0 {
			if need, err = awsx.SmallestVCPUs(ctx, clients.EC2, g.InstanceTypes); err != nil {
				return ctx.Err()
			}
		}
		if room, err := awsx.GPUSpotRoom(ctx, clients); err != nil || room.Fits(need) || env.now().Sub(start) > env.timing.boot {
			if step != nil {
				step.Hide()
			}
			return ctx.Err()
		}
		if step == nil {
			step = u.Step(sayer(u)("Waiting for your last GPU to turn off", "Waiting for your last GPU to turn off: your AWS quota fits one..."))
		}
		if err := sleep(ctx, env.timing.step); err != nil {
			return fmt.Errorf("waiting for the last GPU to turn off: %w", err)
		}
	}
	if step != nil {
		step.Done(sayer(u)("Last GPU off", ""))
	}
	return nil
}

func sleep(ctx context.Context, d time.Duration) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(d):
		return nil
	}
}

// mirrorWeights fills the bucket on a CPU instance from the same group and
// launch template, so that no GPU time goes into a download. The group gets
// its own instance types back, and is at 0, however this ends.
func mirrorWeights(ctx context.Context, u *ui.UI, env cloudEnv, clients *awsx.Clients, bucket awsx.Bucket, d deployment) (err error) {
	name := awsx.GroupName(d.name)
	cpu := catalog.GPUProfile{}
	for _, m := range d.catalog.Models {
		if m.Tier == catalog.TierTrial {
			cpu = m.Profile()
		}
	}
	if len(cpu.InstanceTypes) == 0 {
		return errors.New("the catalog has no CPU model to mirror the weights on")
	}
	say := sayer(u)
	step := u.Step(say("Copying the model weights", fmt.Sprintf("Copying %s into the bucket on a CPU instance (%s)...", d.model.HFRepo, strings.Join(cpu.InstanceTypes, " or "))))
	step.Detail("on a CPU instance, so that no GPU time goes into the download")
	if err := turnOff(ctx, env, clients, name); err != nil {
		return err
	}
	group, err := awsx.DescribeGroup(ctx, clients.ASG, name)
	if err != nil {
		return err
	}
	defer func() {
		// Also after Ctrl-C: nothing may stay on.
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
		defer cancel()
		off := awsx.SetDesired(cleanup, clients.ASG, name, 0)
		restore := awsx.RestoreInstanceTypes(cleanup, clients.ASG, group)
		if cleanupErr := errors.Join(off, restore); cleanupErr != nil {
			err = errors.Join(err, fmt.Errorf("%w; run `vramless down`, then `vramless up` again", cleanupErr))
		}
	}()
	if err := awsx.SetInstanceTypes(ctx, clients.ASG, group, cpu.InstanceTypes); err != nil {
		return err
	}
	if err := awsx.SetDesired(ctx, clients.ASG, name, 1); err != nil {
		return err
	}
	deadline, cancel := context.WithTimeout(ctx, env.timing.mirror)
	defer cancel()
	// The agent says how far the copy has got; without it the wait still
	// works, with no bar.
	src, srcErr := asg.New(asg.Config{
		ASG: clients.ASG, EC2: clients.EC2, SSM: clients.SSM, Stack: d.name,
		Port: env.agentPort, Fast: env.timing.fast, Now: env.now,
		Logger: slog.New(slog.DiscardHandler),
	})
	start, noCapacity := env.now(), false
	for polls := 0; ; polls++ {
		done, err := weightsMirrored(deadline, bucket, d.model)
		if err != nil {
			return err
		}
		if done {
			// The copy's instance must be gone before the group gets its
			// own types back and is woken: a group set back to 1 before
			// AWS has acted on the 0 keeps the CPU instance, which never
			// starts vLLM.
			if err := turnOff(ctx, env, clients, name); err != nil {
				return err
			}
			step.Done(say("Model weights copied", "The weights are in the bucket."))
			return nil
		}
		if srcErr == nil {
			if st, err := src.Poll(deadline); err == nil {
				for _, i := range st.Instances {
					if i.Health != nil && i.Health.Mirror != nil {
						step.Progress("copying the weights", i.Health.Mirror.Copied, i.Health.Mirror.Total)
					}
				}
			}
		}
		g, err := awsx.DescribeGroup(deadline, clients.ASG, name)
		if err != nil {
			return err
		}
		if g.Desired == 0 && polls > 2 {
			return errors.New("the instance turned itself off before the weights were copied: see `vramless logs`")
		}
		if len(g.Live()) == 0 && !noCapacity {
			if msg := lastFailure(deadline, clients, d.name, start); msg != "" {
				noCapacity = true
				u.Alertf("AWS can't start an instance yet, and keeps trying: %s", msg)
			}
		}
		if err := sleep(deadline, env.timing.step); err != nil {
			return fmt.Errorf("copy the weights: %w; see `vramless logs`, and run `vramless up` again to resume", err)
		}
	}
}

// startGateway installs the gateway as a user service and waits until it
// answers.
func startGateway(ctx context.Context, u *ui.UI, env cloudEnv, services service.Manager, d deployment) error {
	exe, err := env.executable()
	if err != nil {
		return fmt.Errorf("find the vramless binary: %w", err)
	}
	say := sayer(u)
	step := u.Step(say("Starting the gateway", ""))
	spec := service.Spec{
		Stack:      d.name,
		Executable: exe,
		Starter:    env.starter(exe),
		Env:        serviceEnv(env, d),
		LogPath:    gatewayLog(d.dir),
	}
	if err := services.Install(ctx, spec); err != nil {
		return fmt.Errorf("install the gateway: %w", err)
	}
	baseURL := gatewayBaseURL(d.stack.Gateway.Listen)
	deadline, cancel := context.WithTimeout(ctx, env.timing.gateway)
	defer cancel()
	for {
		name, err := env.gatewayStack(deadline, baseURL)
		if err == nil && name == d.name && services.Running(deadline, d.name) {
			step.Done(say("Gateway on "+d.stack.Gateway.Listen, "The gateway runs on "+baseURL))
			return nil
		}
		if err := sleep(deadline, min(env.timing.step, 500*time.Millisecond)); err != nil {
			return fmt.Errorf("the gateway did not come up on %s; see `vramless logs`, and check that nothing else listens there", baseURL)
		}
	}
}

func gatewayLog(dir string) string { return filepath.Join(dir, "gateway.log") }

// serviceEnv is what the gateway service needs from here: which stack, in which
// region, and which AWS profile. Never a key.
func serviceEnv(env cloudEnv, d deployment) map[string]string {
	out := map[string]string{config.EnvStack: d.name}
	for _, k := range []string{
		config.EnvRegion, "AWS_PROFILE", "AWS_CONFIG_FILE", "AWS_SHARED_CREDENTIALS_FILE", "AWS_CA_BUNDLE",
		"PATH", // for a credential_process in the AWS profile
		"HTTPS_PROXY", "NO_PROXY",
	} {
		// A proxy URL with credentials in it stays out of the file.
		if v := env.getenv(k); v != "" && !strings.Contains(v, "@") {
			out[k] = v
		}
	}
	// The gateway reads the config, which may have lost the stack or name another
	// region than the one the stack is in (loadStack).
	if d.cfg != nil && d.stack.Region != d.cfg.Stacks[d.name].Region {
		out[config.EnvRegion] = d.stack.Region
	}
	return out
}

func newWaker(env cloudEnv, clients *awsx.Clients, d deployment) (*asg.Source, error) {
	return asg.New(asg.Config{
		ASG: clients.ASG, EC2: clients.EC2, SSM: clients.SSM, Stack: d.name,
		Port: env.agentPort, Fast: env.timing.fast, Now: env.now,
		Logger: slog.New(slog.DiscardHandler), // the steps are printed instead
	})
}

// wakeOnly sets the group to 1 and returns: the frontier model answers
// while the instance starts, and the gateway moves to it once it's ready.
func wakeOnly(ctx context.Context, u *ui.UI, env cloudEnv, clients *awsx.Clients, d deployment) error {
	src, err := newWaker(env, clients, d)
	if err != nil {
		return err
	}
	say := sayer(u)
	if st, err := src.Poll(ctx); err == nil && st.State == wake.Ready {
		u.Donef("%s", say("Model ready", "The model is ready."))
		return nil
	}
	if err := waitForLast(ctx, u, env, clients, d); err != nil {
		return err
	}
	if err := src.Wake(ctx); err != nil {
		return err
	}
	if d.watchLaunch {
		if msg := launchRefused(ctx, u, env, clients, d, src); msg != "" {
			u.Alertf("AWS can't start an instance yet, and keeps trying: %s", msg)
			if err := askOnCapacity(u, d); err != nil {
				return err
			}
		}
	}
	u.Donef("%s", instanceStarting(u.Pretty(), d.frontier.Name, d.via))
	return nil
}

// launchWatch is how long an up that doesn't wait for the model looks for the
// instance, or for AWS's refusal to start one.
const launchWatch = 45 * time.Second

// launchRefused follows the first moments of a launch: it returns why AWS
// can't start an instance, or "" once one is starting or nothing is known.
func launchRefused(ctx context.Context, u *ui.UI, env cloudEnv, clients *awsx.Clients, d deployment, src *asg.Source) string {
	looking := u.Step(sayer(u)("Looking for a Spot GPU", "Looking for a Spot GPU..."))
	defer looking.Hide()
	start := env.now()
	for {
		if st, err := src.Poll(ctx); err == nil && len(st.Instances) > 0 {
			return ""
		}
		if msg := lastFailure(ctx, clients, d.name, start); msg != "" {
			return msg
		}
		if env.now().Sub(start) > launchWatch || sleep(ctx, env.timing.fast) != nil {
			return ""
		}
	}
}

// instanceStarting is the line that says the instance is starting and which
// frontier model answers meanwhile. The compact view names the model; the plain
// one also says through what.
func instanceStarting(pretty bool, model, via string) string {
	if pretty {
		return fmt.Sprintf("Instance starting · %s answers until the model is ready", model)
	}
	return fmt.Sprintf("The instance is starting; %s through %s answers until the model is ready (`vramless status` follows it).", model, via)
}

// wakeAndWait sets the group to 1 and follows the boot until the model
// answers. The compact view shows two steps, the instance and the model; a
// plain output gets a line for each thing that happened, with its time.
func wakeAndWait(ctx context.Context, u *ui.UI, env cloudEnv, clients *awsx.Clients, d deployment) error {
	src, err := newWaker(env, clients, d)
	if err != nil {
		return err
	}
	say := sayer(u)
	// A GPU that is up already needs no wake.
	if st, err := src.Poll(ctx); err == nil && st.State == wake.Ready {
		u.Donef("%s", say("Model ready", "The model is ready."))
		return nil
	}
	if err := waitForLast(ctx, u, env, clients, d); err != nil {
		return err
	}
	if err := src.Wake(ctx); err != nil {
		return err
	}
	instance := u.Step(say("Starting the instance", "\nWaking the instance. The first start takes longest: the image and the weights are downloaded."))
	if d.spot != "" {
		instance.Detail(d.spot)
	}
	var model *ui.Step // once the agent answers
	engine, weights := d.model.EngineTitle(), "weights in S3"
	if d.model.LocalFiles() {
		weights = "model on the instance's disk"
	}

	start := env.now()
	since := func() time.Duration { return env.now().Sub(start).Round(time.Second) }
	deadline, cancel := context.WithTimeout(ctx, env.timing.boot)
	defer cancel()
	seen := map[string]bool{}
	happened := func(name string) bool {
		if seen[name] {
			return false
		}
		seen[name] = true
		u.Detailf("  %-7s %s", since(), name)
		return true
	}
	failures, noCapacity := 0, false
	known := map[string]bool{} // instances this boot has seen, to notice one that leaves
	lost := false
	watch := start // failures to start an instance count from here
	for {
		st, err := src.Poll(deadline)
		if err != nil {
			if failures++; failures >= 10 {
				return fmt.Errorf("follow the boot: %w", err)
			}
		} else {
			failures = 0
			for _, i := range st.Instances {
				if happened(fmt.Sprintf("instance %s launched (%s, %s)", i.ID, i.Type, i.AZ)) {
					where := i.Type + " · " + i.AZ
					if model == nil {
						if d.spot == "" {
							instance.Detail(where)
						}
					} else {
						model.Detail("on a new instance, " + where)
					}
				}
				h := i.Health
				if h == nil {
					continue
				}
				if e := h.EngineExits; e != nil && e.Count >= engineExitLimit {
					return engineCrashed(i.ID, e)
				}
				if happened("agent running") && model == nil {
					started := "Instance started"
					if d.spot != "" && u.Pretty() {
						started += "  " + u.Dim(d.spot)
					}
					instance.Done(say(started, ""))
					model = u.Step(say("Getting the model ready", ""))
				}
				if h.Boot.Image != nil {
					happened(engine + " image pulled")
				}
				if h.Boot.Weights != nil {
					happened(weights)
				}
				if model == nil {
					continue
				}
				switch {
				case h.Mirror != nil:
					model.Progress("copying the weights", h.Mirror.Copied, h.Mirror.Total)
				case h.Copy != nil:
					model.Progress("copying the model to the instance's disk", h.Copy.Copied, h.Copy.Total)
				case h.Boot.Weights != nil && h.Boot.Image != nil:
					model.Detail("loading the model")
				case h.Boot.Weights != nil:
					model.Detail("pulling the " + engine + " image")
				default:
					model.Detail("fetching the weights and the " + engine + " image")
				}
			}
			// An instance that was there and is gone: AWS took the Spot
			// instance back, or it failed. The group starts another.
			present := map[string]bool{}
			for _, i := range st.Instances {
				present[i.ID] = true
				known[i.ID] = true
			}
			for id := range known {
				if present[id] {
					continue
				}
				delete(known, id)
				lost = true
				cause := lostCause(deadline, clients, d.name, id)
				u.Alertf("The instance %s went away while starting%s: another is starting.", id, cause)
				happened("instance " + id + " lost")
				noCapacity = false // a failure to start its replacement is new
				watch = env.now()
			}
			switch {
			case st.State == wake.Ready:
				happened("model ready")
				if model == nil {
					instance.Done(say("Model ready", ""))
				} else {
					model.Done(say("Model ready", ""))
				}
				return nil
			case st.State == wake.Cold:
				return errors.New("the instance turned itself off while starting: see `vramless logs`")
			case len(st.Instances) == 0 && !noCapacity && env.now().Sub(watch) > time.Minute:
				if msg := lastFailure(deadline, clients, d.name, watch); msg != "" {
					noCapacity = true
					again := ""
					if lost {
						again = " another"
					}
					u.Alertf("AWS can't start%s instance yet, and keeps trying: %s", again, msg)
					if err := askOnCapacity(u, d); err != nil {
						return err
					}
				}
			}
		}
		if err := sleep(deadline, env.timing.fast); err != nil {
			if ctx.Err() != nil {
				return errors.New("stopped waiting; the instance keeps starting: `vramless status` follows it, `vramless down` turns it off")
			}
			return fmt.Errorf("the model wasn't ready within %s: see `vramless logs`; `vramless down` turns the instance off", env.timing.boot)
		}
	}
}

// engineExitLimit is how many failed exits of the engine end the wait: it is
// restarted every few seconds, so a few exits in a row is a crash loop, not a
// slow load.
const engineExitLimit = 3

// engineCrashed is the error for an engine that keeps exiting: what it said
// last, and what to run next.
func engineCrashed(instance string, e *agent.EngineExits) error {
	msg := fmt.Sprintf("the model's engine keeps exiting on %s (%d times, last %s)", instance, e.Count, e.Status)
	if e.Last != "" {
		msg += ":\n  " + strings.ReplaceAll(strings.TrimSpace(e.Last), "\n", "\n  ")
	}
	return errors.New(msg + "\nSee `vramless logs`; `vramless down` stops the instance so that nothing more is billed")
}

// lostCause says, for an instance that left the group, what AWS recorded:
// " (AWS took the Spot instance back)" when it says so, else its words.
func lostCause(ctx context.Context, clients *awsx.Clients, stack, id string) string {
	acts, err := awsx.Activities(ctx, clients.ASG, awsx.GroupName(stack))
	if err != nil {
		return ""
	}
	for _, a := range acts {
		if !strings.Contains(a.Description, id) || a.Cause == "" {
			continue
		}
		if strings.Contains(a.Cause, "terminated or stopped") || strings.Contains(strings.ToLower(a.Cause), "spot") {
			return " (AWS took the Spot instance back)"
		}
		return " (" + a.Cause + ")"
	}
	return ""
}

// errSwitchTier asks up to start another tier's model instead;
// errStopWaiting asks it to turn the GPU off and stop.
type errSwitchTier struct{ tier, model string }

func (e errSwitchTier) Error() string { return "switch to the " + e.tier + " tier" }

var errStopWaiting = errors.New("stopped waiting for Spot capacity")

// askOnCapacity applies the choice made when AWS can't start the GPU: keep
// waiting (nil), switch tier or stop.
func askOnCapacity(u *ui.UI, d deployment) error {
	if d.onCapacity == nil {
		return nil
	}
	choice, err := d.onCapacity()
	if err != nil {
		return err
	}
	switch choice {
	case "budget":
		return errSwitchTier{tier: choice}
	case "premium":
		return errSwitchTier{tier: choice, model: premiumModelID(d)}
	case "stop":
		return errStopWaiting
	}
	u.Notef("Still trying. Ctrl-C stops waiting, and `vramless down` makes sure nothing is billed.")
	return nil
}

// capacityChoice is how up decides what to do when Spot capacity is short:
// --on-capacity, else a question on a terminal, else wait. The budget model can
// move to the premium tier, and a member of a team to a GPU of their own.
func capacityChoice(ctx context.Context, u *ui.UI, env cloudEnv, clients *awsx.Clients, in io.Reader, out io.Writer, o upOptions, d deployment) func() (string, error) {
	budget, shared := d.model.Tier == catalog.TierBudget, d.stack.IsTeam()
	return func() (string, error) {
		switch {
		case o.onCapacity == "premium" && !budget && !shared, o.onCapacity == "budget" && !shared:
			return "wait", nil // nothing to switch to
		case o.onCapacity != "":
			return o.onCapacity, nil
		case !env.terminal(in) || o.yes:
			return "wait", nil
		}
		ask := &asker{ctx: ctx, p: env.ask(in, out), interactive: true}
		if shared {
			options := []ui.Option{{Label: "Keep waiting for the team's GPU · Spot capacity often comes back within minutes", Value: "wait"}}
			options = append(options, ownTierOptions(d.catalog, "Your own GPU meanwhile: ")...)
			options = append(options, ui.Option{Label: "Stop", Value: "stop"})
			room := quotaNotes(ctx, clients, d.catalog)
			u.Linef("")
			return ask.selectWithDescription("What now?", options, "wait", room)
		}
		options := []ui.Option{{Label: "Keep waiting · Spot capacity often comes back within minutes (recommended)", Value: "wait"}}
		if budget {
			options = append(options, ui.Option{Label: "Try the premium tier · " + premiumModelID(d) + " on a bigger GPU, which costs more, starts more reliably", Value: "premium"})
		}
		options = append(options, ui.Option{Label: "Stop · turn it off, nothing is billed", Value: "stop"})
		u.Linef("")
		return ask.selectOne("What now?", options, "wait")
	}
}

// premiumModelID is the premium tier's model, for the capacity switch.
func premiumModelID(d deployment) string {
	if d.catalog == nil {
		return ""
	}
	for _, m := range d.catalog.Models {
		if m.Tier == catalog.TierPremium {
			return m.ID
		}
	}
	return d.model.ID
}

// lastFailure is why the group last failed to launch an instance, since then.
func lastFailure(ctx context.Context, clients *awsx.Clients, stack string, since time.Time) string {
	acts, err := awsx.Activities(ctx, clients.ASG, awsx.GroupName(stack))
	if err != nil {
		return ""
	}
	for _, a := range acts {
		if a.Status == "Failed" && a.Start.After(since.Add(-time.Minute)) {
			return a.Message
		}
	}
	return ""
}

func printClientSetup(u *ui.UI, d deployment) {
	u.Linef("")
	lines := []string{"base URL  " + gatewayBaseURL(d.stack.Gateway.Listen), "model     " + servedName(d.model)}
	if d.frontierOnly {
		lines[1] = "model     " + frontierServed(d) + " (no GPU)"
	}
	if d.hybrid != nil {
		lines = append(lines, "planning  "+hybridServedName(d.hybrid.name)+" (hybrid: the frontier model, never the GPU)")
	}
	u.Box(sayer(u)("Ready", "Ready. Point any OpenAI-compatible client at"),
		append(lines, "API key   in SSM; this puts it in your shell:")...)
	u.Linef("  export %s=$(aws ssm get-parameter --region %s --name %s --with-decryption --query Parameter.Value --output text)",
		envAPIKey, d.stack.Region, awsx.APIKeyParam(d.name))
}

// gatewayStack asks the gateway at baseURL which stack it serves.
func gatewayStack(ctx context.Context, baseURL string) (string, error) {
	u, err := url.Parse(baseURL)
	if err != nil {
		return "", err
	}
	u.Path = "/healthz"
	host, _, err := net.SplitHostPort(u.Host)
	if err != nil || host == "" {
		return "", fmt.Errorf("gateway address %q", u.Host)
	}
	var body struct {
		Stack string `json:"stack"`
	}
	if err := getJSON(ctx, u.String(), &body); err != nil {
		return "", err
	}
	return body.Stack, nil
}

// gatewayVersion asks the gateway at baseURL which build it runs, for
// `status`: a service left running across an upgrade still reports the old
// version. A gateway older than the version field reports "", not an error.
func gatewayVersion(ctx context.Context, baseURL string) (string, error) {
	u, err := url.Parse(baseURL)
	if err != nil {
		return "", err
	}
	u.Path = "/healthz"
	host, _, err := net.SplitHostPort(u.Host)
	if err != nil || host == "" {
		return "", fmt.Errorf("gateway address %q", u.Host)
	}
	var body struct {
		Version string `json:"version"`
	}
	if err := getJSON(ctx, u.String(), &body); err != nil {
		return "", err
	}
	return body.Version, nil
}

// frontierCheck says where the frontier model's requests go, and warns when
// they would fail: a Bedrock quota of 0, or a provider key that isn't in
// SSM. The GPU works either way.
func frontierCheck(ctx context.Context, u *ui.UI, clients *awsx.Clients, d deployment) {
	switch d.via {
	case "Bedrock":
		frontierStatement(ctx, u, clients, d.stack.Fallback, d.frontier, d.route)
		if q := awsx.BedrockQuotaCheck(ctx, clients.In(d.route.Region), d.frontier.Name, d.route.QuotaCode); q.Problem != "" {
			q.Warning = !d.frontierOnly // the GPU still works; a fallback's requests would fail
			showChecks(u, []awsx.Check{q})
		}
		backupStatement(u, d.frontier, d.backups)
		return
	case "OpenRouter":
		u.Detailf("Frontier model: %s (%s) through OpenRouter, only from providers that keep nothing and don't collect data.", d.frontier.Name, d.stack.Fallback)
		param := awsx.OpenRouterKeyParam(d.name)
		if _, err := awsx.ReadSecret(ctx, clients.SSM, param); err != nil {
			showChecks(u, []awsx.Check{{Name: "OpenRouter", Problem: "the stack has no OpenRouter key, so its requests would fail", Fix: "vramless init", Warning: true}})
		}
	default:
		api := d.cfg.APIs[d.stack.Fallback]
		u.Detailf("Frontier model: %s through %s (%s), which runs requests in %s.", api.Model, d.via, api.BaseURL, api.Location)
		if _, err := awsx.ReadSecret(ctx, clients.SSM, awsx.ProviderAPIKeyParam(d.name, d.stack.Fallback)); err != nil {
			showChecks(u, []awsx.Check{{Name: "Your API", Problem: "its key isn't in SSM, so its requests would fail", Fix: "vramless init", Warning: true}})
		}
	}
}
