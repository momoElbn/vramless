package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/momoElbn/vramless/internal/awsx"
	"github.com/momoElbn/vramless/internal/catalog"
	"github.com/momoElbn/vramless/internal/config"
	"github.com/momoElbn/vramless/internal/opencode"
	"github.com/momoElbn/vramless/internal/tf"
	"github.com/momoElbn/vramless/internal/ui"
	"github.com/momoElbn/vramless/internal/version"
)

type initOptions struct {
	region                              string
	stack, model, fallback, idleTimeout string
	// The frontier models (Phase 10A): where they run, the hybrid model,
	// and the person's own API.
	provider, hybrid, backups              string
	apiName, apiURL, apiModel, apiLocation string
	noBrowser, keyStdin                    bool
	spendingCap                            float64
	yes                                    bool
	// tier picks a catalog tier's model (budget, premium, team), as
	// `up --tier` does; empty asks.
	tier string
	// gpu is "off" for a stack with no GPU (Phase 10D), "on" for one with;
	// empty asks, with the tier question's last answer.
	gpu string
	// fromUp is set when the first `up` of a stack runs this setup: the
	// headline and the next step are up's.
	fromUp bool
	// noGPU is decided while init runs: the stack has no GPU.
	noGPU bool
	// saved receives the stack the answers were saved for: joining a team, or
	// leaving a full one, can move the person to another stack.
	saved *string
}

func newInitCmd(load catalogLoader, env cloudEnv) *cobra.Command {
	var o initOptions
	cmd := &cobra.Command{
		Use:   "init",
		Short: "Check your AWS account and choose your settings",
		Long: `Set Vramless up, once: check the AWS credentials, the region, the GPU quota
and opencode, say how to fix what fails, then ask which tier to use (budget,
premium, team, or frontier models only with no GPU),
whether
a frontier model helps it (a fallback while the GPU is off, hybrid planning,
both or neither), and where frontier models run (OpenRouter, Bedrock or your
own OpenAI-compatible API).
The GPU turns itself off after 15 minutes without a request; --idle-timeout
changes that. The answers go into
~/.vramless/config.yaml; provider keys go into SSM, never into a file.

OpenRouter is connected in the browser: you sign in and authorize Vramless,
and its key is stored in SSM. Without a browser (an SSH session, or
--no-browser) init shows a link and you paste the code the page gives.

Every question has a flag, and --yes takes the default of each. Without a
terminal nothing is asked: init names the flags that are missing. Run it again
to change an answer or to repeat the checks.

The Bedrock check makes one small request (16 output tokens at most), which AWS bills; init asks
before it does (--yes answers). Checking OpenRouter or your own API is free.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runInit(cmd.Context(), cmd.InOrStdin(), cmd.OutOrStdout(), load, env, o)
		},
	}
	f := cmd.Flags()
	f.StringVar(&o.stack, "stack", "", "stack to set up (default VRAMLESS_STACK, else dev)")
	f.StringVar(&o.region, "region", "", "AWS region of the stack: "+strings.Join(config.Regions, ", ")+" (see vramless scores)")
	f.StringVar(&o.model, "model", "", "catalog model to serve (see vramless models list)")
	f.StringVar(&o.tier, "tier", "", "catalog tier to serve: budget, premium or team")
	f.StringVar(&o.gpu, "gpu", "", "on or off: off serves a frontier model only, with no GPU and nothing in AWS but the gateway's key")
	f.StringVar(&o.fallback, "fallback", "", "frontier model that answers while the GPU is off (see `vramless models`), your API's name, or off")
	f.StringVar(&o.provider, "provider", "", "where frontier models run: openrouter, bedrock, or api (your own OpenAI-compatible API)")
	f.StringVar(&o.hybrid, "hybrid", "", "frontier model that plans in hybrid mode, your API's name, or off")
	f.StringVar(&o.backups, "backups", "", "with Bedrock: comma-separated frontier models that answer when the fallback is busy, or off (default: the catalog's backups)")
	f.BoolVar(&o.noBrowser, "no-browser", false, "connect OpenRouter without opening a browser: open the link elsewhere and paste the code")
	f.Float64Var(&o.spendingCap, "spending-cap", 0, "prefill a spending cap for the OpenRouter key, in USD (you can change it on OpenRouter's page)")
	f.BoolVar(&o.keyStdin, "key-stdin", false, "read the OpenRouter key, or your API's key, from the first line of stdin")
	f.StringVar(&o.apiName, "api-name", "", "with --provider api: a short name for your API")
	f.StringVar(&o.apiURL, "api-url", "", "with --provider api: its OpenAI base URL, https://…/v1")
	f.StringVar(&o.apiModel, "api-model", "", "with --provider api: the provider's name for the model")
	f.StringVar(&o.apiLocation, "api-location", "", "with --provider api: where the provider runs requests")
	f.StringVar(&o.idleTimeout, "idle-timeout", "", "how long the GPU idles before it turns off, such as 15m (default 15m, not asked)")
	f.BoolVarP(&o.yes, "yes", "y", false, "take the default of every question, and allow the Bedrock call")
	return cmd
}

// chooseRegion sets the stack's Region: --region, or the first question of a
// stack that isn't set up in AWS, whether this computer's config knows it (it
// never was, or `down --remove` deleted it) or not. One that is stays there.
func chooseRegion(ctx context.Context, u *ui.UI, ask *asker, env cloudEnv, cat *catalog.Catalog, path, name string, stack *config.Stack, o initOptions) error {
	if o.region == "" {
		if !ask.interactive || o.gpu == string(config.GPUOff) || env.getenv(config.EnvRegion) != "" {
			return nil
		}
		clients, err := env.awsClients(ctx, stack.Region)
		if err != nil {
			return err
		}
		account, _ := awsx.Credentials(ctx, clients, false)
		if account == "" {
			return nil // the checks say so next
		}
		if config.Configured(path, name) {
			// When AWS can't say, the stack may be there: it isn't moved.
			if there, err := inAWS(ctx, env, clients, account, stack.Region, name); there || err != nil {
				return nil //nolint:nilerr // the region is the config's, as without the question
			}
		}
		region, err := askRegion(ctx, u, ask, env, cat, stack.Region)
		if err != nil {
			return err
		}
		stack.Region = region
		u.Linef("")
		return nil
	}
	if err := checkRegion(o.region); err != nil {
		return err
	}
	home, err := env.home()
	if err != nil {
		return fmt.Errorf("find home directory: %w", err)
	}
	deployed, _, err := tf.Deployed(tf.StackDir(home, name))
	if err != nil {
		return err
	}
	if deployed.Region != "" && deployed.Region != o.region {
		return fmt.Errorf("stack %s is set up in %s, and a stack can't move: use another name (`vramless init --stack <name> --region %s`), or delete this one first with `vramless down --remove`", name, deployed.Region, o.region)
	}
	stack.Region = o.region
	return nil
}

// inAWS reports whether anything of the stack is in its Region: the setup, as
// this computer or the account's state bucket records it, or a key in SSM,
// which is all a stack with no GPU has.
func inAWS(ctx context.Context, env cloudEnv, clients *awsx.Clients, account, region, name string) (bool, error) {
	home, err := env.home()
	if err != nil {
		return false, fmt.Errorf("find home directory: %w", err)
	}
	if _, known, err := tf.Deployed(tf.StackDir(home, name)); known || err != nil {
		return known, err
	}
	if rec, err := recordedVars(ctx, clients, account, region, name); rec != nil || err != nil {
		return rec != nil, err
	}
	for _, param := range []string{awsx.APIKeyParam(name), awsx.OpenRouterKeyParam(name)} {
		_, err := awsx.ReadSecret(ctx, clients.SSM, param)
		if err == nil {
			return true, nil
		}
		if !errors.Is(err, awsx.ErrNotFound) {
			return false, err
		}
	}
	return false, nil
}

// quotaCheck is the name of the Spot quota check, which a GPU model needs and a
// CPU one doesn't.
const quotaCheck = "Spot vCPU quota"

func runInit(ctx context.Context, in io.Reader, out io.Writer, load catalogLoader, env cloudEnv, o initOptions) error {
	u := env.output(out)
	cat, err := load()
	if err != nil {
		return err
	}
	path, err := config.DefaultPath()
	if err != nil {
		return err
	}
	cfg, err := config.Load(path)
	if err != nil {
		return err
	}
	name := env.stackName(o.stack)
	stack, known := cfg.Stacks[name]
	if !known {
		stack = config.Defaults()
	}
	deployable := deployableModels(cat)
	if len(deployable) == 0 {
		return errors.New("the catalog has no model that can be deployed yet")
	}
	if o.tier != "" {
		if o.model != "" {
			return errors.New("--tier selects a tier's model: give --tier or --model, not both")
		}
		m, ok := tierModel(cat, o.tier)
		if !ok {
			return fmt.Errorf("--tier %q: use budget, premium or team", o.tier)
		}
		o.model = m.ID
	}
	switch o.gpu {
	case "", string(config.GPUOn), string(config.GPUOff):
	default:
		return fmt.Errorf("--gpu %q: use on or off", o.gpu)
	}
	if o.gpu == string(config.GPUOff) && (o.model != "" || o.tier != "") {
		return errors.New("--model and --tier choose a GPU model; with --gpu off the frontier model is named by --fallback")
	}
	if o.gpu == string(config.GPUOff) && (o.hybrid != "" && o.hybrid != config.HybridOff || o.fallback == config.FallbackOff) {
		return errors.New("--gpu off: the frontier model answers everything, so --fallback can't be off and --hybrid doesn't apply")
	}
	terminal := env.terminal(in)
	if err := needFlags(o, terminal, len(deployable) > 1); err != nil {
		return err
	}
	if o.model != "" && !slices.ContainsFunc(deployable, func(m catalog.Model) bool { return m.ID == o.model }) {
		return fmt.Errorf("--model %s: not a model that can be deployed; choose from %s", o.model, modelIDs(deployable))
	}
	for flag, v := range map[string]string{"--fallback": o.fallback, "--hybrid": o.hybrid} {
		_, inCat := cat.Fallbacks[v]
		_, isAPI := cfg.APIs[v]
		if v != "" && !inCat && !isAPI && v != config.FallbackOff && (o.provider != choiceAPI || v != o.apiName) {
			if err := retiredError(cat, v); err != nil {
				return fmt.Errorf("%s %w", flag, err)
			}
			return fmt.Errorf("%s %s: use %s or off", flag, v, fallbackNames(cat))
		}
	}
	if o.provider != "" && !slices.Contains([]string{choiceOpenRouter, choiceBedrock, choiceAPI}, o.provider) {
		return fmt.Errorf("--provider %s: use openrouter, bedrock or api", o.provider)
	}
	var idle time.Duration
	if o.idleTimeout != "" {
		if idle, err = parseIdle(o.idleTimeout); err != nil {
			return fmt.Errorf("--idle-timeout: %w", err)
		}
	}

	say := sayer(u)
	defer u.Stop()
	u.Headline(version.Get().Short())
	if err := chooseRegion(ctx, u, &asker{ctx: ctx, p: env.ask(in, out), interactive: terminal && !o.yes}, env, cat, path, name, &stack, o); err != nil {
		return err
	}
	if u.Pretty() {
		u.Notef("Setting up stack %s · %s", name, stack.Region)
		u.Linef("")
	} else {
		fmt.Fprintf(out, "Setting up stack %s in %s.\n\n", name, stack.Region)
	}

	// What the checks look at is the model the person is likely to pick: the
	// one they named, or the stack's current one if it can be deployed, or
	// the one init offers in its place.
	probe := stack.Model
	if o.model != "" {
		probe = o.model
	}
	probeModel, ok := modelByID(cat, probe)
	if !ok || !probeModel.Enabled() {
		probeModel = firstCPU(deployable)
	}
	clients, err := env.awsClients(ctx, stack.Region)
	if err != nil {
		return err
	}
	checking := u.Step(say("Checking your setup", "Checking the account:"))
	var checks []awsx.Check
	var account string
	if o.gpu == string(config.GPUOff) {
		var cred awsx.Check
		_, cred = awsx.Credentials(ctx, clients, false) // no instance types or GPU quota to check
		checks = []awsx.Check{cred}
	} else {
		account, checks = awsx.Preflight(ctx, clients, awsx.Requirements{
			InstanceTypes: probeModel.InstanceTypes, GPU: len(probeModel.InstanceTypes) > 0,
		})
	}
	checks = append(checks, opencodeCheck(ctx, env.opencodeEnv))
	checking.Hide()

	// Only the GPU quota may fail and leave init going: a CPU model still
	// works without it.
	gpuNotReady := false
	var blocking []awsx.Check
	for _, c := range checks {
		if c.Failed() {
			if strings.Contains(c.Name, quotaCheck) {
				gpuNotReady = true
				continue
			}
			blocking = append(blocking, c)
		}
	}
	showChecks(u, checks)
	if len(blocking) > 0 {
		return fmt.Errorf("%d check(s) failed; fix them and run `vramless init` again", len(blocking))
	}

	ask := &asker{ctx: ctx, p: env.ask(in, out), interactive: terminal && !o.yes}

	// The model, or no GPU at all.
	model := o.model
	if named, ok := modelByID(cat, model); ok && named.Notice != "" {
		if !ask.interactive {
			u.Notef("%s", noticeText(named))
		}
		if ok, err = confirmNotice(ask, named); err != nil {
			return err
		}
		if !ok {
			model = "" // not that model: ask from the first question
		}
	}
	noGPU := o.gpu == string(config.GPUOff)
	picked := false // on the tier question
	var pick gpuPick
	if model == "" && !noGPU {
		def := stack.Model
		if stack.NoGPU() && o.gpu == "" {
			def = gpuOffChoice
		}
		u.Linef("")
		switch {
		case gpuNotReady:
			// The GPU quota isn't ready: no tier can run yet, and the picker
			// is skipped; the stack keeps its model until the quota is there.
			model = def
			u.Notef("The GPU isn't ready (its quota), so there is no tier to choose yet; the stack keeps %s until it is.", model)
		case len(deployable) == 1:
			// Nothing to choose between (and so no tier question): --gpu off
			// still asks for no GPU.
			model = deployable[0].ID
			if !u.Pretty() {
				fmt.Fprintf(out, "Model: %s, the only one that can be deployed yet.\n", model)
			}
		default:
			// Tier → model → context, each able to go back.
			pick, err = pickGPUModel(ctx, u, ask, picker{env: env, clients: clients, account: account, cat: cat, cfg: cfg, name: name, stack: stack, def: def,
				alone: config.Configured(path, name) && !stack.IsTeam() && !stack.NoGPU()})
			if err != nil {
				return err
			}
			model, picked = pick.model, ask.interactive
		}
		if model == gpuOffChoice {
			model, noGPU = "", true
		}
	}
	if picked {
		to := pick.team
		if chosen, _ := cat.Find(model); noGPU || chosen.Tier != catalog.TierTeam {
			if to, err = ownStack(ctx, env, clients, account, stack.Region, cfg, name); err != nil {
				return err
			}
			if to != name {
				ownStackNote(u, name, to)
			}
		} else if to != "" && to != name {
			u.Notef("The team is stack %s · `%s` from now on", to, nextAfterInit(to))
		}
		if to == "" || to == name {
			// Not a team's: it may still be another person's.
			if to, err = askWhose(ctx, ask, env, clients, account, stack.Region, cfg, path, name, pick.member != nil); err != nil {
				return err
			}
		}
		if to != name {
			name, stack = to, stackIn(cfg, path, to, stack)
			dropDefault(cfg, path)
		}
		if pick.gpu != nil {
			stack = moveToTeam(stack, pick.gpu)
		}
	}
	if o.saved != nil {
		*o.saved = name
	}
	if noGPU {
		model = stack.Model // not used: the stack keeps what it had
	}
	o.noGPU = noGPU

	// The frontier models: what they do, where they run, which ones.
	plan, err := chooseFrontier(ctx, in, u, ask, env, cat, clients, cfg, name, stack, o, terminal)
	if err != nil {
		return err
	}
	fallback := plan.fallback
	if noGPU && fallback == config.FallbackOff {
		return errors.New("a stack with no GPU needs a frontier model: run `vramless init` again and pick one, or choose a GPU tier")
	}

	// The idle timeout is the stack's (15 minutes for a new one); a flag
	// changes it. It isn't asked.
	if o.idleTimeout == "" {
		idle = stack.IdleTimeout.Std()
	}

	wasTeam := stack.IsTeam()
	now, _ := cat.Find(model)
	switch {
	case noGPU || now.Tier != catalog.TierTeam:
		stack.Mode = config.ModeSolo
	case pick.member != nil:
		stack.Mode, stack.Team = config.ModeTeam, pick.member
	case o.tier == string(catalog.TierTeam) || wasTeam:
		stack.Mode = config.ModeTeam
	case picked:
		u.Notef("Stack %s stays yours alone · `vramless up --tier team` shares it with a team", name)
	}
	stack.Model, stack.Fallback, stack.Hybrid, stack.IdleTimeout = model, fallback, plan.hybrid, config.Duration(idle)
	stack.Provider = plan.provider
	stack.GPU = ""
	if noGPU {
		stack.GPU, stack.Hybrid = config.GPUOff, config.HybridOff
	}
	if plan.apiName != "" {
		if cfg.APIs == nil {
			cfg.APIs = map[string]config.API{}
		}
		cfg.APIs[plan.apiName] = plan.api
	}
	if stack.Provider != config.ProviderBedrock && stack.Routing != catalog.RoutingAuto {
		stack.Routing = catalog.RoutingAuto // routing picks Bedrock profiles only
	}
	if stack.Backups, err = chooseBackups(cat, stack, plan, o.backups); err != nil {
		return err
	}
	if fallback == config.FallbackOff && stack.ColdPolicy == config.ColdFallback {
		stack.ColdPolicy = config.ColdWait
		u.Detailf("\nWithout a fallback, requests wait for the GPU (cold_policy: wait).")
	}
	via := frontierVia(stack, plan)
	if u.Pretty() {
		chosen, ok := modelByID(cat, model)
		if ok || noGPU {
			if cards, err := setupCards(cat, cfg, stack, chosen); err == nil {
				u.Cards(cards...)
			}
		}
		if fallback == config.FallbackOff {
			u.Linef("")
			u.Donef("No fallback %s", u.Dim("· requests wait for the GPU"))
		}
	}
	if plan.hybrid != config.HybridOff {
		u.Detailf("Hybrid: opencode's plan agent answers from %s through %s, billed per token, and never wakes the GPU; the build agent stays on the GPU. It needs opencode %s or later.", plan.hybrid, via, opencode.AgentModelsSince)
	}
	cfg.Stacks[name] = stack
	if err := cfg.Validate(); err != nil {
		return err
	}
	if err := saveAPIKey(ctx, clients, name, plan); err != nil {
		return err
	}
	if err := config.Save(path, cfg); err != nil {
		return err
	}
	if u.Pretty() {
		u.Linef("")
		u.Donef("Saved %s", u.Dim(path))
		if !o.fromUp {
			u.Linef("\n  Next: %s\n", u.Accent(u.Bold(nextAfterInit(name))))
		}
		return nil
	}
	fmt.Fprintf(out, "\nSaved %s\n", path)
	if noGPU {
		fmt.Fprintf(out, "  no GPU: frontier model %s through %s answers everything\n", stack.Fallback, via)
		fmt.Fprintf(out, "\nNext: %s\n", u.Accent(nextAfterInit(name)))
		return nil
	}
	fmt.Fprintf(out, "  model %s, fallback %s, hybrid %s, idle timeout %s\n", stack.Model, stack.Fallback, stack.Hybrid, stack.IdleTimeout)
	if stack.Fallback != config.FallbackOff || stack.Hybrid != config.HybridOff {
		fmt.Fprintf(out, "  frontier models through %s\n", via)
	}
	fmt.Fprintf(out, "\nNext: %s\n", u.Accent(nextAfterInit(name)))
	return nil
}

// frontierVia names where the stack's frontier models run.
func frontierVia(stack config.Stack, plan frontierPlan) string {
	if plan.apiName != "" {
		return "your API " + plan.apiName
	}
	if stack.Provider == config.ProviderBedrock {
		return "Bedrock"
	}
	return "OpenRouter"
}

// nextAfterInit is the command to run after init.
func nextAfterInit(stack string) string {
	cmd := "vramless up"
	if stack != config.DefaultStackName {
		cmd += " --stack " + stack
	}
	return cmd
}

// needFlags fails, naming every flag that a question would need, when there is
// no terminal to ask on and --yes doesn't take the defaults.
func needFlags(o initOptions, terminal, askModel bool) error {
	if terminal || o.yes {
		return nil
	}
	var missing []string
	if o.model == "" && askModel && o.gpu != string(config.GPUOff) {
		missing = append(missing, "--model")
	}
	if o.fallback == "" {
		missing = append(missing, "--fallback")
	}
	if len(missing) == 0 {
		return nil
	}
	return fmt.Errorf("init asks %d question(s) and there is no terminal to ask on: pass %s, or --yes to take the defaults",
		len(missing), strings.Join(missing, ", "))
}

// asker asks the questions that a flag didn't answer.
type asker struct {
	ctx context.Context
	p   ui.Prompter
	// interactive is set when there is a terminal and --yes didn't take the
	// defaults.
	interactive bool
}

func (a *asker) selectOne(title string, options []ui.Option, def string) (string, error) {
	if !a.interactive {
		return def, nil
	}
	return a.p.Select(a.ctx, title, options, def)
}

func (a *asker) selectWithDescription(title string, options []ui.Option, def string, desc func(value string) string) (string, error) {
	if !a.interactive {
		return def, nil
	}
	return a.p.SelectWithDescription(a.ctx, title, options, def, desc)
}

// bedrockProbe makes the one-token call, after asking: it is billed. ran is
// false when the person said no, or nothing was asked.
func bedrockProbe(ctx context.Context, u *ui.UI, ask *asker, c *awsx.Clients, profileID string, yes, terminal bool) (check awsx.Check, ran bool, err error) {
	if !yes {
		if !terminal {
			u.Notef("Bedrock isn't checked: its small call is billed, and init asks first. Pass --yes to allow it.")
			return check, false, nil
		}
		ok, err := ask.p.Confirm(ctx, "Check that Bedrock answers? This makes one small request (16 output tokens at most), which AWS bills.", true)
		if err != nil || !ok {
			return check, false, err
		}
	}
	return awsx.BedrockCheck(ctx, c, profileID), true, nil
}

func opencodeCheck(ctx context.Context, env opencodeEnv) awsx.Check {
	c := awsx.Check{Name: "opencode"}
	v, err := opencode.DetectVersion(ctx, env.look, env.run)
	switch {
	case errors.Is(err, opencode.ErrNotInstalled):
		c.Problem = "it isn't installed"
		c.Fix = fmt.Sprintf("install opencode %d.x (https://opencode.ai/docs), or use `vramless up --no-code` with another client", opencode.SupportedMajor)
		c.Warning = true
	case err != nil:
		c.Problem = "its version can't be read: " + err.Error()
		c.Fix = "check that `opencode --version` works, or use `vramless up --no-code`"
		c.Warning = true
	default:
		if err := v.Check(); err != nil {
			c.Problem = err.Error()
			c.Fix = fmt.Sprintf("install opencode %d.x, or use `vramless up --no-code`", opencode.SupportedMajor)
			c.Warning = true
		} else {
			c.Detail = "version " + v.String()
		}
	}
	return c
}

func parseIdle(s string) (time.Duration, error) {
	d, err := time.ParseDuration(strings.TrimSpace(s))
	if err != nil {
		return 0, fmt.Errorf("%q: write a duration with a unit, such as 15m or 1h", s)
	}
	if d < time.Minute {
		return 0, fmt.Errorf("%q: at least 1m", s)
	}
	return d, nil
}

func deployableModels(c *catalog.Catalog) []catalog.Model {
	var out []catalog.Model
	for _, m := range c.Models {
		if m.Enabled() {
			out = append(out, m)
		}
	}
	return out
}

func modelByID(c *catalog.Catalog, id string) (catalog.Model, bool) {
	return c.Find(id)
}

func modelIDs(ms []catalog.Model) string {
	ids := make([]string, len(ms))
	for i, m := range ms {
		ids[i] = m.ID
	}
	return strings.Join(ids, ", ")
}

func firstCPU(ms []catalog.Model) catalog.Model {
	for _, m := range ms {
		if m.Tier == "trial" {
			return m
		}
	}
	return ms[0]
}

// gpuOffChoice is the tier question's answer for a stack with no GPU.
const gpuOffChoice = "gpu-off"

func fallbackNames(c *catalog.Catalog) string {
	names := make([]string, 0, len(c.Fallbacks))
	for n := range c.Fallbacks {
		names = append(names, n)
	}
	slices.Sort(names)
	return strings.Join(names, ", ")
}

// setupCards are the cards of a setup: the tier's model and the frontier
// models that help it, as `up` shows them.
func setupCards(cat *catalog.Catalog, cfg *config.Config, stack config.Stack, model catalog.Model) ([]ui.Card, error) {
	d := deployment{model: model, stack: stack, catalog: cat, cfg: cfg, frontierOnly: stack.NoGPU()}
	var err error
	if d.frontier, d.route, d.backups, d.via, err = resolveFallback(cat, cfg, stack); err != nil {
		return nil, err
	}
	if stack.Hybrid != config.HybridOff && !stack.NoGPU() {
		h, err := resolveHybrid(cat, cfg, stack)
		if err != nil {
			return nil, err
		}
		d.hybrid = &h
	}
	return upCards(d), nil
}
