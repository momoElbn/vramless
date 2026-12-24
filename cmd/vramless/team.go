package main

// The team commands (Phase 12): the Team-tier membership a person changes
// after joining with `vramless up --tier team`. There are no admin commands:
// the AWS account is the trust boundary, and every member uses their own
// existing credentials. `up` is the everyday path; these are for changing the
// context, leaving and looking at the team's usage. They stay out of --help
// like the rest of the hidden commands (D16).

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/netip"
	"slices"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"github.com/momoElbn/vramless/bench/results"
	"github.com/momoElbn/vramless/internal/awsx"
	"github.com/momoElbn/vramless/internal/config"
	"github.com/momoElbn/vramless/internal/team"
	"github.com/momoElbn/vramless/internal/ui"
)

func newTeamCmd(env cloudEnv) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "team",
		Short: "Team-tier membership: change the context, leave, see the usage",
		Long: `Commands for a Team-tier stack, which several people share: one GPU, a
reservation of the context each holds, and a usage row per person.

Join with "vramless up --tier team"; there is nothing to set up by hand. There
are no admins and no approvals: the AWS account is the trust boundary, and
every member uses their own existing credentials.

  context <512k|1m>   reserve a different context, if the GPU has room for it
  leave               give up your place: your reservation goes and your local
                      gateway stops; your usage history stays for the reports
  usage               what each member has used, per person`,
	}
	cmd.AddCommand(newTeamContextCmd(env), newTeamLeaveCmd(env), newTeamUsageCmd(env))
	return cmd
}

func newTeamContextCmd(env cloudEnv) *cobra.Command {
	var stack string
	cmd := &cobra.Command{
		Use:   "context <512k|1m>",
		Short: "Reserve a different context on the shared GPU",
		Long: `Move your reservation to the 512K or the 1M context, if the GPU has room
for it. The server keeps running at the Team model's measured maximum; this is
the limit opencode is told and the slot you hold, not a separate GPU. When the
new size does not fit, your current one is kept and what does fit is offered.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runTeamContext(cmd.Context(), cmd, env, stack, args[0])
		},
	}
	cmd.Flags().StringVar(&stack, "stack", "", "team stack to change (default VRAMLESS_STACK, else dev)")
	return cmd
}

func newTeamLeaveCmd(env cloudEnv) *cobra.Command {
	var stack string
	var yes bool
	cmd := &cobra.Command{
		Use:   "leave",
		Short: "Give up your place on the team GPU",
		Long: `Leave the team: your membership and context reservation go, and your local
gateway stops. Your usage history stays for the reports, and the team itself —
the shared GPU and everyone else — is untouched, even when you are the last to
leave. "vramless down --remove" is the separate command that deletes the
stack's AWS setup.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runTeamLeave(cmd.Context(), cmd, env, stack, yes)
		},
	}
	cmd.Flags().StringVar(&stack, "stack", "", "team stack to leave (default VRAMLESS_STACK, else dev)")
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "don't ask before leaving")
	return cmd
}

func newTeamUsageCmd(env cloudEnv) *cobra.Command {
	var stack, since string
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "usage",
		Short: "Show what each member of the team has used",
		Long: `Show each member's requests and tokens over the last --since (7d, 36h;
today by default), in whole UTC days, per person. The GPU's cost split
is "vramless cost"; this is the usage behind it.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runTeamUsage(cmd.Context(), cmd, env, stack, since, asJSON)
		},
	}
	cmd.Flags().StringVar(&stack, "stack", "", "team stack to show (default VRAMLESS_STACK, else dev)")
	cmd.Flags().StringVar(&since, "since", "0s", "how far back to look: 7d, 36h (0 is today)")
	cmd.Flags().BoolVar(&asJSON, "json", false, "print the usage as JSON")
	return cmd
}

// teamMember is the stack and the member's identity, for the team commands.
type teamMember struct {
	ref     stackRef
	mem     config.Team
	store   team.Store
	clients *awsx.Clients
}

// openTeam loads the stack, checks it is a Team-tier stack this machine has
// joined, and opens its team table.
func openTeam(ctx context.Context, env cloudEnv, flag string) (teamMember, error) {
	var tm teamMember
	r, err := env.loadStack(flag)
	if err != nil {
		return tm, err
	}
	if !r.stack.IsTeam() {
		return tm, fmt.Errorf("stack %q is not a team stack: join one with `vramless up --tier team`", r.name)
	}
	if r.stack.Team == nil {
		return tm, fmt.Errorf("this machine has not joined team %q: run `vramless up --tier team`", r.name)
	}
	clients, err := env.awsClients(ctx, r.stack.Region)
	if err != nil {
		return tm, err
	}
	tm.ref, tm.clients = r, clients
	tm.mem = *r.stack.Team
	tm.store = team.NewDynamo(clients.DynamoDB, awsx.TeamTableName(r.name))
	return tm, nil
}

// currentCapacity is the measured context budget of a team on that model: from
// its newest committed team-capacity result, or unmeasured when it has none, so
// nothing is enforced and no number is claimed (the repo's rule for numbers).
func currentCapacity(model string) team.Capacity {
	tc, err := results.NewestTeamCapacity(model)
	if err != nil || tc == nil {
		return team.Capacity{Measured: false}
	}
	return team.Capacity{Units: tc.Units, Measured: true}
}

func runTeamContext(ctx context.Context, cmd *cobra.Command, env cloudEnv, stack, arg string) error {
	out := cmd.OutOrStdout()
	u := env.output(out)
	tm, err := openTeam(ctx, env, stack)
	if err != nil {
		return err
	}
	want, err := team.ParseContext(arg)
	if err != nil {
		return err
	}
	if team.Context(tm.mem.Context) == want {
		fmt.Fprintf(out, "You already reserve the %s context.\n", want)
		return nil
	}
	res, err := tm.store.ChangeContext(ctx, tm.mem.User, want, currentCapacity(tm.ref.stack.Model))
	if err != nil {
		return err
	}
	if !res.Admitted {
		return capacityRefused(u, want, res)
	}
	// Record the new context in this machine's config, so the gateway and
	// opencode use it without another AWS call.
	tm.ref.stack.Team.Context = int(want)
	if err := config.Save(tm.ref.path, tm.ref.cfg); err != nil {
		return err
	}
	u.Donef("Context changed to %s · `vramless up` applies it to opencode", want)
	return nil
}

// capacityRefused explains that a context does not fit and offers the ones
// that do.
func capacityRefused(u *ui.UI, want team.Context, res team.Result) error {
	u.Linef("")
	var offer []string
	if res.Fits512K {
		offer = append(offer, "512k")
	}
	if res.Fits1M {
		offer = append(offer, "1m")
	}
	if len(offer) > 0 {
		return fmt.Errorf("the GPU has no room for %s right now; it can still take %s: `vramless team context %s`", want, strings.Join(offer, " or "), offer[0])
	}
	return fmt.Errorf("the GPU has no room for %s or 512k right now, and you keep the one you have: try again once a teammate has run `vramless down` (`vramless status` shows who is connected)", want)
}

func runTeamLeave(ctx context.Context, cmd *cobra.Command, env cloudEnv, stack string, yes bool) error {
	out, in := cmd.OutOrStdout(), cmd.InOrStdin()
	tm, err := openTeam(ctx, env, stack)
	if err != nil {
		return err
	}
	if err := env.confirm(in, out, yes, fmt.Sprintf("Leave team %s in %s? Your membership and context reservation go; your usage history stays.", tm.ref.name, tm.ref.stack.Region)); err != nil {
		return err
	}
	// Release the reservation and the membership. The usage rows stay.
	if err := tm.store.Leave(ctx, tm.mem.User); err != nil {
		return err
	}
	// Stop this machine's gateway for the stack: it is no longer a member.
	services := env.services(tm.ref.home)
	if services.Installed(tm.ref.name) {
		if err := services.Remove(ctx, tm.ref.name); err != nil {
			fmt.Fprintf(cmd.ErrOrStderr(), "warning: the gateway was not stopped: %v\n", err)
		}
	}
	// Their address goes from the security group with them. A teammate's
	// gateway does the same within a minute, so a failure is only said.
	if err := closePort(ctx, env, tm); err != nil {
		fmt.Fprintf(cmd.ErrOrStderr(), "warning: this computer's address was not removed from the GPU's security group (a teammate's gateway removes it within a minute): %v\n", err)
	}
	// Drop the membership from this machine's config. The stack is updated in
	// the config that is saved, not just in the loaded copy.
	s := tm.ref.cfg.Stacks[tm.ref.name]
	s.Team = nil
	s.Mode = config.ModeSolo
	tm.ref.cfg.Stacks[tm.ref.name] = s
	tm.ref.stack.Team = nil
	tm.ref.stack.Mode = config.ModeSolo
	if err := config.Save(tm.ref.path, tm.ref.cfg); err != nil {
		return err
	}
	fmt.Fprintf(out, "You left team %s. The team and its GPU are untouched; `vramless up --tier team` joins again.\n", tm.ref.name)
	return nil
}

// closePort leaves the team's security group open to the remaining members'
// addresses only.
func closePort(ctx context.Context, env cloudEnv, tm teamMember) error {
	sg, err := awsx.SecurityGroup(ctx, tm.clients.EC2, tm.ref.name)
	if errors.Is(err, awsx.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	_, _, err = awsx.AllowAll(ctx, tm.clients.EC2, sg, func(ctx context.Context) ([]netip.Addr, error) {
		members, err := tm.store.ListMembers(ctx)
		return team.Addresses(members, env.now()), err
	}, awsx.Tags(tm.ref.name, releaseVersion()))
	return err
}

// usageRow is one member's usage over a span, for `team usage`.
type usageRow struct {
	UserID           string `json:"user_id"`
	Username         string `json:"username,omitempty"`
	Requests         int    `json:"requests"`
	PromptTokens     int    `json:"prompt_tokens"`
	CompletionTokens int    `json:"completion_tokens"`
}

func runTeamUsage(ctx context.Context, cmd *cobra.Command, env cloudEnv, stack, since string, asJSON bool) error {
	out := cmd.OutOrStdout()
	tm, err := openTeam(ctx, env, stack)
	if err != nil {
		return err
	}
	span, err := newUsageSpan(since, env.now())
	if err != nil {
		return err
	}
	// Sum the days in the span, per member.
	totals := map[string]team.Usage{}
	for day := span.start.UTC(); !day.After(span.end); day = day.AddDate(0, 0, 1) {
		rows, err := tm.store.Usage(ctx, team.Day(day))
		if err != nil {
			return err
		}
		for _, row := range rows {
			t := totals[row.UserID]
			t.UserID = row.UserID
			t.Requests += row.Requests
			t.PromptTokens += row.PromptTokens
			t.CompletionTokens += row.CompletionTokens
			totals[row.UserID] = t
		}
	}
	// Attach usernames where the team still has them.
	members, err := tm.store.ListMembers(ctx)
	if err != nil {
		return err
	}
	byID := map[string]string{}
	for _, m := range members {
		byID[m.UserID] = m.Username
	}
	ids := slices.Sorted(maps.Keys(totals))
	rows := make([]usageRow, 0, len(ids))
	for _, id := range ids {
		t := totals[id]
		rows = append(rows, usageRow{UserID: id, Username: byID[id], Requests: t.Requests, PromptTokens: t.PromptTokens, CompletionTokens: t.CompletionTokens})
	}
	if asJSON {
		enc := json.NewEncoder(out)
		enc.SetIndent("", "  ")
		return enc.Encode(rows)
	}
	u := env.output(out)
	u.Header(tm.ref.name, "team usage", tm.ref.stack.Region)
	w := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "USER\tUSERNAME\tREQUESTS\tINPUT\tOUTPUT\tTOTAL")
	for _, r := range rows {
		name := r.Username
		if name == "" {
			name = "(left)"
		}
		fmt.Fprintf(w, "%s\t%s\t%d\t%s\t%s\t%s\n", r.UserID, name, r.Requests,
			thousands(r.PromptTokens), thousands(r.CompletionTokens), thousands(r.PromptTokens+r.CompletionTokens))
	}
	return w.Flush()
}

// usageSpan is the [start, end] a --since names, ending now.
type usageSpan struct{ start, end time.Time }

func newUsageSpan(since string, now time.Time) (usageSpan, error) {
	end := now.UTC()
	if since == "" || since == "0" || since == "0s" {
		// Today only.
		return usageSpan{start: end.Truncate(24 * time.Hour), end: end}, nil
	}
	d, err := parseSince(since)
	if err != nil {
		return usageSpan{}, err
	}
	// From the start of its day: usage is kept by the day.
	return usageSpan{start: end.Add(-d).Truncate(24 * time.Hour), end: end}, nil
}
