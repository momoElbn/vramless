package main

// The questions of the team tier (Phase 12): whether to join the team the
// account already has, which model a new team serves, and the context the
// person reserves on its GPU. init asks them once the tier is chosen, and up
// asks a person who hasn't joined yet, before anything is made in AWS.

import (
	"context"
	"errors"
	"fmt"
	"net"
	"slices"
	"strconv"
	"strings"
	"time"

	dynamodbtypes "github.com/aws/aws-sdk-go-v2/service/dynamodb/types"

	"github.com/momoElbn/vramless/internal/awsx"
	"github.com/momoElbn/vramless/internal/catalog"
	"github.com/momoElbn/vramless/internal/config"
	"github.com/momoElbn/vramless/internal/team"
	"github.com/momoElbn/vramless/internal/tf"
	"github.com/momoElbn/vramless/internal/ui"
)

// soloStackName is the stack of a person who wants their own GPU while the
// stack they asked for is a team's.
const soloStackName = "solo"

// scaleNotice is what a person reads when the team's GPU is full.
const scaleNotice = "Scale mode, a pool of GPUs for bigger teams, is coming in v1.0."

// teamGPU is the team an account has.
type teamGPU struct {
	stack   string
	vars    *tf.Vars // the setup it runs with
	model   catalog.Model
	members []team.Member
}

// findTeam returns the account's team, or nil when it has none. prefer is the
// stack to return when there are several.
func findTeam(ctx context.Context, clients *awsx.Clients, account, region string, cat *catalog.Catalog, prefer string) (*teamGPU, error) {
	teams, err := discoverTeams(ctx, clients, account, region)
	if err != nil || len(teams) == 0 {
		return nil, err
	}
	g := &teamGPU{stack: teams[0]}
	if slices.Contains(teams, prefer) {
		g.stack = prefer
	}
	if g.vars, err = recordedVars(ctx, clients, account, region, g.stack); err != nil || g.vars == nil {
		return nil, err
	}
	var ok bool
	if g.model, ok = teamModel(cat, g.vars); !ok {
		return nil, unknownTeamModel(g.stack, g.vars)
	}
	if g.members, err = teamMembers(ctx, clients, g.stack); err != nil {
		return nil, err
	}
	return g, nil
}

// teamModel is the catalog's model that a team's recorded setup serves.
func teamModel(cat *catalog.Catalog, v *tf.Vars) (catalog.Model, bool) {
	i := slices.IndexFunc(cat.Models, func(m catalog.Model) bool {
		return m.Tier == catalog.TierTeam && servedName(m) == v.ServedName
	})
	if i < 0 {
		return catalog.Model{}, false
	}
	return cat.Models[i], true
}

func unknownTeamModel(stack string, v *tf.Vars) error {
	return fmt.Errorf("team %s serves %s, set up by Vramless %s, and this version (%s) doesn't have that model: update Vramless, then run `vramless up` again", stack, v.ServedName, v.VramlessVersion, releaseVersion())
}

// teamMembers lists a team's members; none when the up that made the team
// stopped before its table.
func teamMembers(ctx context.Context, clients *awsx.Clients, stack string) ([]team.Member, error) {
	members, err := team.NewDynamo(clients.DynamoDB, awsx.TeamTableName(stack)).ListMembers(ctx)
	var noTable *dynamodbtypes.ResourceNotFoundException
	if errors.As(err, &noTable) {
		return nil, nil
	}
	return members, err
}

// connected names the members whose gateway is running now, but user.
func (g *teamGPU) connected(user string) []string {
	var out []string
	for _, m := range g.members {
		if m.State == team.StateActive && m.UserID != user {
			out = append(out, m.Username)
		}
	}
	slices.Sort(out)
	return out
}

// holds reports whether the member's place is theirs already: their gateway
// is connected, or their context still fits.
func (g *teamGPU) holds(m config.Team) bool {
	if slices.ContainsFunc(g.members, func(t team.Member) bool { return t.UserID == m.User && t.State == team.StateActive }) {
		return true
	}
	return team.Fits(g.members, m.User, currentCapacity()).Has(team.Context(m.Context))
}

// joinQuestions asks a person whether to join the team and with which context.
// mine is their membership of it, if they have one, and asked whether they
// named the team's stack themselves. It returns the membership, or where they
// went instead: a tier's name, or backChoice.
func joinQuestions(ask *asker, env cloudEnv, cat *catalog.Catalog, g *teamGPU, mine *config.Team, asked bool, back string) (*config.Team, string, error) {
	mem := config.Team{Context: int(team.Context1M)}
	if mine != nil {
		mem = *mine
	}
	fits := team.Fits(g.members, mem.User, currentCapacity())
	if !fits.Fits512K {
		to, err := askFull(ask, cat, g, back)
		return nil, to, err
	}
	if mine == nil || !asked {
		on := "nobody is connected now"
		if names := g.connected(mem.User); len(names) > 0 {
			on = "connected now: " + strings.Join(names, ", ")
		}
		yes, err := ask.p.Confirm(ask.ctx, fmt.Sprintf("Your account has a team, %s, on %s (%s). Join it?", g.stack, teamModelLabel(g.model), on), true)
		if err != nil {
			return nil, "", err
		}
		if !yes {
			return nil, backChoice, nil
		}
	}
	member, err := askMembership(ask, env, fits, mem, back)
	if err != nil {
		return nil, "", err
	}
	if member == nil {
		return nil, backChoice, nil
	}
	return member, "", nil
}

// askFull says that no context fits on the team's GPU, and offers the tiers
// that are one person's.
func askFull(ask *asker, cat *catalog.Catalog, g *teamGPU, back string) (string, error) {
	var options []ui.Option
	for _, t := range []catalog.Tier{catalog.TierBudget, catalog.TierPremium} {
		if tierHasModel(cat, t) {
			options = append(options, ui.Option{Label: tierTitle(t), Value: string(t)})
		}
	}
	options = append(options, ui.Option{Label: back, Value: backChoice})
	return ask.selectWithDescription(fmt.Sprintf("The GPU of team %s is full. Move to another tier?", g.stack), options, options[0].Value,
		func(string) string { return scaleNotice })
}

// askMembership asks the context to reserve, among those that fit, and a new
// member's username. It returns nil when the person goes back.
func askMembership(ask *asker, env cloudEnv, fits team.Result, mem config.Team, back string) (*config.Team, error) {
	c, err := askTeamContext(ask, fits, team.Context(mem.Context), back)
	if err != nil || c == 0 {
		return nil, err
	}
	mem.Context = int(c)
	if mem.User == "" {
		if mem.Username, err = askUsername(ask, env); err != nil {
			return nil, err
		}
		if mem.User, err = newUserID(); err != nil {
			return nil, err
		}
	}
	return &mem, nil
}

// askTeamContext asks which context to reserve; 0 is back.
func askTeamContext(ask *asker, fits team.Result, def team.Context, back string) (team.Context, error) {
	var options []ui.Option
	if fits.Fits1M {
		options = append(options, ui.Option{Label: "1M · the full context", Value: "1m"})
	}
	if fits.Fits512K {
		options = append(options, ui.Option{Label: "512K · leaves room for more teammates", Value: "512k"})
	}
	if back != "" {
		options = append(options, ui.Option{Label: back, Value: backChoice})
	}
	start := "512k"
	if fits.Fits1M && def == team.Context1M {
		start = "1m"
	}
	v, err := ask.selectWithDescription("Which context do you want to reserve?", options, start, func(string) string {
		if !fits.Fits1M {
			return "Only 512K fits now: your teammates hold the rest of the GPU."
		}
		return ""
	})
	if err != nil || v == backChoice {
		return 0, err
	}
	return team.ParseContext(v)
}

// defaultUsername is the name a member joins under when nothing is asked.
func defaultUsername(env cloudEnv) string {
	if env.login == "" {
		return "member"
	}
	return env.login
}

func askUsername(ask *asker, env cloudEnv) (string, error) {
	name, err := ask.p.Input(ask.ctx, "Your username on the team", defaultUsername(env), func(s string) error {
		if strings.TrimSpace(s) == "" {
			return errors.New("a username cannot be empty")
		}
		return nil
	})
	return strings.TrimSpace(name), err
}

// chooseTeamModel asks which model a new team's GPU serves. The context isn't
// part of it: the server runs at the model's full context, and each member
// reserves their own.
func chooseTeamModel(ask *asker, cat *catalog.Catalog, def string, info map[string]variantInfo) (string, error) {
	var options []ui.Option
	for _, m := range tierModels(cat, catalog.TierTeam) {
		options = append(options, ui.Option{Label: teamModelLabel(m), Value: m.ID})
	}
	options = append(options, ui.Option{Label: backChoice, Value: backChoice})
	if !slices.ContainsFunc(options, func(o ui.Option) bool { return o.Value == def }) {
		def = options[0].Value
	}
	return ask.selectWithDescription("Which model should the team share?", options, def, func(value string) string {
		return variantInfoLine(info[value])
	})
}

// teamModelLabel names a team's model without a context, which each member
// chooses.
func teamModelLabel(m catalog.Model) string {
	name := m.Family
	if name == "" {
		name = m.ID
	}
	if m.Quant == "" {
		return name
	}
	return name + " · " + m.Quant
}

// moveToTeam gives a stack the settings of the team it joins, so that the
// config says what the GPU does.
func moveToTeam(s config.Stack, g *teamGPU) config.Stack {
	s.Model = g.model.ID
	if d, err := time.ParseDuration(g.vars.IdleTimeout); err == nil {
		s.IdleTimeout = config.Duration(d)
	}
	if d, err := time.ParseDuration(g.vars.MaxUptime); err == nil {
		s.MaxUptime = config.Duration(d)
	}
	return s
}

// stackIn returns the stack of that name in the region from the config at
// path, or a new one, whose gateway listens on a port no other stack here has.
// Only what the file has counts: a loaded config always holds a default stack.
func stackIn(cfg *config.Config, path, name, region string) config.Stack {
	if s := cfg.Stacks[name]; s.Region == region && config.Configured(path, name) {
		return s
	}
	s := config.Defaults()
	s.Region = region
	host, port, err := net.SplitHostPort(s.Gateway.Listen)
	n, atoiErr := strconv.Atoi(port)
	if err != nil || atoiErr != nil {
		return s
	}
	taken := func(addr string) bool {
		for other, o := range cfg.Stacks {
			if other != name && o.Gateway.Listen == addr && config.Configured(path, other) {
				return true
			}
		}
		return false
	}
	for taken(s.Gateway.Listen) {
		n++
		s.Gateway.Listen = net.JoinHostPort(host, strconv.Itoa(n))
	}
	return s
}

// dropDefault leaves the default stack out of a config that is about to be
// saved for another stack, unless the file has it: the person didn't set it up.
func dropDefault(cfg *config.Config, path string) {
	if !config.Configured(path, config.DefaultStackName) {
		delete(cfg.Stacks, config.DefaultStackName)
	}
}

// ownStack is the stack for a person's own GPU: name, unless that one is a
// team's in the account; then "solo", or the next free name after it.
func ownStack(ctx context.Context, clients *awsx.Clients, account, region string, cfg *config.Config, name string) (string, error) {
	rec, err := recordedVars(ctx, clients, account, region, name)
	if err != nil || rec == nil || !rec.Team {
		return name, err
	}
	for i := 1; ; i++ {
		name = soloStackName
		if i > 1 {
			name += "-" + strconv.Itoa(i)
		}
		if s, ok := cfg.Stacks[name]; ok && !s.IsTeam() && s.Region == region {
			return name, nil // theirs from before
		}
		if rec, err = recordedVars(ctx, clients, account, region, name); err != nil {
			return "", err
		}
		if rec == nil {
			return name, nil
		}
	}
}

// ownStackNote says that the person's own GPU is another stack than the team's.
func ownStackNote(u *ui.UI, from, to string) {
	u.Notef("%s is the team's, so your own GPU is stack %s · `%s`", from, to, nextAfterInit(to))
}

// askTeam is up's side of the questions: it asks a person who has no place on
// the team yet, or whose place went to someone else while they were away. It
// returns true when up has to start again, for the stack or tier now in o.
func askTeam(ctx context.Context, u *ui.UI, ask *asker, env cloudEnv, clients *awsx.Clients, account string, d *deployment, o *upOptions) (bool, error) {
	if !d.stack.IsTeam() || !ask.interactive || o.dryRun || o.teamUpdate {
		return false, nil
	}
	if o.member != nil {
		d.member = o.member // answered before up started again
		return false, nil
	}
	g, err := findTeam(ctx, clients, account, d.stack.Region, d.catalog, d.name)
	if err != nil {
		return false, err
	}
	const stop = "Not now"
	mine := d.stack.Team
	if g == nil {
		if mine != nil {
			return false, nil
		}
		d.member, err = askMembership(ask, env, team.Fits(nil, "", currentCapacity()), config.Team{Context: int(team.Context1M)}, stop)
		if err == nil && d.member == nil {
			err = ui.ErrCancelled
		}
		return false, err
	}
	if g.stack != d.name {
		mine = d.cfg.Stacks[g.stack].Team
	}
	if g.stack == d.name && mine != nil && g.holds(*mine) {
		return false, nil
	}
	member, to, err := joinQuestions(ask, env, d.catalog, g, mine, g.stack == d.name, stop)
	switch {
	case err != nil:
		return false, err
	case to == backChoice:
		return false, ui.ErrCancelled
	case to != "":
		own, err := ownStack(ctx, clients, account, d.stack.Region, d.cfg, d.name)
		if err != nil {
			return false, err
		}
		if own != d.name {
			ownStackNote(u, d.name, own)
		}
		o.tier, o.model, o.stack = to, "", own
		base := stackIn(d.cfg, d.path, own, d.stack.Region)
		o.base = &base
		return true, nil
	case g.stack != d.name:
		u.Notef("The team is stack %s · `%s` from now on", g.stack, nextAfterInit(g.stack))
		o.tier, o.model, o.stack, o.member = string(catalog.TierTeam), "", g.stack, member
		base := stackIn(d.cfg, d.path, g.stack, d.stack.Region)
		o.base = &base
		return true, nil
	}
	d.member = member
	return false, nil
}
