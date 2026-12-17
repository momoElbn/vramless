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
	"github.com/momoElbn/vramless/internal/openrouter"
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
			fmt.Fprintf(out, "  %s %s\n", u.Dim(fmt.Sprintf("%-9s", label)), fmt.Sprintf(format, args...))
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

	row("Frontier", "%s", fallbackLine(ctx, load, clients, r, &found))
	if r.stack.Hybrid != config.HybridOff {
		row("Hybrid", "%s", hybridLine(ctx, load, clients, r, &found))
	}
	openRouterStatus(ctx, env, clients, r, row, &found)

	if err := today(ctx, env, load, r, row, &found); err != nil {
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

// today prints the GPU time and the fallbacks of the current UTC day, and
// the hybrid model's requests apart.
func today(ctx context.Context, env cloudEnv, load catalogLoader, r stackRef, row func(string, string, ...any), found *problems) error {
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
	refused := ""
	if n := total(rep.Total.FallbackRefusals); n > 0 {
		refused = fmt.Sprintf(", %d refused by it%s", n, reasons(rep.Total.FallbackRefusals))
		for _, cause := range slices.Sorted(maps.Keys(rep.Total.FallbackRefusals)) {
			what, fix := openrouter.CauseText(cause)
			found.add(fmt.Sprintf("%s: %d request(s) today waited for the GPU instead", what, rep.Total.FallbackRefusals[cause]), fix)
		}
	}
	row("Today", "%.2f h of GPU time (%s), %d request(s), %d answered by the fallback%s%s",
		rep.GPU.Hours, cost, rep.Total.Requests, rep.Total.FallbackRequests(), reasons(rep.Total.FallbackReasons), refused)
	if t := rep.Total; t.HybridRequests > 0 || r.stack.Hybrid != config.HybridOff {
		// Priced only when there is something to price: OpenRouter's
		// prices are read from it.
		hybridCost := "$0.0000"
		if t.HybridRequests > 0 {
			hybridCost = money(nil)
			if prices, err := frontierPrices(ctx, load, r.cfg, r.stack, env.frontier.openRouter); err == nil {
				hybridCost = money(meter.Summarize(r.name, midnight, now, meter.ByNone, meter.Prices{Hybrid: prices.Hybrid}, reqs, nil).Total.HybridCostUSD)
			}
		}
		row("Planning", "%d hybrid request(s) today, %s prompt and %s completion tokens (%s)",
			t.HybridRequests, thousands(t.HybridPromptTokens), thousands(t.HybridCompletionTokens), hybridCost)
	}
	return nil
}

// hybridLine names the frontier model that answers opencode's plan agent.
// With clients, a quota of 0 for the model's routing is a problem, as the
// plan agent's requests would all fail.
func hybridLine(ctx context.Context, load catalogLoader, clients *awsx.Clients, r stackRef, found *problems) string {
	cat, err := load()
	if err != nil {
		return r.stack.Hybrid
	}
	h, err := resolveHybrid(cat, r.cfg, r.stack)
	if err != nil {
		found.add(err.Error(), "vramless up --hybrid <model>, or --hybrid off")
		return r.stack.Hybrid + ", which the stack can't reach"
	}
	switch {
	case h.api != nil:
		return fmt.Sprintf("%s answers opencode's plan agent, through your API %s (%s)", h.api.Model, h.name, h.api.Location)
	case h.via == "OpenRouter":
		return fmt.Sprintf("%s answers opencode's plan agent, through OpenRouter (zero-retention providers only)", h.fb.Name)
	}
	if clients != nil {
		if q := awsx.BedrockQuotaCheck(ctx, clients.In(h.route.Region), h.fb.Name, h.route.QuotaCode); q.Problem != "" && !q.Warning {
			found.add(fmt.Sprintf("the hybrid model, %s: %s", h.fb.Name, q.Problem), q.Fix)
		}
	}
	return fmt.Sprintf("%s answers opencode's plan agent, through Bedrock (%s)", h.fb.Name, h.route.ProfileID)
}

func total(by map[string]int) int {
	n := 0
	for _, v := range by {
		n += v
	}
	return n
}

// openRouterStatus shows what the stack's OpenRouter key has spent, and its
// cap, when the stack uses OpenRouter. Reading it is free.
func openRouterStatus(ctx context.Context, env cloudEnv, clients *awsx.Clients, r stackRef, row func(string, string, ...any), found *problems) {
	if !usesOpenRouter(r) || clients == nil {
		return
	}
	key, err := awsx.ReadSecret(ctx, clients.SSM, awsx.OpenRouterKeyParam(r.name))
	if errors.Is(err, awsx.ErrNotFound) {
		row("Spend", "OpenRouter isn't connected")
		found.add("the stack uses OpenRouter, and has no OpenRouter key", "vramless init")
		return
	}
	if err != nil {
		row("Spend", "OpenRouter: unknown")
		return
	}
	info, err := env.frontier.openRouter.Key(ctx, key)
	switch {
	case errors.Is(err, openrouter.ErrUnauthorized):
		row("Spend", "OpenRouter refuses the key")
		found.add("OpenRouter no longer accepts the stack's key", "vramless init")
		return
	case err != nil:
		row("Spend", "OpenRouter: unknown (%v)", err)
		return
	}
	line := fmt.Sprintf("OpenRouter: $%.2f this month (UTC)", info.UsageMonthly)
	if info.Limit != nil && info.LimitRemaining != nil {
		line += fmt.Sprintf(", $%.2f left of the key's $%.2f cap", *info.LimitRemaining, *info.Limit)
		if *info.LimitRemaining <= 0 {
			what, fix := openrouter.CauseText(openrouter.CauseKeyLimit)
			found.add(what, fix)
		}
	}
	row("Spend", "%s · credits: %s", line, openrouter.CreditsURL)
}

// usesOpenRouter reports whether the stack's fallback or hybrid model goes
// through OpenRouter.
func usesOpenRouter(r stackRef) bool {
	if r.stack.Provider != config.ProviderOpenRouter {
		return false
	}
	for _, n := range []string{r.stack.Fallback, r.stack.Hybrid} {
		if _, api := r.cfg.APIs[n]; n != config.FallbackOff && !api {
			return true
		}
	}
	return false
}

// fallbackLine names the frontier model that answers while the GPU is off.
// It follows cold_policy: under wait or error the fallback only takes the
// requests a busy or failing GPU can't. With clients, a quota of 0 for the
// model's routing is a problem, as requests sent there would all fail.
func fallbackLine(ctx context.Context, load catalogLoader, clients *awsx.Clients, r stackRef, found *problems) string {
	stack := r.stack
	if stack.Fallback == config.FallbackOff {
		return "off (--fallback off): requests wait for the GPU"
	}
	when := "while the GPU is off or busy"
	if stack.ColdPolicy != config.ColdFallback {
		when = fmt.Sprintf("only when the GPU is busy or fails (cold_policy: %s)", stack.ColdPolicy)
	}
	if a, ok := r.cfg.APIs[stack.Fallback]; ok {
		return fmt.Sprintf("%s answers %s, through your API %s (%s)", a.Model, when, stack.Fallback, a.Location)
	}
	cat, err := load()
	if err != nil {
		return stack.Fallback
	}
	if stack.Provider == config.ProviderOpenRouter {
		fb, ok := cat.Fallbacks[stack.Fallback]
		if !ok || !fb.OnOpenRouter() {
			found.add(fmt.Sprintf("the fallback, %s, isn't offered through OpenRouter", stack.Fallback), "vramless init")
			return stack.Fallback + ", which OpenRouter doesn't offer"
		}
		return fmt.Sprintf("%s answers %s, through OpenRouter (zero-retention providers only)", fb.Name, when)
	}
	fb, route, err := frontierRoute(cat, stack)
	if err != nil {
		found.add(err.Error(), "vramless up --fallback <model>")
		return stack.Fallback + ", which the stack's routing can't reach"
	}
	if clients != nil {
		if q := awsx.BedrockQuotaCheck(ctx, clients.In(route.Region), fb.Name, route.QuotaCode); q.Problem != "" && !q.Warning {
			found.add(fmt.Sprintf("the fallback, %s: %s", fb.Name, q.Problem), q.Fix)
		}
	}
	line := fmt.Sprintf("%s answers %s, through Bedrock (%s)", fb.Name, when, route.ProfileID)
	bs, err := backupRoutes(cat, stack)
	if err != nil {
		found.add(err.Error(), "vramless init")
		return line
	}
	var names []string
	for _, b := range bs {
		names = append(names, fmt.Sprintf("%s (%s)", b.Fallback.Name, where(b.Route)))
	}
	if len(names) > 0 {
		line += "; when it is busy, " + strings.Join(names, ", then ")
	}
	return line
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
