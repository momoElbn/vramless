package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/momoElbn/vramless/internal/app"
	"github.com/momoElbn/vramless/internal/remote"
	"github.com/momoElbn/vramless/internal/service"
	"github.com/momoElbn/vramless/internal/telemetry"
)

func newHostCmd(load catalogLoader, env cloudEnv) *cobra.Command {
	return hostCmd(load, env, app.Run)
}

// hostCmd is the desktop app without its window (Phase 11H).
func hostCmd(load catalogLoader, env cloudEnv, run func(context.Context, app.Options) error) *cobra.Command {
	var install, uninstall, code bool
	var logFile, stack string
	cmd := &cobra.Command{
		Use:   "host",
		Short: "Let your other computers use this one",
		Long: `Runs what "vramless app" runs, without a window: another computer's Vramless
then works with this one's projects, agents, terminal and models. It listens on
this computer's private addresses only, and a computer has to be paired first.

Whoever has a paired computer can run any command on this one, as with SSH.

--install keeps it running from sign-in to sign-out, and --uninstall ends that:
the same as the two switches in the app's settings. --code prints a code for another
computer, good once and for ten minutes.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
			defer stop()
			out := cmd.OutOrStdout()
			home, err := env.home()
			if err != nil {
				return fmt.Errorf("home directory: %w", err)
			}
			dir := filepath.Join(home, ".vramless")
			switch {
			case install && (uninstall || code), uninstall && code:
				return errors.New("choose one of --install, --uninstall and --code")
			case install:
				return installHost(ctx, out, env, home, dir)
			case uninstall:
				if err := remote.NewShelf(dir).Change(func(b *remote.Book) { b.On = false }); err != nil {
					return err
				}
				if err := hostService(env, home).Remove(ctx, ""); err != nil {
					return err
				}
				_, err := fmt.Fprintln(out, "Your other computers can't use this one any more. They stay paired.")
				return err
			case code:
				there, ok := app.FindRunning(ctx, dir)
				if !ok {
					return errors.New("this computer lets no others in: run `vramless host --install` first")
				}
				return printCode(ctx, out, there)
			}
			o := hostRun{letIn: logFile == ""}
			if o.letIn {
				go sayHow(ctx, out, dir)
			}
			if logFile != "" { // the service: no terminal, and none of the shell's variables
				f, err := openLogFile(logFile)
				if err != nil {
					return err
				}
				defer f.Close()
				cmd.SetOut(f)
				cmd.SetErr(f)
				slog.SetDefault(telemetry.NewLogger(f, slog.LevelWarn))
				hideConsole()
				loadShellEnv(ctx)
				out = f
			}
			err = runServer(ctx, out, cmd.ErrOrStderr(), load, env, stack, run, nil, &o)
			if errors.Is(err, context.Canceled) {
				return nil
			}
			return err
		},
	}
	cmd.Flags().BoolVar(&install, "install", false, "run it from sign-in to sign-out")
	cmd.Flags().BoolVar(&uninstall, "uninstall", false, "stop it, and don't start it any more")
	cmd.Flags().BoolVar(&code, "code", false, "print a code for another computer")
	cmd.Flags().StringVar(&stack, "stack", "", "stack to use (default VRAMLESS_STACK, else dev)")
	cmd.Flags().StringVar(&logFile, "log-file", "", "write the output to this file, as the service does")
	_ = cmd.Flags().MarkHidden("log-file")
	return cmd
}

// hostRun is what differs from the app with a window.
type hostRun struct {
	letIn bool // this run is the person's own, not the service's
}

func hostService(env cloudEnv, home string) service.Manager {
	m := env.services(home)
	m.Host = true
	return m
}

func hostSpec(env cloudEnv, dir string) (service.Spec, error) {
	exe, err := env.executable()
	if err != nil {
		return service.Spec{}, fmt.Errorf("find the vramless binary: %w", err)
	}
	return service.Spec{Executable: exe, Starter: env.starter(exe), LogPath: filepath.Join(dir, "host.log")}, nil
}

// atLogin is the settings' second switch: `vramless host` runs at each sign-in, or no
// longer. The server that calls it goes on: a second one ends at once.
func atLogin(env cloudEnv, home, dir string) func(context.Context, bool) error {
	return func(ctx context.Context, on bool) error {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
		defer cancel()
		m := hostService(env, home)
		if !on {
			return m.Forget(ctx, "")
		}
		spec, err := hostSpec(env, dir)
		if err != nil {
			return err
		}
		return m.Install(ctx, spec)
	}
}

func installHost(ctx context.Context, out io.Writer, env cloudEnv, home, dir string) error {
	if err := remote.NewShelf(dir).Change(func(b *remote.Book) { b.On = true }); err != nil {
		return err
	}
	there, ok := app.FindRunning(ctx, dir)
	if m := hostService(env, home); !ok || !m.Installed("") {
		spec, err := hostSpec(env, dir)
		if err != nil {
			return err
		}
		if err := m.Install(ctx, spec); err != nil {
			return fmt.Errorf("install it: %w", err)
		}
	}
	for range 100 { // its first start can take a moment
		if ok || ctx.Err() != nil {
			break
		}
		time.Sleep(200 * time.Millisecond)
		there, ok = app.FindRunning(ctx, dir)
	}
	if !ok {
		return fmt.Errorf("it is installed, but it didn't start: see %s", filepath.Join(dir, "host.log"))
	}
	fmt.Fprintln(out, "Your other computers can use this one from now on, also after a restart.")
	return printCode(ctx, out, there)
}

// sayHow prints the first code once the server of this process is there.
func sayHow(ctx context.Context, out io.Writer, dir string) {
	for ctx.Err() == nil {
		if there, ok := app.FindRunning(ctx, dir); ok {
			if there.PID != os.Getpid() {
				return // another one runs, and Run says so
			}
			if err := printCode(ctx, out, there); err != nil && ctx.Err() == nil {
				fmt.Fprintln(out, err)
			}
			return
		}
		select {
		case <-ctx.Done():
		case <-time.After(100 * time.Millisecond):
		}
	}
}

func printCode(ctx context.Context, out io.Writer, there *app.Running) error {
	v, err := there.Code(ctx)
	for range 20 {
		if err != nil || len(v.Addresses) > 0 || v.Problem != "" {
			break
		}
		time.Sleep(100 * time.Millisecond) // it is about to look at the network
		v, err = there.Code(ctx)
	}
	if err != nil {
		return err
	}
	if len(v.Addresses) == 0 {
		return fmt.Errorf("other computers can't reach this one: %s", v.Problem)
	}
	var at []string
	for _, w := range remote.WaysOf(v.Addresses) {
		if w.Anywhere {
			at = append(at, w.Address+"  anywhere, with Tailscale on both")
		} else {
			at = append(at, w.Address+"  at home")
		}
	}
	_, err = fmt.Fprintf(out, `
On the other computer, in Vramless: Settings, "Use another computer".

  Address  %s
  Code     %s

The code works once, for ten minutes. "vramless host --code" prints another.
`, strings.Join(at, "\n           "), v.Code)
	return err
}
