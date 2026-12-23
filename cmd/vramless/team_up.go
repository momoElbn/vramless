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
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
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

// checkTeamDiscovery refuses an up on a stack that is not the account's team
// when a team exists under another name, naming the command that joins it. It
// returns nil when this stack is the team, or there is no team yet (this up
// creates it). account is the one preflight already read.
func checkTeamDiscovery(ctx context.Context, u *ui.UI, clients *awsx.Clients, account string, d *deployment) error {
	if d.model.Tier != catalog.TierTeam {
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
	if d.model.Tier != catalog.TierTeam {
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
	defUser := env.user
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
// that do or pointing at Scale mode.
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
	return fmt.Errorf("the GPU has no room for %s or 512K right now; a bigger team or department is Scale mode: `vramless scale enable` (an admin runs it, and it bills a load balancer)", want)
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
