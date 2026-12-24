package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/autoscaling"
	"github.com/spf13/cobra"

	"github.com/momoElbn/vramless/internal/awsx"
	"github.com/momoElbn/vramless/internal/meter"
	"github.com/momoElbn/vramless/internal/openrouter"
	"github.com/momoElbn/vramless/internal/stackstate"
	"github.com/momoElbn/vramless/internal/tf"
	"github.com/momoElbn/vramless/internal/ui"
)

type downOptions struct {
	stack              string
	remove, purge, yes bool
}

func newDownCmd(env cloudEnv) *cobra.Command {
	var o downOptions
	cmd := &cobra.Command{
		Use:   "down",
		Short: "Stop the gateway and turn the GPU off",
		Long: `Stop the gateway and turn the GPU off now. Nothing is deleted: the next
"vramless up" reuses the setup. The GPU also turns itself off after
idle_timeout, so "down" is optional.

--remove deletes the AWS setup, the API key included, but keeps the bucket with
the model weights. --purge deletes that bucket too (and implies --remove). Both
ask first; --yes answers.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
			defer stop()
			o.remove = o.remove || o.purge
			return runDown(ctx, cmd, env, o)
		},
	}
	f := cmd.Flags()
	f.StringVar(&o.stack, "stack", "", "stack to take down (default VRAMLESS_STACK, else dev)")
	f.BoolVar(&o.remove, "remove", false, "delete the AWS setup, keeping the weights bucket")
	f.BoolVar(&o.purge, "purge", false, "delete the AWS setup and the weights bucket")
	f.BoolVarP(&o.yes, "yes", "y", false, "don't ask before deleting")
	return cmd
}

func runDown(ctx context.Context, cmd *cobra.Command, env cloudEnv, o downOptions) error {
	out := cmd.OutOrStdout()
	env.timing = env.timing.withDefaults()
	u := env.output(out)
	defer u.Stop()
	say := sayer(u)
	r, err := env.loadStack(o.stack)
	if err != nil {
		return err
	}
	u.Header(r.name, r.stack.Region)
	var clients *awsx.Clients
	var account string
	isTeam := r.stack.IsTeam()
	if o.remove {
		// Read before the question, which has to say whose stack it is: this
		// computer may have left the team, or never joined it.
		if clients, account, err = downAccount(ctx, env, r); err != nil {
			return err
		}
		rec, err := recordedVars(ctx, clients, account, r.stack.Region, r.name)
		if err != nil {
			return err
		}
		isTeam = isTeam || rec != nil && rec.Team
		question := fmt.Sprintf("Delete the AWS setup of stack %s in %s (network, instance group, role, logs and API key)? The weights bucket is kept.", r.name, r.stack.Region)
		if _, hasState, _ := tf.Deployed(r.dir); r.stack.NoGPU() && !hasState {
			question = fmt.Sprintf("Delete the API key and the provider keys of stack %s? It has no GPU setup in AWS.", r.name)
		}
		if o.purge {
			question = fmt.Sprintf("Delete the AWS setup of stack %s in %s AND the weights bucket with every model in it?", r.name, r.stack.Region)
		}
		if isTeam {
			question += " It is a team stack: this deletes the team — every member's place, context reservation and usage history — for everyone."
		}
		if err := env.confirm(cmd.InOrStdin(), out, o.yes, question); err != nil {
			return err
		}
	}

	services := env.services(r.home)
	if services.Installed(r.name) {
		if err := services.Remove(ctx, r.name); err != nil {
			return fmt.Errorf("stop the gateway: %w", err)
		}
		u.Donef("%s", say("Gateway stopped", "The gateway is stopped."))
	}

	// A team stack's plain down disconnects this member only: the shared GPU
	// stays for teammates and turns itself off when idle, and the membership
	// and usage history stay. Only --remove deletes the stack (Phase 12).
	if isTeam && !o.remove {
		u.Linef("")
		u.Notef("%s", say("The team's GPU stays for your teammates · `vramless up` reconnects",
			"Your gateway is stopped. The team's GPU stays for teammates and turns itself off when idle; your membership and usage history stay. `vramless down --remove` deletes the whole team."))
		return nil
	}

	if clients == nil {
		if clients, account, err = downAccount(ctx, env, r); err != nil {
			return err
		}
	}

	group := awsx.GroupName(r.name)
	_, err = awsx.DescribeGroup(ctx, clients.ASG, group)
	deployed := err == nil
	if deployed && !o.remove {
		// A team's GPU is the team's, also for a computer that left it or
		// never joined, whose config says solo.
		shared, err := teamStack(ctx, clients, account, r)
		if err != nil {
			return err
		}
		if shared {
			u.Linef("")
			u.Notef("Stack %s is a team's, which this computer isn't on: its GPU stays for them and turns itself off when idle. `vramless up --tier team --stack %s` joins them.", r.name, r.name)
			return nil
		}
	}
	switch {
	case deployed:
		if err := awsx.SetDesired(ctx, clients.ASG, group, 0); err != nil {
			return err
		}
		u.Donef("%s", say("Instance off", "The instance is off, or shutting down."))
		if err := endUptime(ctx, r.name, env.now()); err != nil {
			fmt.Fprintf(cmd.ErrOrStderr(), "warning: the usage database was not updated: %v\n", err)
		}
	case errors.Is(err, awsx.ErrNotFound):
		if !o.remove && r.stack.NoGPU() {
			u.Linef("")
			u.Notef("%s", say("No GPU to turn off · `vramless up` starts the gateway again",
				"This stack has no GPU, so only the gateway ran: `vramless up` starts it again."))
			return nil
		}
		if !o.remove {
			u.Notef("Nothing is deployed for stack %s in %s.", r.name, r.stack.Region)
			return nil
		}
	default:
		return err
	}
	if !o.remove {
		u.Linef("")
		u.Notef("%s", say("Nothing was deleted · `vramless up` starts it again · `vramless down --remove` deletes the setup",
			"Nothing was deleted: `vramless up` starts it again, and `vramless down --remove` deletes the setup."))
		return nil
	}
	return remove(ctx, u, env, clients, r, account, deployed, o.purge)
}

// downAccount signs in to the stack's account.
func downAccount(ctx context.Context, env cloudEnv, r stackRef) (*awsx.Clients, string, error) {
	clients, err := env.awsClients(ctx, r.stack.Region)
	if err != nil {
		return nil, "", err
	}
	account, err := awsx.Account(ctx, clients.STS)
	if err != nil {
		return nil, "", fmt.Errorf("%w; sign in with `aws sso login`, or `aws configure`. The GPU turns itself off after idle_timeout meanwhile", err)
	}
	return clients, account, nil
}

// teamStack reports whether the stack is a team's. When S3 can't say, this
// computer's own record of the stack does: a person's GPU is still turned off.
func teamStack(ctx context.Context, clients *awsx.Clients, account string, r stackRef) (bool, error) {
	rec, err := recordedVars(ctx, clients, account, r.stack.Region, r.name)
	if err == nil {
		return rec != nil && rec.Team, nil
	}
	local, known, lerr := tf.Deployed(r.dir)
	if lerr != nil || !known {
		return false, fmt.Errorf("%w; the GPU was left as it is, and turns itself off after idle_timeout", err)
	}
	return local.Team, nil
}

// endUptime records that the stack's instances stopped now.
func endUptime(ctx context.Context, stack string, now time.Time) error {
	path, err := meter.DefaultPath()
	if err != nil {
		return err
	}
	if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	store, err := meter.OpenSQLite(path)
	if err != nil {
		return err
	}
	defer store.Close()
	return meter.SyncUptime(ctx, store, stack, nil, now, nil)
}

// otherStacks returns the other stacks of this account and region, which use
// the same bucket.
func otherStacks(ctx context.Context, c awsx.AutoScaling, stack string) ([]string, error) {
	var out []string
	in := &autoscaling.DescribeAutoScalingGroupsInput{}
	for {
		res, err := c.DescribeAutoScalingGroups(ctx, in)
		if err != nil {
			return nil, fmt.Errorf("list the other stacks: %w", err)
		}
		for _, g := range res.AutoScalingGroups {
			name, ok := strings.CutPrefix(aws.ToString(g.AutoScalingGroupName), "vramless-")
			name, isGPU := strings.CutSuffix(name, "-gpu")
			if ok && isGPU && name != stack {
				out = append(out, name)
			}
		}
		if res.NextToken == nil {
			slices.Sort(out)
			return out, nil
		}
		in.NextToken = res.NextToken
	}
}

func remove(ctx context.Context, u *ui.UI, env cloudEnv, clients *awsx.Clients, r stackRef, account string, deployed, purge bool) error {
	bucket := awsx.Bucket{S3: clients.S3, Name: awsx.BucketName(account, r.stack.Region), Account: account}
	// Decided before anything is destroyed: the bucket is shared.
	if purge {
		others, err := otherStacks(ctx, clients.ASG, r.name)
		if err != nil {
			return err
		}
		if len(others) > 0 {
			u.Notef("Keeping the bucket %s: stack %s uses it too. Purge it from the last stack.", bucket.Name, strings.Join(others, ", "))
			purge = false
		}
	}

	// Before the state is looked for: it is in this region's bucket.
	if err := checkSameTarget(deployment{stackRef: r}, account); err != nil {
		return err
	}
	// The state is in the account's state bucket. One from before Phase 11D is
	// moved there first: down is how it goes away.
	store, err := stackstate.Prepare(ctx, clients.S3, stackstate.Options{
		Account: account, Region: r.stack.Region, Stack: r.name, Dir: r.dir, Version: releaseVersion(),
	})
	if err != nil {
		return err
	}
	if store != nil && store.Moved {
		u.Notef("The Terraform state of stack %s moved from this computer to s3://%s.", r.name, store.Bucket.Name)
	}
	_, hasState, err := tf.Deployed(r.dir)
	if err != nil {
		return err
	}
	destroyed := false
	switch {
	case hasState && store != nil:
		if destroyed, err = destroy(ctx, u, env, r, store, bucket, purge); err != nil {
			return fmt.Errorf("%w (Terraform's output is in %s; run the command again)", err, tf.LogPath(r.dir))
		}
	case deployed:
		return fmt.Errorf("stack %q exists in AWS, but there is no Terraform state for it in S3: an older Vramless set it up and kept the state on that computer. "+
			"Run `vramless down --remove` there, which moves the state to S3 first, or `vramless up` there to use it from here too", r.name)
	}
	if err := awsx.DeleteParameter(ctx, clients.SSM, awsx.APIKeyParam(r.name)); err != nil {
		return err
	}
	// The provider keys init stored: OpenRouter's, and each API's.
	providerKeys := []string{awsx.OpenRouterKeyParam(r.name)}
	for _, api := range slices.Sorted(maps.Keys(r.cfg.APIs)) {
		providerKeys = append(providerKeys, awsx.ProviderAPIKeyParam(r.name, api))
	}
	hadOpenRouter := false
	if _, err := awsx.ReadSecret(ctx, clients.SSM, providerKeys[0]); err == nil {
		hadOpenRouter = true
	}
	for _, p := range providerKeys {
		if err := awsx.DeleteParameter(ctx, clients.SSM, p); err != nil {
			return err
		}
	}
	if hadOpenRouter {
		u.Notef("The OpenRouter key is deleted from SSM. It still works at OpenRouter until you delete it there: %s", openrouter.KeysURL)
	}
	for _, name := range []string{"stack.tfvars.json", "plan.tfvars.json", "vramless.tfplan", accountFile} {
		if err := os.Remove(filepath.Join(r.dir, name)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}

	exists, err := bucket.Exists(ctx)
	if err != nil {
		return err
	}
	say := sayer(u)
	if destroyed && !u.Pretty() {
		u.Linef("The AWS setup of stack %s is deleted.", r.name)
	}
	if purge && exists {
		step := u.Step(say("Deleting the weights bucket", "Deleting "+bucket.Name+"..."))
		if err := bucket.Empty(ctx); err != nil {
			step.Fail(say("The weights bucket could not be deleted", "The bucket could not be emptied."))
			return err
		}
		if err := bucket.Delete(ctx); err != nil {
			step.Fail(say("The weights bucket could not be deleted", "The bucket could not be deleted."))
			return err
		}
		step.Done(say("Weights bucket deleted", "The bucket "+bucket.Name+" is deleted, with the weights."))
		exists = false
	} else if !destroyed && r.stack.NoGPU() && !hasState {
		u.Donef("%s", say("API key deleted", "The API key is deleted from SSM."))
	} else if !destroyed {
		u.Notef("Nothing to delete: stack %s isn't set up in %s.", r.name, r.stack.Region)
	}
	// The state bucket goes with the last stack's state.
	if purge && store != nil {
		deleted, err := store.DeleteBucketIfUnused(ctx)
		if err != nil {
			return err
		}
		if deleted {
			u.Notef("The state bucket %s is deleted: no stack has a state in it.", store.Bucket.Name)
		}
	}
	if exists {
		u.Linef("")
		u.Notef("%s", sayer(u)("The weights bucket stays; S3 bills its storage · `vramless down --purge` deletes it",
			fmt.Sprintf("The bucket %s is kept, with the weights; S3 bills their storage. `vramless down --purge` deletes it.", bucket.Name)))
	}
	return nil
}

// destroy deletes what the stack's Terraform state holds, and says whether
// there was anything. An empty state is removed, so that the stack reads as
// not set up.
func destroy(ctx context.Context, u *ui.UI, env cloudEnv, r stackRef, store *stackstate.Store, bucket awsx.Bucket, purge bool) (bool, error) {
	say := sayer(u)
	remote := store.Remote()
	runner, err := env.terraform(ctx, r.home, r.name, &remote, u.Details())
	if err != nil {
		return false, err
	}
	resources, err := runner.Resources(ctx)
	if err != nil {
		return false, err
	}
	if len(resources) == 0 {
		return false, store.Remove(ctx)
	}
	var bucketResources []string
	for _, a := range resources {
		if strings.HasPrefix(a, "aws_s3_bucket") {
			bucketResources = append(bucketResources, a)
		}
	}
	switch {
	case len(bucketResources) == 0:
	case purge:
		// Terraform can't delete a bucket with objects in it.
		exists, err := bucket.Exists(ctx)
		if err != nil {
			return false, err
		}
		if exists {
			empty := u.Step(say("Emptying the weights bucket", "Emptying "+bucket.Name+"..."))
			if err := bucket.Empty(ctx); err != nil {
				empty.Fail(say("The weights bucket could not be emptied", "The bucket could not be emptied."))
				return false, err
			}
			empty.Done(say("Weights bucket emptied", ""))
		}
	default:
		// Out of the state, so that destroying leaves it alone.
		if err := runner.Forget(ctx, bucketResources); err != nil {
			return false, err
		}
	}
	step := u.Step(say("Deleting the AWS setup", "Deleting the AWS setup (terraform destroy); this takes a few minutes..."))
	step.Detail("a few minutes")
	if err := runner.Destroy(ctx); err != nil {
		step.Fail(say("The AWS setup could not be deleted", "The AWS setup could not be deleted."))
		return false, err
	}
	step.Done(say("AWS setup deleted", ""))
	return true, store.Remove(ctx)
}
