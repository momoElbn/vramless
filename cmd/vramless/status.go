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
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"github.com/momoElbn/vramless/internal/awsx"
	"github.com/momoElbn/vramless/internal/config"
	"github.com/momoElbn/vramless/internal/meter"
	"github.com/momoElbn/vramless/internal/openrouter"
	"github.com/momoElbn/vramless/internal/stackstate"
	"github.com/momoElbn/vramless/internal/team"
	"github.com/momoElbn/vramless/internal/tf"
	"github.com/momoElbn/vramless/internal/ui"
	"github.com/momoElbn/vramless/internal/version"
	"github.com/momoElbn/vramless/internal/wake"
	"github.com/momoElbn/vramless/internal/wake/asg"
)

func newStatusCmd(load catalogLoader, env cloudEnv) *cobra.Command {
	var stack string
	var verbose bool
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
			return runStatus(cmd.Context(), cmd.OutOrStdout(), load, env, stack, verbose)
		},
	}
	cmd.Flags().StringVar(&stack, "stack", "", "stack to show (default VRAMLESS_STACK, else dev)")
	cmd.Flags().BoolVar(&verbose, "verbose", false, "say every detail: instance IDs, the frontier models' inference profiles, fallback reasons")
	return cmd
}

// checkGatewayVersion warns when the gateway service still runs an older
// binary: `brew upgrade` replaces the CLI, but launchd keeps the old process
// until `vramless up` restarts it. A gateway that doesn't report a version is
// older than the field; a development build and a gateway that can't be
// reached are left alone, since `status` already says if it isn't running.
func checkGatewayVersion(ctx context.Context, env cloudEnv, r stackRef, baseURL string, found *problems) {
	if env.gatewayVersion == nil {
		return
	}
	// Only a release binary knows whether the user upgraded.
	if !version.Get().IsRelease() {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	running, err := env.gatewayVersion(ctx, baseURL)
	if err != nil {
		return // the row above already says it is running; don't double-report
	}
	cli := version.Get().Version
	switch {
	case running == "":
		found.add(fmt.Sprintf("the gateway is running, but doesn't report its version: it is older than this vramless (%s)", cli),
			"vramless up restarts it")
	case running != cli:
		found.add(fmt.Sprintf("the gateway is running %s, but this vramless is %s", running, cli),
			"vramless up restarts it on the new version")
	}
}

// problem is something wrong and the command that fixes it.
type problem struct{ what, fix string }

type problems []problem

func (p *problems) add(what, fix string) { *p = append(*p, problem{what, fix}) }

func runStatus(ctx context.Context, out io.Writer, load catalogLoader, env cloudEnv, flag string, verbose bool) error {
	env.timing = env.timing.withDefaults()
	r, err := env.loadStack(flag)
	if err != nil {
		return err
	}
	u := env.output(out)
	u.SetVerbose(verbose)
	modelLabel := r.stack.Model
	if r.stack.NoGPU() {
		modelLabel = r.stack.Fallback + ", no GPU"
	}
	if u.Pretty() {
		u.Header(r.name, modelLabel, r.stack.Region)
	} else {
		fmt.Fprintf(out, "Stack %s in %s, model %s\n\n", r.name, r.stack.Region, modelLabel)
	}

	var found problems
	row := func(label, format string, args ...any) {
		if u.Pretty() {
			fmt.Fprintf(out, "  %s %s\n", u.Dim(fmt.Sprintf("%-11s", label)), fmt.Sprintf(format, args...))
			return
		}
		fmt.Fprintf(out, "%-9s %s\n", label+":", fmt.Sprintf(format, args...))
	}

	services := env.services(r.home)
	gatewayUp := services.Installed(r.name) && services.Running(ctx, r.name)

	clients, err := env.aws(ctx, r.stack.Region)
	if err == nil {
		// The same check as in init and up, with the same fix.
		account, cred := awsx.Credentials(ctx, clients, false)
		if cred.Failed() {
			err = fmt.Errorf("%s: %s", cred.Name, cred.Problem)
			found.add(err.Error(), cred.Fix)
		} else if !r.stack.NoGPU() {
			// What the stack was last applied with is in S3: a stack another
			// computer set up shows here, and one it removed doesn't.
			if _, perr := stackstate.Pull(ctx, clients.S3, stackstate.Options{Account: account, Region: r.stack.Region, Stack: r.name, Dir: r.dir}); perr != nil {
				found.add(fmt.Sprintf("the stack's state in S3 could not be read: %v", perr), "check your AWS permissions for S3")
			}
		}
	} else {
		found.add(err.Error(), "check your AWS configuration, then `aws sso login` (or `aws configure`)")
	}
	if err != nil {
		if !r.stack.NoGPU() {
			row("GPU", "unknown")
		}
		clients = nil
	}

	deployed, hasState, derr := tf.Deployed(r.dir)
	if derr != nil {
		return derr
	}
	if r.stack.NoGPU() {
		// no GPU model to find or compare with what is deployed
	} else if m, err := findModel(load, r.stack.Model); err != nil {
		found.add(err.Error(), "vramless up --model <model>")
	} else if hasState && deployed.ModelRepo != "" && (deployed.ModelRepo != m.HFRepo || deployed.ModelRevision != m.Revision) {
		found.add(fmt.Sprintf("the deployed stack serves %s, not the config's %s", deployed.ServedName, m.ID), "vramless up")
	}

	// A stack with no GPU has nothing in AWS to ask about: it is "deployed"
	// once its gateway is meant to run.
	isDeployed := r.stack.NoGPU()
	if clients != nil && !r.stack.NoGPU() {
		if isDeployed, err = gpuStatus(ctx, u, env, clients, r, gatewayUp, row, &found); err != nil {
			return err
		}
	}

	switch {
	case gatewayUp:
		row("Gateway", "running on %s", gatewayBaseURL(r.stack.Gateway.Listen))
		checkGatewayVersion(ctx, env, r, gatewayBaseURL(r.stack.Gateway.Listen), &found)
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

	if r.stack.NoGPU() {
		row("Model", "%s", fallbackLine(ctx, load, clients, r, &found, u.Pretty()))
	} else if u.Pretty() {
		row("Fallback", "%s", fallbackLine(ctx, load, clients, r, &found, true))
		if r.stack.Hybrid != config.HybridOff {
			row("Plan agent", "%s", hybridLine(ctx, load, clients, r, &found, true))
		}
	} else {
		row("Frontier", "%s", fallbackLine(ctx, load, clients, r, &found, false))
		if r.stack.Hybrid != config.HybridOff {
			row("Hybrid", "%s", hybridLine(ctx, load, clients, r, &found, false))
		}
	}
	openRouterStatus(ctx, env, clients, r, row, &found)

	if err := today(ctx, u, env, load, r, row, &found); err != nil {
		found.add("the usage database can't be read: "+err.Error(), "check ~/.vramless/usage.db")
	}
	teamStatus(ctx, u, env, out, clients, r, &found)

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
func gpuStatus(ctx context.Context, u *ui.UI, env cloudEnv, clients *awsx.Clients, r stackRef, gatewayUp bool,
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
		if u.Pretty() { // no instance ID: --verbose has it
			parts := []string{i.Type, i.AZ}
			if !i.Launch.IsZero() {
				parts = append(parts, "up "+env.now().Sub(i.Launch).Round(time.Minute).String())
			}
			where = append(where, strings.Join(parts, " · "))
			continue
		}
		where = append(where, fmt.Sprintf("%s (%s, %s%s)", i.ID, i.Type, i.AZ, up))
	}
	switch {
	case u.Pretty() && len(where) > 0:
		row("GPU", "%s %s", stateStyle(u, st.State, state), u.Dim("· "+strings.Join(where, "; ")))
	case u.Pretty():
		row("GPU", "%s", stateStyle(u, st.State, state))
	case len(where) > 0:
		row("GPU", "%s: %s", state, strings.Join(where, "; "))
	default:
		row("GPU", "%s", state)
	}

	for _, i := range st.Instances {
		if i.Health != nil && i.Health.Mirror != nil && i.Health.Mirror.Total > 0 {
			m := i.Health.Mirror
			row("Weights", "copying into the bucket: %d%% (%s of %s)", min(m.Copied, m.Total)*100/m.Total, ui.Size(m.Copied), ui.Size(m.Total))
			break
		}
	}
	for _, i := range st.Instances {
		if i.Health == nil || i.Health.EngineExits == nil {
			continue
		}
		if e := i.Health.EngineExits; e != nil {
			found.add(fmt.Sprintf("the model's engine exited %d times on %s (last %s)", e.Count, i.ID, e.Status), "vramless logs; vramless down stops the instance")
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
func today(ctx context.Context, u *ui.UI, env cloudEnv, load catalogLoader, r stackRef, row func(string, string, ...any), found *problems) error {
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
	if r.stack.NoGPU() {
		// No GPU time to count: the requests, their tokens and what they cost.
		cost := "unknown"
		if prices, err := frontierPrices(ctx, load, r.cfg, r.stack, env.frontier.openRouter); err == nil {
			cost = money(meter.Summarize(r.name, midnight, now, meter.ByNone, prices, reqs, nil).Total.FrontierCostUSD)
		}
		t := meter.Summarize(r.name, midnight, now, meter.ByNone, meter.Prices{}, reqs, nil).Total
		if u.Pretty() {
			row("Today", "%s · %s tokens in, %s out · %s", plural(t.Requests, "request"), thousands(t.PromptTokens), thousands(t.CompletionTokens), shortMoney(cost))
		} else {
			row("Today", "%d request(s), %s prompt and %s completion tokens (%s)", t.Requests, thousands(t.PromptTokens), thousands(t.CompletionTokens), cost)
		}
		return nil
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
	if u.Pretty() {
		gpuCost := usd(rep.GPU.CostUSD)
		if rep.GPU.UnpricedHours > 0 {
			gpuCost = "no price yet"
		}
		line := fmt.Sprintf("%.2f h GPU · %s · %s", rep.GPU.Hours, gpuCost, plural(rep.Total.Requests, "request"))
		if n := rep.Total.FallbackRequests(); n > 0 {
			line += fmt.Sprintf(" · %d from the fallback%s", n, reasons(rep.Total.FallbackReasons))
		}
		if refused != "" {
			line += strings.Replace(refused, ", ", " · ", 1)
		}
		row("Today", "%s", line)
	} else {
		row("Today", "%.2f h of GPU time (%s), %d request(s), %d answered by the fallback%s%s",
			rep.GPU.Hours, cost, rep.Total.Requests, rep.Total.FallbackRequests(), reasons(rep.Total.FallbackReasons), refused)
	}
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
		if u.Pretty() {
			row("Planning", "%s · %s tokens in, %s out · %s", plural(t.HybridRequests, "request"),
				thousands(t.HybridPromptTokens), thousands(t.HybridCompletionTokens), shortMoney(hybridCost))
		} else {
			row("Planning", "%d hybrid request(s) today, %s prompt and %s completion tokens (%s)",
				t.HybridRequests, thousands(t.HybridPromptTokens), thousands(t.HybridCompletionTokens), hybridCost)
		}
	}
	return nil
}

// teamStatus lists the team's members and what each has used today (UTC). It
// runs only for a Team-tier stack with AWS clients; every member shows, active
// or offline, so a teammate who stepped away is still visible. A table that
// can't be read is a problem, not a crash.
func teamStatus(ctx context.Context, u *ui.UI, env cloudEnv, out io.Writer, clients *awsx.Clients, r stackRef, found *problems) {
	if !r.stack.IsTeam() || clients == nil {
		return
	}
	store := team.NewDynamo(clients.DynamoDB, awsx.TeamTableName(r.name))
	defer store.Close()
	members, err := store.ListMembers(ctx)
	if err != nil {
		found.add("the team table can't be read: "+err.Error(), "vramless up (it makes the table if it is missing)")
		return
	}
	usage, err := store.Usage(ctx, team.Day(env.now()))
	if err != nil {
		found.add("the team's usage can't be read: "+err.Error(), "vramless up")
		return
	}
	byUser := map[string]team.Usage{}
	for _, row := range usage {
		byUser[row.UserID] = row
	}
	// Active members first, then by username, so the table is stable.
	slices.SortStableFunc(members, func(a, b team.Member) int {
		if a.State != b.State {
			if a.State == team.StateActive {
				return -1
			}
			return 1
		}
		return strings.Compare(a.Username, b.Username)
	})
	active := 0
	for _, m := range members {
		if m.State == team.StateActive {
			active++
		}
	}
	fmt.Fprintln(out)
	fmt.Fprintf(out, "%s\n", u.Bold(fmt.Sprintf("Team · %s, %s active · today (UTC):", plural(len(members), "member"), strconv.Itoa(active))))
	w := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "USER\tUSERNAME\tCONTEXT\tSTATE\tREQUESTS\tINPUT\tOUTPUT")
	for _, m := range members {
		t := byUser[m.UserID]
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%d\t%s\t%s\n", m.UserID, m.Username, m.Context, m.State,
			t.Requests, thousands(t.PromptTokens), thousands(t.CompletionTokens))
	}
	if err := w.Flush(); err != nil {
		found.add("the team table can't be printed: "+err.Error(), "vramless up")
	}
}

// hybridLine names the frontier model that answers opencode's plan agent.
// With clients, a quota of 0 for the model's routing is a problem, as the
// plan agent's requests would all fail.
func hybridLine(ctx context.Context, load catalogLoader, clients *awsx.Clients, r stackRef, found *problems, short bool) string {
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
	case h.api != nil && short:
		return fmt.Sprintf("%s · your API %s · %s", h.api.Model, h.name, h.api.Location)
	case h.api != nil:
		return fmt.Sprintf("%s answers opencode's plan agent, through your API %s (%s)", h.api.Model, h.name, h.api.Location)
	case h.via == "OpenRouter" && short:
		return h.fb.Name + " · OpenRouter"
	case h.via == "OpenRouter":
		return fmt.Sprintf("%s answers opencode's plan agent, through OpenRouter (zero-retention providers only)", h.fb.Name)
	}
	if clients != nil {
		if q := awsx.BedrockQuotaCheck(ctx, clients.In(h.route.Region), h.fb.Name, h.route.QuotaCode); q.Problem != "" && !q.Warning {
			found.add(fmt.Sprintf("the hybrid model, %s: %s", h.fb.Name, q.Problem), q.Fix)
		}
	}
	if short {
		return h.fb.Name + " · Bedrock · " + geoLabel(h.route.Geo)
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
func fallbackLine(ctx context.Context, load catalogLoader, clients *awsx.Clients, r stackRef, found *problems, short bool) string {
	stack := r.stack
	if stack.Fallback == config.FallbackOff {
		if short {
			return "off · requests wait for the GPU"
		}
		return "off (--fallback off): requests wait for the GPU"
	}
	when := "while the GPU is off or busy"
	onlyWhen := ""
	if stack.NoGPU() {
		when = "every request (the stack has no GPU)"
	} else if stack.ColdPolicy != config.ColdFallback {
		when = fmt.Sprintf("only when the GPU is busy or fails (cold_policy: %s)", stack.ColdPolicy)
		onlyWhen = " · only when the GPU is busy or fails"
	}
	if a, ok := r.cfg.APIs[stack.Fallback]; ok {
		if short {
			return fmt.Sprintf("%s · your API %s · %s%s", a.Model, stack.Fallback, a.Location, onlyWhen)
		}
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
		if short {
			return fb.Name + " · OpenRouter" + onlyWhen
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
	if short {
		line = fb.Name + " · Bedrock · " + geoLabel(route.Geo) + onlyWhen
	}
	bs, err := backupRoutes(cat, stack)
	if err != nil {
		found.add(err.Error(), "vramless init")
		return line
	}
	if short {
		var names []string
		for _, b := range bs {
			names = append(names, b.Fallback.Name)
		}
		if len(names) > 0 {
			line += " · then " + strings.Join(names, ", ") + " when busy"
		}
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

// stateStyle colours the GPU's state: the accent when it can answer, bold while
// it starts or stops, plain when it is off.
func stateStyle(u *ui.UI, st wake.State, text string) string {
	switch st {
	case wake.Ready:
		return u.Accent(u.Bold(text))
	case wake.Warming, wake.Draining:
		return u.Bold(text)
	}
	return text
}

// shortMoney trims money()'s four places to two when the last two are zeros:
// "$1.9800" is "$1.98".
func shortMoney(s string) string {
	if i := strings.IndexByte(s, '.'); i > 0 && len(s)-i-1 == 4 && strings.HasSuffix(s, "00") {
		return s[:len(s)-2]
	}
	return s
}
