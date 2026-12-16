package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"maps"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/momoElbn/vramless/internal/awsx"
	"github.com/momoElbn/vramless/internal/config"
	"github.com/momoElbn/vramless/internal/meter"
	"github.com/momoElbn/vramless/internal/tf"
	"github.com/momoElbn/vramless/internal/ui"
	"github.com/momoElbn/vramless/internal/wake"
	"github.com/momoElbn/vramless/internal/wake/asg"
)

func newStatusCmd(load catalogLoader, env cloudEnv) *cobra.Command {
	var stack string
	cmd := &cobra.Command{
		Use:   "status",
		Short: "Show the GPU, the gateway, today's GPU time and what to fix",
		Long: `Show what the stack is doing: the GPU's state, how long until it turns itself
off, the gateway, today's GPU time and fallbacks (UTC day, from
~/.vramless/usage.db), and any problem with the command that fixes it.

It changes nothing in AWS. The cost is "unknown" until Vramless records Spot
prices.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runStatus(cmd.Context(), cmd.OutOrStdout(), load, env, stack)
		},
	}
	cmd.Flags().StringVar(&stack, "stack", "", "stack to show (default VRAMLESS_STACK, else dev)")
	return cmd
}

// problem is something wrong and the command that fixes it.
type problem struct{ what, fix string }

type problems []problem

func (p *problems) add(what, fix string) { *p = append(*p, problem{what, fix}) }

func runStatus(ctx context.Context, out io.Writer, load catalogLoader, env cloudEnv, flag string) error {
	env.timing = env.timing.withDefaults()
	r, err := env.loadStack(flag)
	if err != nil {
		return err
	}
	u := env.output(out)
	if u.Pretty() {
		u.Header(r.name, r.stack.Model, r.stack.Region)
	} else {
		fmt.Fprintf(out, "Stack %s in %s, model %s\n\n", r.name, r.stack.Region, r.stack.Model)
	}

	var found problems
	row := func(label, format string, args ...any) {
		if u.Pretty() {
			fmt.Fprintf(out, "  %s %s\n", u.Dim(fmt.Sprintf("%-8s", label)), fmt.Sprintf(format, args...))
			return
		}
		fmt.Fprintf(out, "%-9s %s\n", label+":", fmt.Sprintf(format, args...))
	}

	deployed, hasState, err := tf.Deployed(r.dir)
	if err != nil {
		return err
	}
	if m, err := findModel(load, r.stack.Model); err != nil {
		found.add(err.Error(), "vramless up --model <model>")
	} else if hasState && deployed.ModelRepo != "" && (deployed.ModelRepo != m.HFRepo || deployed.ModelRevision != m.Revision) {
		found.add(fmt.Sprintf("the deployed stack serves %s, not the config's %s", deployed.ServedName, m.ID), "vramless up")
	}

	services := env.services(r.home)
	gatewayUp := services.Installed(r.name) && services.Running(ctx, r.name)

	clients, err := env.aws(ctx, r.stack.Region)
	if err == nil {
		// The same check as in init and up, with the same fix.
		_, cred := awsx.Credentials(ctx, clients, false)
		if cred.Failed() {
			err = fmt.Errorf("%s: %s", cred.Name, cred.Problem)
			found.add(err.Error(), cred.Fix)
		}
	} else {
		found.add(err.Error(), "check your AWS configuration, then `aws sso login` (or `aws configure`)")
	}
	if err != nil {
		row("GPU", "unknown")
		clients = nil
	}

	isDeployed := false
	if clients != nil {
		if isDeployed, err = gpuStatus(ctx, out, env, clients, r, gatewayUp, row, &found); err != nil {
			return err
		}
	}

	switch {
	case gatewayUp:
		row("Gateway", "running on %s", gatewayBaseURL(r.stack.Gateway.Listen))
	case services.Installed(r.name):
		row("Gateway", "stopped")
		if isDeployed {
			found.add("the gateway service isn't running", "vramless up (vramless logs shows why it stopped)")
		}
	default:
		row("Gateway", "not installed")
		if isDeployed {
			found.add("the gateway service isn't installed on this machine", "vramless up")
		}
	}

	row("Bedrock", "%s", fallbackLine(ctx, load, clients, r.stack, &found))

	if err := today(ctx, env, r, row); err != nil {
		found.add("the usage database can't be read: "+err.Error(), "check ~/.vramless/usage.db")
	}

	if len(found) > 0 {
		fmt.Fprintln(out)
		if u.Pretty() {
			for _, p := range found {
				u.Fail("", p.what, p.fix)
			}
			return nil
		}
		fmt.Fprintln(out, "Problems:")
		for _, p := range found {
			fmt.Fprintf(out, "  - %s\n    Fix: %s\n", p.what, p.fix)
		}
	}
	if u.Pretty() {
		fmt.Fprintln(out)
	}
	return nil
}

// gpuStatus prints what AWS and the agent say, and reports whether the stack
// is deployed.
func gpuStatus(ctx context.Context, out io.Writer, env cloudEnv, clients *awsx.Clients, r stackRef, gatewayUp bool,
	row func(string, string, ...any), found *problems,
) (bool, error) {
	src, err := asg.New(asg.Config{
		ASG: clients.ASG, EC2: clients.EC2, SSM: clients.SSM, Stack: r.name,
		Port: env.agentPort, Logger: slog.New(slog.DiscardHandler),
	})
	if err != nil {
		return false, err
	}
	st, err := src.Poll(ctx)
	switch {
	case errors.Is(err, awsx.ErrNotFound):
		row("GPU", "not deployed")
		found.add(fmt.Sprintf("stack %s isn't deployed in %s", r.name, r.stack.Region), "vramless up")
		return false, nil
	case err != nil:
		row("GPU", "unknown")
		found.add(err.Error(), "check the AWS permissions, then run vramless status again")
		return false, nil
	}

	state := st.State.String()
	if st.State == wake.Cold {
		state = "off"
	}
	var where []string
	for _, i := range st.Instances {
		up := ""
		if !i.Launch.IsZero() {
			up = ", up " + env.now().Sub(i.Launch).Round(time.Minute).String()
		}
		where = append(where, fmt.Sprintf("%s (%s, %s%s)", i.ID, i.Type, i.AZ, up))
	}
	if len(where) > 0 {
		row("GPU", "%s: %s", state, strings.Join(where, "; "))
	} else {
		row("GPU", "%s", state)
	}

	for _, i := range st.Instances {
		if i.Health != nil && i.Health.Mirror != nil && i.Health.Mirror.Total > 0 {
			m := i.Health.Mirror
			row("Weights", "copying into the bucket: %d%% (%s of %s)", min(m.Copied, m.Total)*100/m.Total, ui.Size(m.Copied), ui.Size(m.Total))
			break
		}
	}
	if st.State == wake.Ready {
		if err := idleLeft(ctx, clients, r, src, st.Instances, row); err != nil {
			row("Idle", "unknown (%v)", err)
		}
	}
	if st.State == wake.Warming && len(st.Instances) == 0 {
		if msg := lastFailure(ctx, clients, r.name, env.now().Add(-10*time.Minute)); msg != "" {
			found.add("AWS can't start an instance: "+msg, "wait, or vramless down and try another time")
		}
	}

	// The gateway keeps the rule on this machine's address; without it,
	// nothing does.
	if len(st.Instances) > 0 || gatewayUp {
		if err := checkRule(ctx, env, clients, r.name, gatewayUp, found); err != nil {
			found.add("the security group can't be checked: "+err.Error(), "vramless up")
		}
	}
	return true, nil
}

func idleLeft(ctx context.Context, clients *awsx.Clients, r stackRef, src *asg.Source, instances []asg.Instance, row func(string, string, ...any)) error {
	key, err := awsx.ReadAPIKey(ctx, clients.SSM, r.name)
	if err != nil {
		return err
	}
	timeout := time.Duration(r.stack.IdleTimeout)
	if deployed, _, err := tf.Deployed(r.dir); err == nil {
		if d, err := time.ParseDuration(deployed.IdleTimeout); err == nil {
			timeout = d
		}
	}
	i := slices.IndexFunc(instances, func(i asg.Instance) bool { return i.Health != nil })
	if i < 0 {
		return errors.New("the agent didn't answer")
	}
	idle, err := src.Idle(ctx, instances[i], key)
	if err != nil {
		return err
	}
	if instances[i].Health.Inflight > 0 {
		row("Idle", "busy with %d request(s); turns off after %s without one", instances[i].Health.Inflight, r.stack.IdleTimeout)
		return nil
	}
	row("Idle", "turns off in %s without a request", max(timeout-idle, 0).Round(time.Second))
	return nil
}

func checkRule(ctx context.Context, env cloudEnv, clients *awsx.Clients, stack string, gatewayUp bool, found *problems) error {
	group, err := awsx.SecurityGroup(ctx, clients.EC2, stack)
	if err != nil {
		return err
	}
	cidrs, err := awsx.OwnerCIDRs(ctx, clients.EC2, group)
	if err != nil {
		return err
	}
	ip, err := env.publicIP(ctx)
	if err != nil {
		return err
	}
	if !slices.Contains(cidrs, ip.String()+"/32") {
		fix := "vramless up"
		if gatewayUp {
			fix = "the gateway updates it within a minute; else vramless up"
		}
		found.add(fmt.Sprintf("the instance doesn't let this machine's address (%s) in", ip), fix)
	}
	return nil
}

// today prints the GPU time and the fallbacks of the current UTC day.
func today(ctx context.Context, env cloudEnv, r stackRef, row func(string, string, ...any)) error {
	now := env.now().UTC()
	midnight := now.Truncate(24 * time.Hour)
	path, err := meter.DefaultPath()
	if err != nil {
		return err
	}
	var reqs []meter.Request
	var ups []meter.Uptime
	if _, err := os.Stat(path); err == nil {
		store, err := meter.OpenSQLite(path)
		if err != nil {
			return err
		}
		defer store.Close()
		filter := meter.Filter{Stack: r.name, Since: midnight, Until: now}
		if reqs, err = store.Requests(ctx, filter); err != nil {
			return err
		}
		if ups, err = store.Uptimes(ctx, filter); err != nil {
			return err
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	rep := meter.Summarize(r.name, midnight, now, meter.ByNone, meter.Prices{}, reqs, ups)
	cost := money(&rep.GPU.CostUSD)
	if rep.GPU.UnpricedHours > 0 {
		cost = money(nil)
	}
	row("Today", "%.2f h of GPU time (%s), %d request(s), %d answered by Bedrock%s",
		rep.GPU.Hours, cost, rep.Total.Requests, rep.Total.BedrockRequests, reasons(rep.Total.FallbackReasons))
	return nil
}

// fallbackLine names the frontier model that answers while the GPU is off.
// It follows cold_policy: under wait or error the fallback only takes the
// requests a busy or failing GPU can't. With clients, a quota of 0 for the
// model's routing is a problem, as requests sent there would all fail.
func fallbackLine(ctx context.Context, load catalogLoader, clients *awsx.Clients, stack config.Stack, found *problems) string {
	if stack.Fallback == config.FallbackOff {
		return "off (--fallback off): requests wait for the GPU"
	}
	cat, err := load()
	if err != nil {
		return stack.Fallback
	}
	fb, route, err := frontierRoute(cat, stack)
	if err != nil {
		found.add(err.Error(), "vramless up --fallback <model>")
		return stack.Fallback + ", which the stack's routing can't reach"
	}
	if clients != nil {
		if q := awsx.BedrockQuotaCheck(ctx, clients, fb.Name, route.QuotaCode); q.Problem != "" && !q.Warning {
			found.add(fmt.Sprintf("the fallback, %s: %s", fb.Name, q.Problem), q.Fix)
		}
	}
	when := "while the GPU is off or busy"
	if stack.ColdPolicy != config.ColdFallback {
		when = fmt.Sprintf("only when the GPU is busy or fails (cold_policy: %s)", stack.ColdPolicy)
	}
	return fmt.Sprintf("%s answers %s, through %s", fb.Name, when, route.ProfileID)
}

// reasons writes fallback counts by reason: " (cold 3, overload 1)".
func reasons(by map[string]int) string {
	if len(by) == 0 {
		return ""
	}
	var parts []string
	for _, r := range slices.Sorted(maps.Keys(by)) {
		parts = append(parts, fmt.Sprintf("%s %d", strings.ReplaceAll(r, "_", " "), by[r]))
	}
	return " (" + strings.Join(parts, ", ") + ")"
}
