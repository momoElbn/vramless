package main

// The Team-tier path of `vramless up` (Phase 12): finding the team in the
// account, joining or resuming it, and reserving the member's context. There
// are no admins, invites, IAM roles or groups: the AWS account is the trust
// boundary, and every member uses their own existing credentials. The shared
// state — members, their context reservations and their usage — lives in the
// stack's DynamoDB table, which the stack's Terraform makes (team = true).

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	dynamodbtypes "github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
	"github.com/aws/aws-sdk-go-v2/service/s3"

	"github.com/momoElbn/vramless/internal/awsx"
	"github.com/momoElbn/vramless/internal/catalog"
	"github.com/momoElbn/vramless/internal/config"
	"github.com/momoElbn/vramless/internal/team"
	"github.com/momoElbn/vramless/internal/tf"
	"github.com/momoElbn/vramless/internal/ui"
)

// discoverTeams lists the Team-tier stacks of an account and region: the ones
// whose recorded Terraform variables carry team = true. It is read-only, and a
// missing state bucket simply means no team yet, so it never breaks an up.
func discoverTeams(ctx context.Context, clients *awsx.Clients, account, region string) ([]string, error) {
	bucket := awsx.StateBucket(clients.S3, account, region)
	exists, err := bucket.Exists(ctx)
	if err != nil || !exists {
		return nil, nil // no state bucket: no team has been set up here
	}
	var stacks []string
	var marker *string
	for {
		out, err := clients.S3.ListObjectsV2(ctx, &s3.ListObjectsV2Input{
			Bucket:              aws.String(bucket.Name),
			ExpectedBucketOwner: aws.String(account),
			ContinuationToken:   marker,
		})
		if err != nil {
			return nil, fmt.Errorf("look for team stacks: %w", err)
		}
		for _, obj := range out.Contents {
			if stack, ok := strings.CutSuffix(aws.ToString(obj.Key), "/"+varsObjectName); ok && stack != "" {
				stacks = append(stacks, stack)
			}
		}
		if out.IsTruncated == nil || !aws.ToBool(out.IsTruncated) {
			break
		}
		marker = out.NextContinuationToken
	}
	var teams []string
	for _, stack := range stacks {
		data, err := bucket.Get(ctx, awsx.VarsKey(stack))
		if err != nil {
			continue // a stack without recorded variables is not a team to join
		}
		var v tf.Vars
		if json.Unmarshal(data, &v) != nil {
			continue
		}
		if v.Team {
			teams = append(teams, stack)
		}
	}
	return teams, nil
}

// varsObjectName is the object under a stack's prefix that holds its variables
// (awsx.VarsKey ends in it); discovery lists by it.
const varsObjectName = "stack.tfvars.json"

// recordedVars reads the variables a stack was last applied with from the
// account's state bucket: what every computer agrees the stack is, whatever
// this one's config says. It is nil for a stack that isn't set up.
func recordedVars(ctx context.Context, clients *awsx.Clients, account, region, stack string) (*tf.Vars, error) {
	bucket := awsx.StateBucket(clients.S3, account, region)
	exists, err := bucket.Exists(ctx)
	if err != nil {
		return nil, fmt.Errorf("read the setup of stack %s: %w", stack, err)
	}
	if !exists {
		return nil, nil
	}
	data, err := bucket.Get(ctx, awsx.VarsKey(stack))
	if errors.Is(err, awsx.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read the setup of stack %s: %w", stack, err)
	}
	var v tf.Vars
	if err := json.Unmarshal(data, &v); err != nil {
		return nil, fmt.Errorf("read the setup of stack %s: %w", stack, err)
	}
	return &v, nil
}

// notYoursAlone is the error for an up that would take a team's stack for one
// person: another tier's model, no GPU, or a config that isn't a team's.
func notYoursAlone(stack string) error {
	return fmt.Errorf("stack %q is a team's: its GPU is shared, so this computer can't use it alone or change its tier. "+
		"`vramless up --tier team --stack %s` joins the team; add `--stack <another name>` to the command you ran for a stack of your own", stack, stack)
}

// settleTeam compares the stack with what is set up in the account. A team's
// GPU is everyone's, so an up on it takes the settings the team runs with
// (d.shared) in place of this computer's, and changes them only with
// --team-update, while no teammate is on.
func settleTeam(ctx context.Context, u *ui.UI, clients *awsx.Clients, account string, d *deployment, o upOptions) error {
	rec, err := recordedVars(ctx, clients, account, d.stack.Region, d.name)
	if err != nil {
		return err
	}
	if rec == nil || !rec.Team {
		if o.teamUpdate {
			return fmt.Errorf("--team-update changes a team's setup, and stack %q has no team: `vramless up --tier team` makes one", d.name)
		}
		if rec != nil && d.stack.IsTeam() {
			u.Notef("Stack %s is set up for one person: this makes it a team's, which others in the account can join.", d.name)
		}
		return nil
	}
	if !d.stack.IsTeam() {
		return notYoursAlone(d.name)
	}
	if o.teamUpdate {
		others, err := activeTeammates(ctx, clients, *d)
		if err != nil {
			return err
		}
		if len(others) > 0 {
			return fmt.Errorf("--team-update turns the team's GPU off to change it, and %s is connected to it: run it again once they have run `vramless down` (`vramless status` shows who is connected)", strings.Join(others, ", "))
		}
		return nil
	}

	const explicit = "for everyone on the team: add --team-update to do that"
	i := slices.IndexFunc(d.catalog.Models, func(m catalog.Model) bool {
		return m.Tier == catalog.TierTeam && servedName(m) == rec.ServedName
	})
	if i < 0 {
		return fmt.Errorf("team %s serves %s, set up by Vramless %s, and this version (%s) doesn't have that model: update Vramless, then run `vramless up` again", d.name, rec.ServedName, rec.VramlessVersion, releaseVersion())
	}
	model := d.catalog.Models[i]
	switch {
	case o.model != "" && d.model.ID != model.ID:
		return fmt.Errorf("team %s serves %s; --model %s would change it %s", d.name, model.ID, o.model, explicit)
	case d.contextOverride:
		return fmt.Errorf("%s would change the GPU's context %s", envContext, explicit)
	case d.instanceTypeOverride:
		return fmt.Errorf("%s would change the GPU %s", envInstanceType, explicit)
	case o.chaos:
		return fmt.Errorf("--chaos would add an experiment that interrupts the GPU %s", explicit)
	}

	idle, err := time.ParseDuration(rec.IdleTimeout)
	if err != nil {
		return fmt.Errorf("the setup of team %s: idle_timeout: %w", d.name, err)
	}
	uptime, err := time.ParseDuration(rec.MaxUptime)
	if err != nil {
		return fmt.Errorf("the setup of team %s: max_uptime: %w", d.name, err)
	}
	s := d.cfg.Stacks[d.name]
	if s.Model != model.ID && d.model.ID != model.ID {
		u.Notef("Team %s serves %s, so this computer uses it too.", d.name, model.ID)
		s.Model, d.stack.Model = model.ID, model.ID // the gateway serves it by name
	}
	sameTimes := s.IdleTimeout.Std() == idle && s.MaxUptime.Std() == uptime
	switch {
	case sameTimes:
	case s.Team == nil: // joining: start from the team's
		s.IdleTimeout, s.MaxUptime = config.Duration(idle), config.Duration(uptime)
	default:
		u.Notef("The team's GPU keeps its own idle_timeout (%s) and max_uptime (%s), not this computer's (%s and %s) · `vramless up --team-update` changes them for everyone",
			idle, uptime, s.IdleTimeout, s.MaxUptime)
	}
	d.configChanged = d.configChanged || s.Model != d.cfg.Stacks[d.name].Model || !sameTimes && s.Team == nil
	d.cfg.Stacks[d.name] = s
	d.stack.IdleTimeout, d.stack.MaxUptime = config.Duration(idle), config.Duration(uptime)

	// The weights and the image are the ones the team runs, also when this
	// version's catalog pins others.
	model.HFRepo, model.Revision, model.Files, model.Image = rec.ModelRepo, rec.ModelRevision, rec.ModelFiles, rec.EngineImage
	d.model, d.profile = model, model.Profile()
	d.profile.InstanceTypes = rec.InstanceTypes
	d.shared = rec
	return nil
}

// unfinished reports whether a plan makes the instance group or the team's
// table for the first time: an up that made the team stopped halfway, so
// nobody is on the GPU yet, and any member may finish it.
func unfinished(p tf.Plan) bool {
	return slices.ContainsFunc(p.Create, func(a string) bool {
		return (a == groupResource || strings.HasPrefix(a, "aws_dynamodb_table.")) && !slices.Contains(p.Delete, a)
	})
}

// activeTeammates names the other members whose gateway is running now.
func activeTeammates(ctx context.Context, clients *awsx.Clients, d deployment) ([]string, error) {
	store := team.NewDynamo(clients.DynamoDB, awsx.TeamTableName(d.name))
	members, err := store.ListMembers(ctx)
	var noTable *dynamodbtypes.ResourceNotFoundException
	if errors.As(err, &noTable) {
		return nil, nil // the up that made the team stopped before its table
	}
	if err != nil {
		return nil, err
	}
	var out []string
	for _, m := range members {
		if m.State == team.StateActive && (d.stack.Team == nil || m.UserID != d.stack.Team.User) {
			out = append(out, m.Username)
		}
	}
	slices.Sort(out)
	return out, nil
}

// teamAddresses records the address this member is on and returns every
// address the team's security group lets in (awsx.AllowAll).
func teamAddresses(store team.Store, user string, now func() time.Time) func(context.Context, netip.Addr) ([]netip.Addr, error) {
	return func(ctx context.Context, own netip.Addr) ([]netip.Addr, error) {
		// Before the members are read, so that a teammate's gateway that
		// checks the rules now keeps this one.
		if err := store.SetAddress(ctx, user, own); err != nil {
			return nil, err
		}
		members, err := store.ListMembers(ctx)
		if err != nil {
			return nil, err
		}
		addrs := team.Addresses(members, now())
		if !slices.Contains(addrs, own) {
			addrs = append(addrs, own)
		}
		return addrs, nil
	}
}

// openPort lets this machine's address in on port 443: alone, or on a team
// stack next to the teammates'.
func openPort(ctx context.Context, u *ui.UI, env cloudEnv, clients *awsx.Clients, d deployment) error {
	sg, err := awsx.SecurityGroup(ctx, clients.EC2, d.name)
	if err != nil {
		return err
	}
	ip, err := env.publicIP(ctx)
	if err != nil {
		return err
	}
	tags := awsx.Tags(d.name, releaseVersion())
	if !d.stack.IsTeam() || d.stack.Team == nil {
		changed, err := awsx.AllowOnly(ctx, clients.EC2, sg, ip, tags)
		if err != nil {
			return err
		}
		if changed {
			u.Detailf("Port 443 is open to %s/32 only.", ip)
		}
		return nil
	}
	allowed := teamAddresses(team.NewDynamo(clients.DynamoDB, awsx.TeamTableName(d.name)), d.stack.Team.User, env.now)
	_, changed, err := awsx.AllowAll(ctx, clients.EC2, sg, func(ctx context.Context) ([]netip.Addr, error) { return allowed(ctx, ip) }, tags)
	if err != nil {
		return err
	}
	if changed {
		u.Detailf("Port 443 is open to %s/32 and the teammates' addresses only.", ip)
	}
	return nil
}

// checkTeamDiscovery refuses an up on a stack that is not the account's team
// when a team exists under another name, naming the command that joins it. It
// returns nil when this stack is the team, or there is no team yet (this up
// creates it). account is the one preflight already read.
func checkTeamDiscovery(ctx context.Context, u *ui.UI, clients *awsx.Clients, account string, d *deployment) error {
	if !d.stack.IsTeam() {
		return nil
	}
	teams, err := discoverTeams(ctx, clients, account, d.stack.Region)
	if err != nil {
		u.Detailf("team stacks could not be looked for: %v", err)
		return nil
	}
	for _, t := range teams {
		if t == d.name {
			return nil // this stack is the team
		}
	}
	if len(teams) > 0 {
		return fmt.Errorf("the account already has a team stack (%s); join it with `vramless up --tier team --stack %s`, or give this stack its own with a different region", strings.Join(teams, ", "), teams[0])
	}
	return nil
}

// joinTeam joins or resumes this machine on the team, reserving the member's
// context, and returns the context opencode should be told. It is called after
// the stack's Terraform has run, so the team table exists. A non-team stack is
// a no-op.
func joinTeam(ctx context.Context, u *ui.UI, env cloudEnv, clients *awsx.Clients, d *deployment, o upOptions, in io.Reader, out io.Writer) (team.Context, error) {
	if !d.stack.IsTeam() {
		return 0, nil
	}
	store := team.NewDynamo(clients.DynamoDB, awsx.TeamTableName(d.name))
	cap := currentCapacity()
	interactive := env.terminal(in) && !o.yes
	ask := &asker{ctx: ctx, p: env.ask(in, out), interactive: interactive}

	mem := config.Team{}
	if d.stack.Team != nil {
		mem = *d.stack.Team
		// Resume: the member is already recorded; keep their context.
		if _, err := store.GetMember(ctx, mem.User); err != nil {
			if !errors.Is(err, team.ErrNotFound) {
				return 0, err
			}
			mem = config.Team{} // the table lost them (a rebuilt team): rejoin
		}
	}
	if mem.User == "" {
		var err error
		mem, err = askMember(ctx, ask, env)
		if err != nil {
			return 0, err
		}
		id, err := newUserID()
		if err != nil {
			return 0, err
		}
		mem.User = id
		res, err := store.Join(ctx, team.Member{UserID: id, Username: mem.Username, Context: team.Context(mem.Context)}, cap)
		if err != nil {
			return 0, err
		}
		if !res.Admitted {
			return 0, joinRefused(u, team.Context(mem.Context), res)
		}
		u.Donef("Joined team %s as %s · %s context", d.name, mem.Username, team.Context(mem.Context))
	} else {
		if err := store.Heartbeat(ctx, mem.User); err != nil {
			return 0, err
		}
		u.Donef("Welcome back to team %s, %s · %s context", d.name, mem.Username, team.Context(mem.Context))
	}
	// Remember the membership on this machine, so the gateway, opencode and
	// the team commands know who they are without another AWS call.
	s := d.cfg.Stacks[d.name]
	s.Team = &mem
	d.cfg.Stacks[d.name] = s
	d.stack.Team = &mem
	if err := config.Save(d.path, d.cfg); err != nil {
		return 0, err
	}
	return team.Context(mem.Context), nil
}

// askMember asks the username and the context a new member reserves. Off a
// terminal, or with --yes, it takes the defaults without asking: the operating
// system's user name and the full 1M context.
func askMember(ctx context.Context, ask *asker, env cloudEnv) (config.Team, error) {
	defUser := env.login
	if defUser == "" {
		defUser = "member"
	}
	if !ask.interactive {
		return config.Team{Username: defUser, Context: int(team.Context1M)}, nil
	}
	username, err := ask.p.Input(ctx, "Your username on the team", defUser, func(s string) error {
		if strings.TrimSpace(s) == "" {
			return errors.New("a username cannot be empty")
		}
		return nil
	})
	if err != nil {
		return config.Team{}, err
	}
	ctxChoice, err := ask.selectOne("Which context do you want to reserve?", []ui.Option{
		{Label: "1M · the full context", Value: "1m"},
		{Label: "512K · half of it, leaves room for more teammates", Value: "512k"},
	}, "1m")
	if err != nil {
		return config.Team{}, err
	}
	c, err := team.ParseContext(ctxChoice)
	if err != nil {
		return config.Team{}, err
	}
	return config.Team{Username: strings.TrimSpace(username), Context: int(c)}, nil
}

// joinRefused explains that the chosen context does not fit, offering the ones
// that do.
func joinRefused(u *ui.UI, want team.Context, res team.Result) error {
	u.Linef("")
	var offer []string
	if res.Fits512K {
		offer = append(offer, "512K")
	}
	if res.Fits1M {
		offer = append(offer, "1M")
	}
	if len(offer) > 0 {
		return fmt.Errorf("the GPU has no room for %s right now; it can still take %s: run `vramless up --tier team` again and choose it", want, strings.Join(offer, " or "))
	}
	return fmt.Errorf("the GPU has no room for %s or 512K right now: run `vramless up --tier team` again once a teammate has run `vramless down` (`vramless status` shows who is connected)", want)
}

// newUserID is a generated, immutable member id: "u_" and 16 random hex
// digits. Usage history follows it, so a username change keeps it.
func newUserID() (string, error) {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("make a user id: %w", err)
	}
	return "u_" + hex.EncodeToString(b), nil
}
