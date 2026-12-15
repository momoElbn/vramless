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
	"github.com/momoElbn/vramless/internal/ui"
	"github.com/momoElbn/vramless/internal/version"
)

type initOptions struct {
	stack, model, fallback, idleTimeout string
	yes                                 bool
}

func newInitCmd(load catalogLoader, env cloudEnv) *cobra.Command {
	var o initOptions
	cmd := &cobra.Command{
		Use:   "init",
		Short: "Check your AWS account and choose your settings",
		Long: `Set Vramless up, once: check the AWS credentials, the region, the GPU quota,
Bedrock and opencode, say how to fix what fails, then ask which model to use,
whether to fall back to Bedrock while the GPU is off, and how long the GPU
may idle. The answers go into ~/.vramless/config.yaml.

Every question has a flag, and --yes takes the default of each. Without a
terminal nothing is asked: init names the flags that are missing. Run it again
to change an answer or to repeat the checks.

The Bedrock check makes one request of one token, which AWS bills; init asks
before it does (--yes answers).`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runInit(cmd.Context(), cmd.InOrStdin(), cmd.OutOrStdout(), load, env, o)
		},
	}
	f := cmd.Flags()
	f.StringVar(&o.stack, "stack", "", "stack to set up (default VRAMLESS_STACK, else dev)")
	f.StringVar(&o.model, "model", "", "catalog model to serve (see vramless models list)")
	f.StringVar(&o.fallback, "fallback", "", "Bedrock fallback: sonnet or off")
	f.StringVar(&o.idleTimeout, "idle-timeout", "", "how long the GPU idles before it turns off, such as 15m")
	f.BoolVarP(&o.yes, "yes", "y", false, "take the default of every question, and allow the Bedrock call")
	return cmd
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
	terminal := env.terminal(in)
	if err := needFlags(o, terminal, len(deployable) > 1); err != nil {
		return err
	}
	if o.model != "" && !slices.ContainsFunc(deployable, func(m catalog.Model) bool { return m.ID == o.model }) {
		return fmt.Errorf("--model %s: not a model that can be deployed; choose from %s", o.model, modelIDs(deployable))
	}
	if o.fallback != "" {
		if _, ok := cat.Fallbacks[o.fallback]; !ok && o.fallback != config.FallbackOff {
			return fmt.Errorf("--fallback %s: use %s or off", o.fallback, fallbackNames(cat))
		}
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
	_, checks := awsx.Preflight(ctx, clients, awsx.Requirements{
		InstanceTypes: cat.GPUProfiles[probeModel.GPUProfile].InstanceTypes, GPU: probeModel.GPUProfile != cpuProfile,
	})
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

	// The model.
	model := o.model
	if model == "" {
		def := stack.Model
		if m, ok := modelByID(cat, def); !ok || !m.Enabled() || (gpuNotReady && m.GPUProfile != cpuProfile) {
			def = firstCPU(deployable).ID
			if gpuNotReady {
				u.Linef("")
				u.Notef("The GPU isn't ready for the real model, so %s, which runs on a CPU, is the default meanwhile.", def)
			}
		}
		u.Linef("")
		if len(deployable) == 1 {
			model = deployable[0].ID
			if u.Pretty() {
				u.Donef("Model  %s", model+u.Dim(", the only one that can be deployed yet"))
			} else {
				fmt.Fprintf(out, "Model: %s, the only one that can be deployed yet.\n", model)
			}
		} else {
			if model, err = ask.selectOne("Which model?", modelOptions(deployable), def); err != nil {
				return err
			}
			if u.Pretty() {
				u.Donef("Model  %s", model)
			}
		}
	} else if u.Pretty() {
		u.Linef("")
		u.Donef("Model  %s", model)
	}

	// The fallback, and the check that it answers.
	fallback := o.fallback
	explicit := fallback != ""
	if !explicit {
		fallback = stack.Fallback
	}
	if !explicit && ask.interactive {
		if fallback, err = ask.selectOne("Answer from Bedrock while the GPU is off?", fallbackOptions(cat), fallback); err != nil {
			return err
		}
	}
	if fallback != config.FallbackOff {
		fb := cat.Fallbacks[fallback]
		u.Detailf("\nFallback %s: requests that arrive while the GPU is off go to Bedrock (%s).", fallback, bedrockID(fb))
		check, ran, err := bedrockProbe(ctx, u, ask, clients, fb, o.yes, terminal)
		if err != nil {
			return err
		}
		if ran {
			showChecks(u, []awsx.Check{check})
			if check.Problem != "" && !explicit {
				off := true
				if ask.interactive {
					if off, err = ask.p.Confirm(ctx, "Turn the fallback off for now?", true); err != nil {
						return err
					}
				}
				if off {
					fallback = config.FallbackOff
				}
			}
		}
	}

	// The idle timeout.
	if o.idleTimeout == "" {
		idle = stack.IdleTimeout.Std()
		if ask.interactive {
			answer, err := ask.p.Input(ctx, "How long may the GPU idle before it turns off?", stack.IdleTimeout.String(), func(s string) error {
				_, err := parseIdle(s)
				return err
			})
			if err != nil {
				return err
			}
			if idle, err = parseIdle(answer); err != nil {
				return err
			}
		}
	}

	stack.Model, stack.Fallback, stack.IdleTimeout = model, fallback, config.Duration(idle)
	if fallback == config.FallbackOff && stack.ColdPolicy == config.ColdFallback {
		stack.ColdPolicy = config.ColdWait
		u.Detailf("\nWithout a fallback, requests wait for the GPU (cold_policy: wait).")
	}
	if u.Pretty() {
		if fallback == config.FallbackOff {
			u.Donef("Fallback  off %s", u.Dim("· requests wait for the GPU"))
		} else {
			u.Donef("Fallback  %s %s", fallback, u.Dim("· Bedrock answers while the GPU is off"))
		}
		u.Donef("Idle timeout  %s %s", stack.IdleTimeout, u.Dim("· then the GPU turns itself off"))
	}
	cfg.Stacks[name] = stack
	if err := cfg.Validate(); err != nil {
		return err
	}
	if err := config.Save(path, cfg); err != nil {
		return err
	}
	if u.Pretty() {
		u.Linef("")
		u.Donef("Saved %s", u.Dim(path))
		u.Linef("\n  Next: %s\n", u.Accent(u.Bold(nextAfterInit(name))))
		return nil
	}
	fmt.Fprintf(out, "\nSaved %s\n", path)
	fmt.Fprintf(out, "  model %s, fallback %s, idle timeout %s\n", stack.Model, stack.Fallback, stack.IdleTimeout)
	fmt.Fprintf(out, "\nNext: %s\n", u.Accent(nextAfterInit(name)))
	return nil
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
	if o.model == "" && askModel {
		missing = append(missing, "--model")
	}
	if o.fallback == "" {
		missing = append(missing, "--fallback")
	}
	if o.idleTimeout == "" {
		missing = append(missing, "--idle-timeout")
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

// bedrockProbe makes the one-token call, after asking: it is billed. ran is
// false when the person said no, or nothing was asked.
func bedrockProbe(ctx context.Context, u *ui.UI, ask *asker, c *awsx.Clients, fb catalog.Fallback, yes, terminal bool) (check awsx.Check, ran bool, err error) {
	if !yes {
		if !terminal {
			u.Notef("Bedrock isn't checked: its one-token call is billed, and init asks first. Pass --yes to allow it.")
			return check, false, nil
		}
		ok, err := ask.p.Confirm(ctx, "Check that Bedrock answers? This makes one request of one token, which AWS bills.", true)
		if err != nil || !ok {
			return check, false, err
		}
	}
	return awsx.BedrockCheck(ctx, c, bedrockID(fb)), true, nil
}

// bedrockID is the model or inference profile the fallback calls.
func bedrockID(fb catalog.Fallback) string {
	if id := fb.Profiles[fb.Routing]; id != "" {
		return id
	}
	return fb.BedrockModelID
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
	for _, m := range c.Models {
		if m.ID == id {
			return m, true
		}
	}
	return catalog.Model{}, false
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
		if m.GPUProfile == cpuProfile {
			return m
		}
	}
	return ms[0]
}

func modelOptions(ms []catalog.Model) []ui.Option {
	out := make([]ui.Option, len(ms))
	for i, m := range ms {
		label := m.ID
		if m.GPUProfile == cpuProfile {
			label += " (small, on a CPU: to try Vramless)"
		} else {
			label += " (on a GPU)"
		}
		out[i] = ui.Option{Label: label, Value: m.ID}
	}
	return out
}

func fallbackNames(c *catalog.Catalog) string {
	names := make([]string, 0, len(c.Fallbacks))
	for n := range c.Fallbacks {
		names = append(names, n)
	}
	slices.Sort(names)
	return strings.Join(names, ", ")
}

func fallbackOptions(c *catalog.Catalog) []ui.Option {
	var out []ui.Option
	for _, n := range strings.Split(fallbackNames(c), ", ") {
		out = append(out, ui.Option{Label: n + " (Bedrock answers while the GPU is off)", Value: n})
	}
	return append(out, ui.Option{Label: "off (requests wait for the GPU)", Value: config.FallbackOff})
}
