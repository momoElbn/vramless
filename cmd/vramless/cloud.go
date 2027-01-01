package main

import (
	"context"
	"debug/elf"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/netip"
	"os"
	"os/exec"
	"os/signal"
	"os/user"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"

	"golang.org/x/term"

	"github.com/momoElbn/vramless/internal/awsx"
	"github.com/momoElbn/vramless/internal/config"
	"github.com/momoElbn/vramless/internal/notify"
	"github.com/momoElbn/vramless/internal/service"
	"github.com/momoElbn/vramless/internal/tf"
	"github.com/momoElbn/vramless/internal/ui"
	"github.com/momoElbn/vramless/internal/version"
)

// cloudEnv is what the commands that reach AWS, opencode and the service
// manager use; the real one in the binary, fakes in tests.
type cloudEnv struct {
	opencodeEnv

	goos       string
	uid        int
	user       string // the account the Windows task runs as, DOMAIN\name
	login      string // the person's login name, offered as their name on a team
	executable func() (string, error)
	environ    func() []string

	// aws builds the clients of a region.
	aws func(ctx context.Context, region string) (*awsx.Clients, error)
	// terraform installs Terraform if needed and opens the stack's directory,
	// with its state in the remote, or in the directory when there is none.
	terraform func(ctx context.Context, home, stack string, remote *tf.Remote, out io.Writer) (tf.Runner, error)
	// serviceRun runs launchctl, systemctl or schtasks.
	serviceRun service.RunFunc
	publicIP   func(ctx context.Context) (netip.Addr, error)
	// gatewayStack asks the gateway at baseURL which stack it serves.
	gatewayStack func(ctx context.Context, baseURL string) (string, error)
	// gatewayVersion asks the running gateway which build it is. It is
	// separate from gatewayStack because up only needs the stack's name.
	gatewayVersion func(ctx context.Context, baseURL string) (string, error)
	// launch runs a program attached to the terminal, with env as its whole
	// environment.
	launch func(ctx context.Context, path string, args, env []string, in io.Reader, out, errOut io.Writer) error
	// terminal reports whether the command can ask its user a question.
	terminal func(io.Reader) bool
	// screen describes the terminal out is; zero in tests, which read plain
	// text.
	screen func(out io.Writer) ui.Env
	// prompter asks the questions; the line prompter when nil.
	prompter func(in io.Reader, out io.Writer) ui.Prompter

	// frontier is what init's frontier questions reach: the browser,
	// OpenRouter, the person's own API.
	frontier frontierEnv

	// agentPort and timing are changed by tests; zero means the defaults.
	agentPort int
	timing    timing

	// isApp is the desktop app, which also works before there is a stack.
	isApp bool
	// notifyRun runs the platform's notification command; nil means
	// notify.Exec. Tests replace it to observe the notification.
	notifyRun notify.RunFunc
}

func realCloudEnv() cloudEnv {
	return cloudEnv{
		opencodeEnv: realOpencodeEnv(),
		goos:        runtime.GOOS,
		uid:         os.Getuid(),
		user:        windowsUser(runtime.GOOS),
		login:       loginName(),
		executable:  os.Executable,
		environ:     os.Environ,
		aws:         awsx.Load,
		terraform:   openTerraform,
		serviceRun:  service.Exec,
		publicIP: func(ctx context.Context) (netip.Addr, error) {
			return awsx.PublicIP(ctx, http.DefaultClient, awsx.CheckIPURL)
		},
		gatewayStack:   gatewayStack,
		gatewayVersion: gatewayVersion,
		launch:         launchAttached,
		terminal: func(r io.Reader) bool {
			f, ok := r.(*os.File)
			return ok && term.IsTerminal(int(f.Fd()))
		},
		screen: func(out io.Writer) ui.Env { return ui.Detect(out, os.Getenv) },
		prompter: func(in io.Reader, out io.Writer) ui.Prompter {
			return ui.NewPrompter(in, out, os.Getenv)
		},
		frontier: realFrontierEnv(runtime.GOOS, os.Getenv),
	}
}

// output returns the UI for out.
func (e cloudEnv) output(out io.Writer) *ui.UI {
	var env ui.Env
	if e.screen != nil {
		env = e.screen(out)
	}
	return ui.New(out, env)
}

// ask returns the prompter for a command's input and output.
func (e cloudEnv) ask(in io.Reader, out io.Writer) ui.Prompter {
	if e.prompter != nil {
		return e.prompter(in, out)
	}
	return ui.NewLinePrompter(in, out)
}

func openTerraform(ctx context.Context, home, stack string, remote *tf.Remote, out io.Writer) (tf.Runner, error) {
	bin, err := tf.Install(ctx, tf.BinDir(home), out)
	if err != nil {
		return nil, err
	}
	return tf.Open(ctx, tf.Options{Exec: bin, Dir: tf.StackDir(home, stack), Remote: remote})
}

// launchAttached runs the program until it exits. Ctrl-C belongs to it: this
// process catches the signal and ignores it meanwhile.
func launchAttached(ctx context.Context, path string, args, env []string, in io.Reader, out, errOut io.Writer) error {
	interrupts := make(chan os.Signal, 1)
	signal.Notify(interrupts, os.Interrupt)
	defer signal.Stop(interrupts)
	cmd := exec.CommandContext(context.WithoutCancel(ctx), path, args...)
	cmd.Env, cmd.Stdin, cmd.Stdout, cmd.Stderr = env, in, out, errOut
	return cmd.Run()
}

func (e cloudEnv) services(home string) service.Manager {
	return service.Manager{
		GOOS: e.goos, Home: home, ConfigHome: e.getenv("XDG_CONFIG_HOME"), UID: e.uid, User: e.user,
		WSL: e.getenv("WSL_DISTRO_NAME") != "", Run: e.serviceRun,
	}
}

// starter is the program that runs exe without a terminal window, next to it on
// Windows; empty when there is none.
func (e cloudEnv) starter(exe string) string {
	if e.goos != "windows" {
		return ""
	}
	path := filepath.Join(filepath.Dir(exe), "vramless-app.exe")
	if _, err := os.Stat(path); err != nil {
		return ""
	}
	return path
}

// stackRef is the stack a command works on.
type stackRef struct {
	name  string
	stack config.Stack // with VRAMLESS_REGION applied
	cfg   *config.Config
	path  string // the config file
	home  string
	dir   string // ~/.vramless/stacks/<name>
}

// stackName is --stack, else VRAMLESS_STACK, else "dev".
func (e cloudEnv) stackName(flag string) string {
	switch {
	case flag != "":
		return flag
	case e.getenv(config.EnvStack) != "":
		return e.getenv(config.EnvStack)
	}
	return config.DefaultStackName
}

// current applies VRAMLESS_REGION to the named stack.
func (e cloudEnv) current(cfg *config.Config, name string) (config.Stack, error) {
	_, s, err := cfg.Current(func(k string) string {
		if k == config.EnvStack {
			return name
		}
		return e.getenv(k)
	})
	return s, err
}

// loadStack reads the config and the stack --stack or VRAMLESS_STACK names.
// A stack that is deployed is looked for in the region it was deployed to,
// unless VRAMLESS_REGION says otherwise.
func (e cloudEnv) loadStack(flag string) (stackRef, error) {
	var r stackRef
	var err error
	if r.path, err = config.DefaultPath(); err != nil {
		return r, err
	}
	if r.cfg, err = config.Load(r.path); err != nil {
		return r, err
	}
	if r.home, err = e.home(); err != nil {
		return r, fmt.Errorf("find home directory: %w", err)
	}
	r.name = e.stackName(flag)
	if _, ok := r.cfg.Stacks[r.name]; !ok && e.isApp && flag == "" && e.getenv(config.EnvStack) == "" {
		// The person deleted their own GPU, and only a team's is left in the config.
		r.cfg.Stacks[r.name] = config.Defaults()
	}
	if r.stack, err = e.current(r.cfg, r.name); err != nil {
		return r, err
	}
	r.dir = tf.StackDir(r.home, r.name)
	deployed, _, err := tf.Deployed(r.dir)
	if err != nil {
		return r, err
	}
	if deployed.Region != "" && e.getenv(config.EnvRegion) == "" {
		r.stack.Region = deployed.Region
	}
	return r, nil
}

// awsClients opens the AWS clients. A profile or config that can't be read is
// a failure like any other: it names the next command.
func (e cloudEnv) awsClients(ctx context.Context, region string) (*awsx.Clients, error) {
	c, err := e.aws(ctx, region)
	if err != nil {
		return nil, fmt.Errorf("%w; AWS_PROFILE must name a profile of ~/.aws/config (`aws configure list-profiles` lists them), or run `aws configure sso` to make one", err)
	}
	return c, nil
}

// confirm asks a yes/no question before something billed or destructive.
// --yes answers it; without a terminal nothing is asked and the flag is named.
func (e cloudEnv) confirm(in io.Reader, out io.Writer, yes bool, question string) error {
	if yes {
		return nil
	}
	if !e.terminal(in) {
		return errors.New("this needs a confirmation and there is no terminal to ask on: pass --yes")
	}
	yes2, err := e.ask(in, out).Confirm(context.Background(), question, false)
	if err != nil {
		return err
	}
	if !yes2 {
		return errors.New("cancelled; nothing was changed")
	}
	return nil
}

var notInTag = regexp.MustCompile(`[^A-Za-z0-9._+-]+`)

// releaseVersion is this binary's version as it goes into the vramless:version
// tag and the agent's object key.
func releaseVersion() string {
	v := notInTag.ReplaceAllString(version.Get().Version, "-")
	if len(v) > 128 {
		v = v[:128]
	}
	return v
}

// envAgentBinary points at the agent to upload, for builds laid out otherwise.
const envAgentBinary = "VRAMLESS_AGENT_BINARY"

// agentBinary reads the linux/amd64 vramless-agent that goes with this binary:
// $VRAMLESS_AGENT_BINARY, else next to vramless (`make build` puts it in
// bin/linux-amd64/, and a release archive unpacks it there; Homebrew links
// vramless into its bin, so the link is followed first).
func (e cloudEnv) agentBinary() (data []byte, path string, err error) {
	var candidates []string
	if p := e.getenv(envAgentBinary); p != "" {
		candidates = []string{p}
	} else {
		exe, err := e.executable()
		if err != nil {
			return nil, "", fmt.Errorf("find the vramless binary: %w", err)
		}
		if real, err := filepath.EvalSymlinks(exe); err == nil {
			exe = real
		}
		dir := filepath.Dir(exe)
		candidates = []string{filepath.Join(dir, "linux-amd64", "vramless-agent"), filepath.Join(dir, "vramless-agent-linux-amd64")}
	}
	for _, path = range candidates {
		data, err = os.ReadFile(path)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, "", fmt.Errorf("read the agent: %w", err)
		}
		f, err := elf.Open(path)
		if err != nil || f.Machine != elf.EM_X86_64 {
			return nil, "", fmt.Errorf("%s is not a linux/amd64 binary; build it with `make agent`", path)
		}
		return data, path, f.Close()
	}
	return nil, "", fmt.Errorf("the agent binary is missing (looked for %s): build it with `make agent`, or set %s",
		strings.Join(candidates, " and "), envAgentBinary)
}

// getJSON decodes the answer of a GET into v.
func getJSON(ctx context.Context, url string, v any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("GET %s: HTTP %d", url, resp.StatusCode)
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(v)
}

// loginName is the person's login name, without a Windows domain; empty when
// the system doesn't say.
func loginName() string {
	u, err := user.Current()
	if err != nil {
		return ""
	}
	return u.Username[strings.LastIndex(u.Username, `\`)+1:]
}

// windowsUser is the account the gateway's Scheduled Task runs as, DOMAIN\name;
// empty elsewhere, where the service manager needs no name.
func windowsUser(goos string) string {
	if goos != "windows" {
		return ""
	}
	u, err := user.Current()
	if err != nil {
		return ""
	}
	return u.Username
}
