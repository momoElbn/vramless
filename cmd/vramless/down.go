package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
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
	"github.com/momoElbn/vramless/internal/tf"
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
	r, err := env.loadStack(o.stack)
	if err != nil {
		return err
	}
	if o.remove {
		question := fmt.Sprintf("Delete the AWS setup of stack %s in %s (network, instance group, role, logs and API key)? The weights bucket is kept.", r.name, r.stack.Region)
		if o.purge {
			question = fmt.Sprintf("Delete the AWS setup of stack %s in %s AND the weights bucket with every model in it?", r.name, r.stack.Region)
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
		fmt.Fprintln(out, "The gateway is stopped.")
	}

	clients, err := env.awsClients(ctx, r.stack.Region)
	if err != nil {
		return err
	}
	account, err := awsx.Account(ctx, clients.STS)
	if err != nil {
		return fmt.Errorf("%w; sign in with `aws sso login`, or `aws configure`. The GPU turns itself off after idle_timeout meanwhile", err)
	}

	group := awsx.GroupName(r.name)
	_, err = awsx.DescribeGroup(ctx, clients.ASG, group)
	deployed := err == nil
	switch {
	case deployed:
		if err := awsx.SetDesired(ctx, clients.ASG, group, 0); err != nil {
			return err
		}
		fmt.Fprintln(out, "The instance is off, or shutting down.")
		if err := endUptime(ctx, r.name, env.now()); err != nil {
			fmt.Fprintf(cmd.ErrOrStderr(), "warning: the usage database was not updated: %v\n", err)
		}
	case errors.Is(err, awsx.ErrNotFound):
		if !o.remove {
			fmt.Fprintf(out, "Nothing is deployed for stack %s in %s.\n", r.name, r.stack.Region)
			return nil
		}
	default:
		return err
	}
	if !o.remove {
		fmt.Fprintln(out, "Nothing was deleted: `vramless up` starts it again, and `vramless down --remove` deletes the setup.")
		return nil
	}
	return remove(ctx, out, env, clients, r, account, deployed, o.purge)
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

func remove(ctx context.Context, out io.Writer, env cloudEnv, clients *awsx.Clients, r stackRef, account string, deployed, purge bool) error {
	bucket := awsx.Bucket{S3: clients.S3, Name: awsx.BucketName(account, r.stack.Region), Account: account}
	// Decided before anything is destroyed: the bucket is shared.
	if purge {
		others, err := otherStacks(ctx, clients.ASG, r.name)
		if err != nil {
			return err
		}
		if len(others) > 0 {
			fmt.Fprintf(out, "Keeping the bucket %s: stack %s uses it too. Purge it from the last stack.\n", bucket.Name, strings.Join(others, ", "))
			purge = false
		}
	}

	if err := checkSameTarget(deployment{stackRef: r}, account); err != nil {
		return err
	}
	_, hasState, err := tf.Deployed(r.dir)
	if err != nil {
		return err
	}
	switch {
	case hasState:
		if err := destroy(ctx, out, env, r, bucket, purge); err != nil {
			return fmt.Errorf("%w (Terraform's output is in %s; run the command again)", err, tf.LogPath(r.dir))
		}
	case deployed:
		return fmt.Errorf("stack %q exists in AWS, but its Terraform state isn't on this machine: run this on the one that ran `vramless up`", r.name)
	}
	if err := awsx.DeleteParameter(ctx, clients.SSM, awsx.APIKeyParam(r.name)); err != nil {
		return err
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
	if purge && exists {
		if err := bucket.Empty(ctx); err != nil {
			return err
		}
		if err := bucket.Delete(ctx); err != nil {
			return err
		}
		exists = false
	}
	fmt.Fprintf(out, "The AWS setup of stack %s is deleted.\n", r.name)
	if exists {
		fmt.Fprintf(out, "The bucket %s is kept, with the weights; S3 bills their storage. `vramless down --purge` deletes it.\n", bucket.Name)
	}
	return nil
}

func destroy(ctx context.Context, out io.Writer, env cloudEnv, r stackRef, bucket awsx.Bucket, purge bool) error {
	runner, err := env.terraform(ctx, r.home, r.name, out)
	if err != nil {
		return err
	}
	resources, err := runner.Resources(ctx)
	if err != nil {
		return err
	}
	if len(resources) == 0 {
		return nil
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
			return err
		}
		if exists {
			fmt.Fprintf(out, "Emptying %s...\n", bucket.Name)
			if err := bucket.Empty(ctx); err != nil {
				return err
			}
		}
	default:
		// Out of the state, so that destroying leaves it alone.
		if err := runner.Forget(ctx, bucketResources); err != nil {
			return err
		}
	}
	done := env.output(out).Spin("Deleting the AWS setup (terraform destroy); this takes a few minutes...")
	if err := runner.Destroy(ctx); err != nil {
		done("The AWS setup could not be deleted.")
		return err
	}
	done("")
	return nil
}
