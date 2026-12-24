package main

import (
	"context"
	"errors"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/momoElbn/vramless/internal/awsx"
	"github.com/momoElbn/vramless/internal/config"
	"github.com/momoElbn/vramless/internal/opencode"
	"github.com/momoElbn/vramless/internal/private"
	"github.com/momoElbn/vramless/internal/service"
	"github.com/momoElbn/vramless/internal/ui"
	"github.com/momoElbn/vramless/internal/version"
)

// frontierServed is the name the gateway serves a frontier-only stack's model
// under, and opencode asks for: vramless/<fallback>, as in hybrid mode.
func frontierServed(d deployment) string { return hybridServedName(d.stack.Fallback) }

// frontierOpencodeModel is the model's block in opencode's config: its limits
// from the catalog, or from the person's API.
func frontierOpencodeModel(d deployment) opencode.Provider {
	p := opencode.Provider{
		BaseURL:     gatewayBaseURL(d.stack.Gateway.Listen),
		Model:       frontierServed(d),
		DisplayName: d.frontier.Name + " via " + d.via + " (Vramless)",
		Context:     d.frontier.Context,
		Output:      d.frontier.MaxOutput,
	}
	if a, ok := d.cfg.APIs[d.stack.Fallback]; ok {
		p.Context, p.Output = a.Context, a.MaxOutput
	}
	return p
}

// runUpFrontierOnly is `up` for a stack with no GPU (Phase 10D): it checks the
// account and the frontier provider, makes the API key, connects opencode and
// starts the gateway. No instance, bucket, network or Terraform: nothing is
// created that bills while nobody is asking, so it asks nothing first.
func runUpFrontierOnly(ctx context.Context, cmd *cobra.Command, env cloudEnv, o upOptions, d deployment, u *ui.UI, guided bool) error {
	in, out, errOut := cmd.InOrStdin(), cmd.OutOrStdout(), cmd.ErrOrStderr()
	say := sayer(u)
	if u.Pretty() && !guided {
		u.Headline(version.Get().Short())
		u.Cards(upCards(d)...)
		u.Linef("")
	}
	u.Detailf("Stack %s in %s, frontier model %s, no GPU\n", d.name, d.stack.Region, d.stack.Fallback)

	services := env.services(d.home)
	var opencodePath string
	var err error
	if !o.dryRun {
		if !services.Supported() {
			return service.ErrUnsupported
		}
		if !o.noCode {
			if opencodePath, err = checkOpencode(ctx, env.opencodeEnv); err != nil {
				return err
			}
		}
	}
	clients, err := env.awsClients(ctx, d.stack.Region)
	if err != nil {
		return err
	}
	check := u.Step(say("Checking your account", "Checking the account:"))
	account, cred := awsx.Credentials(ctx, clients, !o.dryRun)
	if err := reportAccount(u, check, []awsx.Check{cred}); err != nil {
		return err
	}
	if o.teamUpdate {
		return errors.New("--team-update changes a team's GPU, and this stack has none")
	}
	// A frontier-only stack needs no S3, so not being able to look isn't a
	// reason to stop.
	if rec, err := recordedVars(ctx, clients, account, d.stack.Region, d.name); err != nil {
		u.Detailf("whether the stack is a team's could not be looked for: %v", err)
	} else if rec != nil && rec.Team {
		return notYoursAlone(d.name)
	}
	frontierCheck(ctx, u, clients, d)

	// A GPU left from before: on, it bills, so up says so and stops.
	switch g, err := awsx.DescribeGroup(ctx, clients.ASG, awsx.GroupName(d.name)); {
	case err == nil && len(g.Live()) > 0:
		return fmt.Errorf("stack %s still has a GPU instance running: run `vramless down` first, then `vramless up --gpu off` again", d.name)
	case err == nil:
		u.Detailf("The stack's GPU setup is still in AWS, off. `vramless down --remove` deletes it.")
	case !errors.Is(err, awsx.ErrNotFound):
		return err
	}

	u.Notef("%s", say("No GPU: nothing runs or bills while you're idle. Requests are billed per token.",
		"There is no GPU: nothing is running or billed while you're idle. Requests are billed per token by "+d.via+"."))
	if o.dryRun {
		fmt.Fprintln(out, "\nSteps:\n  1. make the API key in SSM, if it has none\n  2. add the vramless provider to opencode's config\n  3. install and start the gateway")
		if !o.noCode {
			fmt.Fprintln(out, "  4. open opencode")
		}
		u.Notef("\nDry run: nothing was created, started or changed in AWS.")
		return nil
	}

	if d.configChanged {
		if err := config.Save(d.path, d.cfg); err != nil {
			return err
		}
		u.Detailf("Saved %s", d.path)
	}
	if err := private.MkdirAll(d.dir); err != nil {
		return err
	}
	key, created, err := awsx.EnsureAPIKey(ctx, clients.SSM, d.name, releaseVersion())
	if err != nil {
		return err
	}
	if created {
		u.Detailf("Made an API key, stored in SSM as %s", awsx.APIKeyParam(d.name))
	}

	connect := u.Step(say("Connecting opencode", "\nConnecting opencode..."))
	if _, err := applyProvider(ctx, env.opencodeEnv, frontierOpencodeModel(d), false, u.Details(), errOut); err != nil {
		if !o.noCode {
			return err
		}
		connect.Hide()
		u.Alertf("opencode's config was not changed: %v", err)
	} else {
		connect.Done(say("opencode connected", ""))
	}
	if err := startGateway(ctx, u, env, services, d); err != nil {
		return err
	}

	if o.noCode {
		printClientSetup(u, d)
		return nil
	}
	u.Linef("")
	u.Notef("%s", say("Opening opencode…", "Opening opencode..."))
	environ, err := opencodeEnviron(env.environ(), key, "vramless/"+frontierServed(d), "")
	if err != nil {
		fmt.Fprintf(errOut, "warning: %v\n", err)
	}
	if err := env.launch(ctx, opencodePath, []string{"--standalone"}, environ, in, out, errOut); err != nil {
		return fmt.Errorf("opencode: %w", err)
	}
	u.Linef("")
	u.Notef("%s", say("No GPU to turn off · `vramless down` stops the gateway", "There is no GPU; `vramless down` stops the gateway."))
	return nil
}

// configureFrontierOnly is `vramless opencode` for a stack with no GPU: the
// block lists the stack's frontier model alone.
func configureFrontierOnly(cmd *cobra.Command, env opencodeEnv, load catalogLoader, cfg *config.Config, name string, stack config.Stack, project bool) error {
	cat, err := load()
	if err != nil {
		return err
	}
	d := deployment{stack: stack, catalog: cat, cfg: cfg, frontierOnly: true}
	d.frontier, d.route, d.backups, d.via, err = resolveFallback(cat, cfg, stack)
	if err != nil {
		return fmt.Errorf("stack %q: %w", name, err)
	}
	out := cmd.OutOrStdout()
	if _, err := applyProvider(cmd.Context(), env, frontierOpencodeModel(d), project, out, cmd.ErrOrStderr()); err != nil {
		return err
	}
	if env.getenv(envAPIKey) == "" {
		fmt.Fprintf(out, "Note:    %s is not set in this shell; opencode needs it.\n", envAPIKey)
	}
	return nil
}
