package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/momoElbn/vramless/bench/results"
	"github.com/momoElbn/vramless/internal/app"
	"github.com/momoElbn/vramless/internal/awsx"
	"github.com/momoElbn/vramless/internal/config"
	"github.com/momoElbn/vramless/internal/notify"
	"github.com/momoElbn/vramless/internal/private"
	"github.com/momoElbn/vramless/internal/tf"
	"github.com/momoElbn/vramless/internal/tools"
	"github.com/momoElbn/vramless/internal/version"
)

// newAppCmd opens the desktop app. run is a parameter so that the tests
// replace app.Run with a capture; nothing here starts a real window.
func newAppCmd(load catalogLoader, env cloudEnv) *cobra.Command {
	return appCmd(load, env, app.Run)
}

func appCmd(load catalogLoader, env cloudEnv, run func(context.Context, app.Options) error) *cobra.Command {
	var stack string
	var background bool
	var windowPipe bool
	cmd := &cobra.Command{
		Use:   "app",
		Short: "Open the desktop app",
		Long: `Opens the desktop app: a window of its own, with opencode and the stack's
GPU behind it. The window starts and stops the GPU; with --background, which
the Start menu, the Dock and the applications menu use, everything goes to
~/.vramless/app.log instead of a terminal.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if windowPipe {
				// The window runs already and talks to this command over the
				// pipe: there is no terminal to show anything in.
				background = true
			}
			if background {
				// A program started from the Dock or an applications menu has
				// none of what the person's shell sets: load it first.
				loadShellEnv(context.Background())
			}
			out, errOut := cmd.OutOrStdout(), cmd.ErrOrStderr()
			if background {
				// Started without a terminal: stdout, stderr and the log all
				// go to one owner-only file.
				hideConsole()
				logFile, err := appLogFile(env)
				if err != nil {
					err = cantStart(err)
					if win, werr := appWindow(env, windowPipe); werr == nil {
						win.Fail(err.Error()) // macOS and Linux
					}
					showError(err.Error()) // Windows
					return err
				}
				defer logFile.Close()
				cmd.SetOut(logFile)
				cmd.SetErr(logFile)
				slog.SetDefault(slog.New(slog.NewTextHandler(logFile, &slog.HandlerOptions{Level: slog.LevelWarn})))
				out, errOut = logFile, logFile
			}
			ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
			defer stop()
			// The window is made before the steps of runApp that can fail, so
			// that their error can reach the person through it.
			win, err := appWindow(env, windowPipe)
			if err != nil {
				return err
			}
			err = runApp(ctx, out, errOut, load, env, stack, run, win)
			if err != nil && background && !errors.Is(err, context.Canceled) {
				// The person who started it has no terminal to see it in.
				fmt.Fprintln(out, err)
				win.Fail(err.Error())  // macOS and Linux
				showError(err.Error()) // Windows
			}
			return err
		},
	}
	cmd.Flags().StringVar(&stack, "stack", "", "stack to open (default VRAMLESS_STACK, else dev)")
	cmd.Flags().BoolVar(&background, "background", false, "start without a terminal, as the Start menu does")
	_ = cmd.Flags().MarkHidden("background") // it exists: the line above made it
	cmd.Flags().BoolVar(&windowPipe, "window-pipe", false, "talk to the window that started the app")
	_ = cmd.Flags().MarkHidden("window-pipe")
	return cmd
}

// cantStart is what to tell a person whose app can't write its log: without this it
// would end with no word. An antivirus that stopped Vramless can keep its files shut
// until the computer starts again.
func cantStart(err error) error {
	if errors.Is(err, fs.ErrPermission) {
		return fmt.Errorf("Vramless can't start, because it may not write to one of its own files. If an antivirus stopped Vramless before, allow Vramless there and restart this computer.\n\n%w", err) //nolint:staticcheck,revive // ST1005: a dialog's text
	}
	return fmt.Errorf("Vramless can't start: %w", err) //nolint:staticcheck,revive // ST1005: as above
}

// appLogFile is where --background sends stdout, stderr and the log.
func appLogFile(env cloudEnv) (*os.File, error) {
	home, err := env.home()
	if err != nil {
		return nil, err
	}
	dir := filepath.Join(home, ".vramless")
	if err := private.MkdirAll(dir); err != nil {
		return nil, fmt.Errorf("make %s: %w", dir, err)
	}
	return os.OpenFile(filepath.Join(dir, "app.log"), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
}

func runApp(ctx context.Context, out, errOut io.Writer, load catalogLoader, env cloudEnv, flag string,
	run func(context.Context, app.Options) error, win *app.Window) error {
	return runServer(ctx, out, errOut, load, env, flag, run, win, nil)
}

// runServer runs the app behind win, or without a window for `vramless host`.
func runServer(ctx context.Context, out, errOut io.Writer, load catalogLoader, env cloudEnv, flag string,
	run func(context.Context, app.Options) error, win *app.Window, host *hostRun) error {
	env.isApp = true
	home, err := env.home()
	if err != nil {
		return fmt.Errorf("home directory: %w", err)
	}
	if exe, err := env.executable(); err == nil {
		if err := misplaced(exe); err != nil {
			return err
		}
		if strings.HasSuffix(exe, ".app"+bundleCLI) {
			if err := app.RemoveSpareBundle(home); err != nil {
				fmt.Fprintf(errOut, "The older Vramless in your own Applications folder is still there: %v\n", err)
			}
		}
	}
	dir := filepath.Join(home, ".vramless")
	if os.Getenv(envNoIMDS) == "" {
		// This is a person's computer, not an EC2 instance: without this, a
		// person without credentials waits for one's answer.
		_ = os.Setenv(envNoIMDS, "true")
	}
	profile := useProfile()
	if saved := app.SavedProfile(dir); saved != "" {
		profile(saved)
	}
	toolsDir := tools.Dir(home)
	if _, err := os.Stat(toolsDir); err == nil {
		_ = os.Setenv("PATH", os.Getenv("PATH")+string(os.PathListSeparator)+toolsDir) // gh, when the app installed it
	}
	app.AddPATH(tools.ClaudeDir(home)) // Claude Code, when the app installs it later
	app.AddPATH(tools.AntigravityDir(home))
	reload := make(chan struct{}, 1)
	changed := func() {
		// The first start makes the key opencode sends, a change of model another
		// model, and a sign-in lets the app read them.
		select {
		case reload <- struct{}{}:
		default: // it is about to look already
		}
	}
	gpu := newStackGPU(env, load, flag)
	gpu.coding = results.NewestCoding
	gpu.started = changed
	gpu.unused = func() bool { return app.NoGPU(dir) }
	release := version.Version
	ctx, cancel := context.WithCancel(ctx)
	var gateways sync.WaitGroup
	defer func() { // the window is closed, and the gateway goes with it
		cancel()
		gateways.Wait()
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		if err := gpu.closeGateway(ctx); err != nil {
			fmt.Fprintf(out, "The gateway didn't stop: %v\n", err)
		}
	}()
	life := ctx
	o := app.Options{
		Version:      version.Get().String(),
		Release:      release,
		FindOpencode: func(ctx context.Context) (app.Opencode, error) { return findOpencode(ctx, env, toolsDir) },
		Install:      app.InstallTool(toolsDir),
		Environ: func(ctx context.Context) []string {
			if gpu.unused() {
				gateways.Go(func() {
					if err := gpu.leaveGateway(life); err != nil && life.Err() == nil {
						fmt.Fprintf(out, "The gateway didn't stop: %v\n", err)
					}
				})
				return env.environ()
			}
			environ, note := gpuEnviron(ctx, env, load, gpu.which())
			if note != "" {
				fmt.Fprintln(out, note)
				return environ
			}
			gateways.Go(func() { // opencode needn't wait for it
				if err := gpu.keepGateway(life, false); err != nil && life.Err() == nil {
					fmt.Fprintf(out, "The gateway didn't start: %v\n", err)
				}
			})
			return environ
		},
		Reload:        reload,
		GPU:           gpu,
		Stack:         gpu,
		SignIn:        newSignIn(env.frontier.browser, profile, func(string) { changed() }),
		Command:       newCommandLink(env),
		Upgrade:       newUpgrade(env),
		OpenURL:       env.frontier.browser,
		Notify:        notify.New(env.goos, env.notifyRun).Notify,
		UseProfile:    profile,
		Dir:           dir,
		AtLogin:       atLogin(env, home, dir),
		StartsAtLogin: func(ctx context.Context) bool { return hostService(env, home).StartsAtLogin(ctx, "") },
		Logger:        slog.New(slog.NewTextHandler(errOut, &slog.HandlerOptions{Level: slog.LevelWarn})),
		Out:           out,
	}
	if host == nil {
		o.Open, o.PickFolder, o.Front = win.Open, win.PickFolder, win.Front
	} else {
		o.Headless, o.LetIn = true, host.letIn
		win, _ = appWindow(env, false) // for the tray icon; a server has no window program
	}
	if win != nil {
		o.Tray, o.OpenApp = win.Tray, openAppWindow(env)
	}
	return run(ctx, o)
}

// openAppWindow opens the app's window in a process of its own, as the Start menu and
// the Dock do.
func openAppWindow(env cloudEnv) func() error {
	return func() error {
		exe, err := env.executable()
		if err != nil {
			return fmt.Errorf("find the vramless binary: %w", err)
		}
		cmd := exec.Command(exe, "app", "--background") //nolint:noctx // it lives as long as its window
		cmd.Env = app.DesktopEnv(context.Background())
		hideChild(cmd)
		if err := cmd.Start(); err != nil {
			return fmt.Errorf("open the window: %w", err)
		}
		go func() { _ = cmd.Wait() }()
		return nil
	}
}

const envNoIMDS = "AWS_EC2_METADATA_DISABLED"

// gpuEnviron is env's environment with the stack's key and model for one
// opencode process, when the stack is deployed or has no GPU. opencode starts
// even without AWS: any failure leaves the plain environment, with a line
// saying why. The key never goes to Out.
func gpuEnviron(ctx context.Context, env cloudEnv, load catalogLoader, flag string) ([]string, string) {
	plain := env.environ()
	r, err := env.loadStack(flag)
	if err != nil {
		return plain, "" // no stack at all: nothing to open the GPU's model with
	}
	_, isUp, derr := tf.Deployed(r.dir)
	if derr != nil {
		isUp = false
	}
	if !isUp && !r.stack.NoGPU() {
		return plain, ""
	}
	warn := func(err error) ([]string, string) {
		if why := refused(err); why != "" {
			return plain, "The app opens without your GPU's model: " + why + ". Sign in from the card at the bottom left."
		}
		return plain, fmt.Sprintf("The app opens without your GPU's model: %v", err)
	}
	kctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	clients, err := env.awsClients(kctx, r.stack.Region)
	if err != nil {
		return warn(err)
	}
	key, err := awsx.ReadAPIKey(kctx, clients.SSM, r.name)
	if err != nil {
		return warn(err)
	}
	// opencode's names are <provider>/<model>, and the gateway's own names start
	// with vramless/ too, as in runUp.
	model, planModel := "", ""
	if r.stack.NoGPU() {
		model = "vramless/" + hybridServedName(r.stack.Fallback)
	} else {
		m, err := findModel(load, r.stack.Model)
		if err != nil {
			return warn(err)
		}
		model = "vramless/" + servedName(m)
		if r.stack.Hybrid != config.HybridOff {
			planModel = "vramless/" + hybridServedName(r.stack.Hybrid)
		}
	}
	environ, err := opencodeEnviron(plain, key, model, planModel)
	if err != nil {
		return environ, "warning: " + err.Error() // it holds the key; only the model isn't selected
	}
	return environ, ""
}
