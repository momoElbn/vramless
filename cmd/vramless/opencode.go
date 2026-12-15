package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"time"

	"github.com/spf13/cobra"

	"github.com/momoElbn/vramless/internal/catalog"
	"github.com/momoElbn/vramless/internal/config"
	"github.com/momoElbn/vramless/internal/opencode"
)

// opencodeEnv is what `vramless opencode` reads from the machine; the real
// one in the binary, a fake in tests.
type opencodeEnv struct {
	getenv func(string) string
	home   func() (string, error)
	cwd    func() (string, error)
	now    func() time.Time
	look   func(string) (string, error) // exec.LookPath
	run    opencode.RunFunc
}

func realOpencodeEnv() opencodeEnv {
	return opencodeEnv{
		getenv: os.Getenv,
		home:   os.UserHomeDir,
		cwd:    os.Getwd,
		now:    time.Now,
		look:   exec.LookPath,
		run:    opencode.Exec,
	}
}

func newOpencodeCmd(load catalogLoader, env opencodeEnv) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "opencode",
		Short: "Connect opencode to the gateway",
		Args:  cobra.NoArgs,
	}
	cmd.AddCommand(newOpencodeConfigureCmd(load, env))
	return cmd
}

func newOpencodeConfigureCmd(load catalogLoader, env opencodeEnv) *cobra.Command {
	var project bool
	cmd := &cobra.Command{
		Use:   "configure",
		Short: "Add the Vramless provider to opencode's config",
		Long: `Add a "vramless" provider to opencode's config file, pointing at the gateway
of the current stack (VRAMLESS_STACK, "dev" by default) and listing its model,
with the model's token limits when the catalog has them.

The file is opencode's global config, $XDG_CONFIG_HOME/opencode/opencode.json
(~/.config/opencode/opencode.json by default), or with --project the
opencode.json in the current directory. An existing file is copied to
<file>.vramless-backup-<time> first; other settings are kept. Running the
command again changes nothing. A .jsonc file with comments is left alone,
because rewriting it would drop them: the block is printed for you to add.

The file holds a reference to the key, {env:VRAMLESS_API_KEY}, never the key.
opencode reads the variable in its background service, which keeps the
environment it was started with. In a shell where VRAMLESS_API_KEY is exported,
run "opencode --standalone", or first run "opencode service restart".

Needs opencode ` + fmt.Sprint(opencode.SupportedMajor) + `.x. With another version the command stops and prints the block.
"vramless up" does this itself; the command is for using the gateway without AWS.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			path, err := config.DefaultPath()
			if err != nil {
				return err
			}
			cfg, err := config.Load(path)
			if err != nil {
				return err
			}
			stackName, stack, err := cfg.Current(env.getenv)
			if err != nil {
				return err
			}
			model, err := findModel(load, stack.Model)
			if err != nil {
				return fmt.Errorf("stack %q: %w", stackName, err)
			}
			out := cmd.OutOrStdout()
			if err := configureOpencode(cmd.Context(), env, stack, model, project, out, cmd.ErrOrStderr()); err != nil {
				return err
			}
			if env.getenv(envAPIKey) == "" {
				fmt.Fprintf(out, "Note:    %s is not set in this shell; opencode needs it, and so does \"vramless serve --backend-url\".\n", envAPIKey)
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&project, "project", false, "write the opencode.json in the current directory instead of opencode's global config")
	return cmd
}

// gatewayBaseURL turns a listen address such as 127.0.0.1:4141 into the
// gateway's OpenAI base URL. A wildcard address (":4141", "0.0.0.0:4141")
// becomes 127.0.0.1, since opencode runs on the same machine.
func gatewayBaseURL(listen string) string {
	host, port, err := net.SplitHostPort(listen)
	if err != nil {
		return "http://" + listen + "/v1"
	}
	if ip := net.ParseIP(host); host == "" || (ip != nil && ip.IsUnspecified()) {
		host = "127.0.0.1"
	}
	return "http://" + net.JoinHostPort(host, port) + "/v1"
}

// configureOpencode merges the provider block of the stack's gateway and model
// into opencode's global config, or the project's.
func configureOpencode(ctx context.Context, env opencodeEnv, stack config.Stack, model catalog.Model, project bool, out, errOut io.Writer) error {
	p := opencode.Provider{
		BaseURL:     gatewayBaseURL(stack.Gateway.Listen),
		Model:       servedName(model),
		DisplayName: model.ID + " (Vramless)",
		Context:     model.Context,
		Output:      model.MaxOutput,
	}

	v, err := opencode.DetectVersion(ctx, env.look, env.run)
	switch {
	case errors.Is(err, opencode.ErrNotInstalled):
		fmt.Fprintf(errOut, "warning: opencode is not on PATH, so its version, and with it the config schema, was not checked (Vramless writes the schema of opencode %d.x)\n", opencode.SupportedMajor)
	case err != nil:
		return fmt.Errorf("find the opencode version: %w", err)
	default:
		if err := v.Check(); err != nil {
			return fmt.Errorf("%w; add this to opencode's config yourself if it still accepts it:\n%s", err, p.JSON())
		}
	}

	var target string
	if project {
		cwd, err := env.cwd()
		if err != nil {
			return fmt.Errorf("find the current directory: %w", err)
		}
		target = opencode.ProjectPath(cwd)
	} else {
		home, err := env.home()
		if err != nil {
			return fmt.Errorf("find home directory: %w", err)
		}
		target = opencode.GlobalPath(env.getenv, home)
	}

	res, err := opencode.Apply(target, p, env.now())
	switch {
	case errors.Is(err, opencode.ErrHasComments):
		return fmt.Errorf("%w; add this to it yourself:\n%s", err, p.JSON())
	case err != nil:
		return err
	}

	switch {
	case res.Created:
		fmt.Fprintf(out, "Created %s\n", res.Path)
	case res.Changed:
		fmt.Fprintf(out, "Updated %s\nBackup:  %s\n", res.Path, res.Backup)
	default:
		fmt.Fprintf(out, "%s already has the vramless provider; nothing to do.\n", res.Path)
	}
	fmt.Fprintf(out, "Model:   vramless/%s (%s)\nGateway: %s\n", p.Model, p.DisplayName, p.BaseURL)
	return nil
}
