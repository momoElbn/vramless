package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/momoElbn/vramless/internal/app"
	"github.com/momoElbn/vramless/internal/awsx"
)

// fakeProc is a process the tests control: Wait returns what release gives
// it, and Kill releases it with a kill error.
type fakeProc struct {
	mu      sync.Mutex
	killed  bool
	release chan error
	done    chan struct{}
}

func newFakeProc() *fakeProc {
	return &fakeProc{release: make(chan error, 1), done: make(chan struct{})}
}

func (p *fakeProc) Wait() error {
	err := <-p.release
	close(p.done)
	return err
}

func (p *fakeProc) Kill() error {
	p.mu.Lock()
	p.killed = true
	p.mu.Unlock()
	select {
	case p.release <- errors.New("killed"):
	default:
	}
	return nil
}

func (p *fakeProc) wasKilled() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.killed
}

// finished says whether Wait has returned, so the goroutine has closed the
// log and Windows can delete the temporary directory.
func (p *fakeProc) finished() bool {
	select {
	case <-p.done:
		return true
	default:
		return false
	}
}

// fakeStart records every start and hands out a fakeProc for each.
type fakeStart struct {
	mu    sync.Mutex
	calls [][]string
	procs []*fakeProc
	// write is what the child "printed" to the log when it started.
	write string
}

func (f *fakeStart) start(args []string, out *os.File) (process, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	p := newFakeProc()
	f.calls = append(f.calls, args)
	f.procs = append(f.procs, p)
	if f.write != "" {
		_, _ = out.WriteString(f.write)
	}
	return p, nil
}

func (f *fakeStart) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

func (f *fakeStart) args(i int) []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls[i]
}

func (f *fakeStart) proc(i int) *fakeProc {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.procs[i]
}

// newTestGPU is newStackGPU with the log in the harness's home and a fake
// start: tests never run a real process.
func newTestGPU(t *testing.T, h *harness) (*stackGPU, *fakeStart) {
	t.Helper()
	g := newStackGPU(h.env, h.load, "")
	g.log = filepath.Join(h.home, ".vramless", "app-gpu.log")
	fs := &fakeStart{}
	g.start = fs.start
	return g, fs
}

// waitGPU waits until cond holds, for the goroutines the GPU starts.
func waitGPU(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

func TestAppGPUNotDeployed(t *testing.T) {
	h := newHarness(t)
	var awsCalls int
	h.env.aws = func(context.Context, string) (*awsx.Clients, error) {
		awsCalls++
		return nil, errors.New("no AWS in this test")
	}
	g, fs := newTestGPU(t, h)
	st := g.Status(context.Background())
	if st.State != "not_deployed" || st.SignIn || st.NoGateway {
		t.Errorf("status = %+v, want not_deployed with a gateway: the setup screen does it", st)
	}
	g.env.gatewayStack = func(context.Context, string) (string, error) { return "", errors.New("connection refused") }
	if st := g.Status(context.Background()); st.State != "not_deployed" || !st.NoGateway {
		t.Errorf("status = %+v, want no gateway: nothing answers until Start", st)
	}
	if awsCalls != 0 {
		t.Errorf("status called AWS %d times for a stack that isn't deployed", awsCalls)
	}
	err := g.Start(context.Background())
	if err == nil || !strings.Contains(err.Error(), "isn't set up yet") {
		t.Errorf("start error = %v, want the isn't-set-up message", err)
	}
	if fs.count() != 0 {
		t.Error("start ran a process for a stack that isn't deployed")
	}
}

func TestAppGPUOffAndReady(t *testing.T) {
	h := newHarness(t)
	g, _ := newTestGPU(t, h)
	ctx := context.Background()

	h.mustUp("--model", "dev-tiny", "--yes", "--no-code")
	st := g.Status(ctx)
	if st.State != "ready" {
		t.Fatalf("state = %q, want ready", st.State)
	}
	if st.IdleLeft == nil || *st.IdleLeft < 0 {
		t.Errorf("IdleLeft = %v, want seconds", st.IdleLeft)
	}
	if st.IdleFull <= 0 {
		t.Errorf("IdleFull = %d, want the timeout in seconds", st.IdleFull)
	}
	if st.Model != "dev-tiny" {
		t.Errorf("Model = %q, want dev-tiny", st.Model)
	}
	if !strings.HasSuffix(st.Place, " in "+city(testRegion)) {
		t.Errorf("Place = %q, want a tier in %s", st.Place, city(testRegion))
	}
	seen := len(h.agentSeen)
	if err := g.Keep(ctx); err != nil || len(h.agentSeen) != seen+1 {
		t.Errorf("Keep() = %v, and the agent saw %d requests, want 1", err, len(h.agentSeen)-seen)
	}

	h.mustDown()
	if err := g.Keep(ctx); err == nil {
		t.Error("Keep() on a GPU that is off worked")
	}
	st = g.Status(ctx)
	if st.State != "off" {
		t.Errorf("state = %q after down, want off", st.State)
	}
	if st.IdleLeft != nil {
		t.Errorf("IdleLeft = %v when off, want none", *st.IdleLeft)
	}
}

func TestAppGPUUnknownOnAWSFailure(t *testing.T) {
	h := newHarness(t)
	g, _ := newTestGPU(t, h)
	h.mustUp("--model", "dev-tiny", "--yes", "--no-code")
	h.cloud.Errors["DescribeAutoScalingGroups"] = errors.New("AWS had a bad moment")
	st := g.Status(context.Background())
	if st.State != "unknown" {
		t.Errorf("state = %q, want unknown", st.State)
	}
	if !strings.Contains(st.Problem, "AWS had a bad moment") {
		t.Errorf("Problem = %q, want the AWS error's text", st.Problem)
	}
	if st.SignIn {
		t.Error("it asks to sign in, though the credentials work")
	}
	// Signed out: the window offers to sign in, in its own words.
	h.cloud.Errors["GetCallerIdentity"] = errors.New("the SSO session has expired")
	h.cloud.Errors["DescribeAutoScalingGroups"] = errors.New("the SSO session has expired")
	if st = g.Status(context.Background()); !st.SignIn || strings.Contains(st.Problem, "SSO") {
		t.Errorf("signed out: %+v", st)
	}
}

func TestAppGPUStartRunsUpAndWait(t *testing.T) {
	h := newHarness(t)
	g, fs := newTestGPU(t, h)
	h.mustUp("--model", "dev-tiny", "--yes", "--no-code")
	h.mustDown()
	ctx := context.Background()

	if err := g.Start(ctx); err != nil {
		t.Fatalf("start: %v", err)
	}
	// Let the start goroutine finish before the test ends, so the log file
	// is closed and the temporary directory can be removed.
	defer func() {
		fs.proc(0).release <- nil
		waitGPU(t, "the start to finish", func() bool { return fs.proc(0).finished() })
	}()
	want := []string{"up", "--stack", "dev", "--yes", "--no-code", "--on-capacity", "wait", "--keep-gateway"}
	if got := fs.args(0); !slices.Equal(got, want) {
		t.Errorf("start args = %q, want %q", got, want)
	}
	st := g.Status(ctx)
	if st.State != "starting" {
		t.Errorf("state = %q while our start runs, want starting", st.State)
	}
	// The second start is refused: status says starting, and the mutex
	// would catch the race.
	if err := g.Start(ctx); err == nil {
		t.Error("second start was not refused")
	}
	if fs.count() != 1 {
		t.Errorf("start ran %d processes, want 1", fs.count())
	}
}

func TestAppGPUFailedStartShowsItsLastLine(t *testing.T) {
	h := newHarness(t)
	g, fs := newTestGPU(t, h)
	fs.write = "up: applying\nThere is no Spot capacity available.\n"
	h.mustUp("--model", "dev-tiny", "--yes", "--no-code")
	h.mustDown()
	ctx := context.Background()

	if err := g.Start(ctx); err != nil {
		t.Fatalf("start: %v", err)
	}
	fs.proc(0).release <- errors.New("exit status 1")
	waitGPU(t, "the failure", func() bool {
		st := g.Status(ctx)
		if st.State != "off" {
			return false
		}
		t.Logf("problem: %q", st.Problem)
		return st.Problem == "There is no Spot capacity available."
	})
}

// "1 check(s) failed" alone tells nobody what to do.
func TestAppGPUFailedStartShowsTheFailedCheck(t *testing.T) {
	h := newHarness(t)
	g, fs := newTestGPU(t, h)
	fs.write = "Checking the account:\n  ok    AWS credentials: account ********1234\n  FAIL  instance types: us-east-1 has none of them\n        Fix: use another region\nvramless: 1 check(s) failed; fix them and run `vramless up` again\n"
	h.mustUp("--model", "dev-tiny", "--yes", "--no-code")
	h.mustDown()
	if err := g.Start(t.Context()); err != nil {
		t.Fatalf("start: %v", err)
	}
	fs.proc(0).release <- errors.New("exit status 1")
	waitGPU(t, "the failed check", func() bool {
		return g.Status(t.Context()).Problem == "instance types: us-east-1 has none of them: use another region"
	})
}

func TestAppGPUStopKillsStartAndRunsDown(t *testing.T) {
	h := newHarness(t)
	g, fs := newTestGPU(t, h)
	h.mustUp("--model", "dev-tiny", "--yes", "--no-code")
	h.mustDown()
	ctx := context.Background()

	if err := g.Start(ctx); err != nil {
		t.Fatalf("start: %v", err)
	}
	stopped := make(chan error, 1)
	go func() { stopped <- g.Stop(ctx) }()
	waitGPU(t, "the down to start", func() bool { return fs.count() == 2 })
	if got := fs.args(1); !slices.Equal(got, []string{"down", "--stack", "dev", "--keep-gateway"}) {
		t.Errorf("stop args = %q, want down --stack dev --keep-gateway", got)
	}
	fs.proc(1).release <- nil
	if err := <-stopped; err != nil {
		t.Fatalf("stop: %v", err)
	}
	if !fs.proc(0).wasKilled() {
		t.Error("stop didn't kill the running start")
	}
	waitGPU(t, "the killed start to finish", func() bool { return fs.proc(0).finished() })
	st := g.Status(ctx)
	if st.State != "off" || st.Problem != "" {
		t.Errorf("after stop: state %q problem %q, want off with no problem (a killed start isn't a failure)", st.State, st.Problem)
	}
}

func TestAppGPUTodayWithoutDatabase(t *testing.T) {
	h := newHarness(t)
	t.Setenv("HOME", h.home)
	t.Setenv("USERPROFILE", h.home) // os.UserHomeDir reads it on Windows
	g, _ := newTestGPU(t, h)
	st := g.Status(context.Background())
	if st.TodayUSD != nil {
		t.Errorf("TodayUSD = %v with no usage database, want nil", *st.TodayUSD)
	}
}

// hasWindowProgram gives the app the window program it needs on a machine
// that isn't Windows, the way the release's archive carries one next to the
// CLI. The harness's machine has no such file.
func hasWindowProgram(t *testing.T) {
	t.Helper()
	window := filepath.Join(t.TempDir(), "vramless-window")
	if err := os.WriteFile(window, []byte("#!/bin/sh\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(envWindowBinary, window)
}

func TestAppCmdEnviron(t *testing.T) {
	h := newHarness(t)
	hasWindowProgram(t)
	var opts app.Options
	capture := func(_ context.Context, o app.Options) error {
		opts = o
		return nil
	}

	// Nothing deployed: opencode starts with the plain environment.
	out, err := h.run(appCmd(h.load, h.env, capture), "")
	if err != nil {
		t.Fatalf("app: %v\n%s", err, out)
	}
	if !slices.Equal(opts.Environ(t.Context()), h.env.environ()) {
		t.Errorf("Environ = %q, want the plain %q", opts.Environ(t.Context()), h.env.environ())
	}

	// Deployed: the key and the model go in, and the key is never printed.
	h.mustUp("--model", "dev-tiny", "--yes", "--no-code")
	out, err = h.run(appCmd(h.load, h.env, capture), "")
	if err != nil {
		t.Fatalf("app: %v\n%s", err, out)
	}
	joined := strings.Join(opts.Environ(t.Context()), "\n")
	if !strings.Contains(joined, "VRAMLESS_API_KEY="+h.apiKey()) {
		t.Errorf("Environ has no %s: %q", "VRAMLESS_API_KEY", joined)
	}
	if strings.Contains(joined, "VRAMLESS_API_KEY=stale") {
		t.Error("the stale key is still in the environment")
	}
	m, err := findModel(h.load, "dev-tiny")
	if err != nil {
		t.Fatal(err)
	}
	model := "vramless/" + servedName(m)
	if !strings.Contains(joined, `"model":"`+model+`"`) {
		t.Errorf("Environ has no model %q: %q", model, joined)
	}
	if strings.Contains(out, h.apiKey()) {
		t.Error("the key is printed")
	}
}

func TestAppCommandComesFirst(t *testing.T) {
	h := newHarness(t)
	root := buildRoot(h.load, h.env)
	if first := root.Commands()[0]; first.Name() != "app" || first.Hidden {
		t.Errorf("the first command is %s (hidden: %v), want app", first.Name(), first.Hidden)
	}
	out, err := h.run(root, "", "--help")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "Open the desktop app") || strings.Contains(out, "--background") {
		t.Errorf("--help:\n%s", out)
	}
}

// Two clicks at once start one up.
func TestAppGPUStartsOnce(t *testing.T) {
	h := newHarness(t)
	g, fs := newTestGPU(t, h)
	h.mustUp("--model", "dev-tiny", "--yes", "--no-code")
	h.mustDown()
	results := make(chan error, 4)
	for range cap(results) {
		go func() { results <- g.Start(context.Background()) }()
	}
	started := 0
	for range cap(results) {
		if err := <-results; err == nil {
			started++
		}
	}
	if started != 1 || fs.count() != 1 {
		t.Errorf("%d Starts succeeded and ran %d programs, want 1 and 1", started, fs.count())
	}
	fs.proc(0).release <- nil
	waitGPU(t, "the start to finish", func() bool { return fs.proc(0).finished() })
}

// The names of a hybrid stack are the ones vramless up gives opencode.
func TestAppCmdHybridModels(t *testing.T) {
	h := newHarness(t)
	h.mustUp("--model", "dev-tiny", "--yes", "--no-code")
	writeConfig(t, h.home, "stacks: {dev: {model: dev-tiny, hybrid: amazon-ergo-1.0}}\n")
	r, err := h.env.loadStack("")
	if err != nil {
		t.Fatal(err)
	}
	environ, note := gpuEnviron(t.Context(), h.env, h.load, "")
	if want := `"model":"vramless/vramless/` + r.stack.Hybrid + `"`; note != "" || !strings.Contains(strings.Join(environ, "\n"), want) {
		t.Errorf("no %s in the environment (%s)", want, note)
	}
}

// Without opencode the window still opens: it is what installs it.
func TestAppOpensWithoutOpencode(t *testing.T) {
	h := newHarness(t)
	hasWindowProgram(t)
	h.env.look = func(string) (string, error) { return "", os.ErrNotExist }
	opened := false
	_, err := h.run(appCmd(h.load, h.env, func(ctx context.Context, o app.Options) error {
		opened = true
		if _, err := o.FindOpencode(ctx); err == nil {
			t.Error("it found an opencode")
		}
		if o.Install == nil {
			t.Error("it can't install opencode")
		}
		return nil
	}), "")
	if err != nil || !opened {
		t.Errorf("opened = %v, err = %v", opened, err)
	}
}

// realTempDir is a temporary folder without links in its path: on macOS /var is
// one, and windowProgram follows them.
func realTempDir(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

// windowProgram: the program next to the CLI, through a symlink, the
// environment's variable, missing, and Windows' own window.
func TestWindowProgram(t *testing.T) {
	dir := realTempDir(t)
	exe := filepath.Join(dir, "vramless")
	if err := os.WriteFile(exe, []byte("binary"), 0o600); err != nil {
		t.Fatal(err)
	}
	env := cloudEnv{
		opencodeEnv: opencodeEnv{getenv: os.Getenv},
		goos:        "linux",
		executable:  func() (string, error) { return exe, nil },
	}
	t.Setenv(envWindowBinary, "")

	// Missing: the error says where it looked and where it comes from.
	_, err := env.windowProgram()
	if err == nil || !strings.Contains(err.Error(), "the app's window is missing") ||
		!strings.Contains(err.Error(), filepath.Join(dir, "vramless-window")) ||
		!strings.Contains(err.Error(), "make build") {
		t.Errorf("missing: err = %v", err)
	}

	// Next to the CLI.
	win := filepath.Join(dir, "vramless-window")
	if err := os.WriteFile(win, []byte("#!/bin/sh\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := env.windowProgram(); err != nil || got != win {
		t.Errorf("next to the CLI: %q, %v; want %q", got, err, win)
	}

	// The variable wins over the one next to the CLI.
	elsewhere := filepath.Join(t.TempDir(), "elsewhere")
	if err := os.WriteFile(elsewhere, []byte("#!/bin/sh\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(envWindowBinary, elsewhere)
	if got, err := env.windowProgram(); err != nil || got != elsewhere {
		t.Errorf("the variable: %q, %v; want %q", got, err, elsewhere)
	}

	// Through a symlink: the directory of the program it points at, as
	// Homebrew's link does.
	realDir := realTempDir(t)
	realExe := filepath.Join(realDir, "vramless")
	if err := os.WriteFile(realExe, []byte("binary"), 0o600); err != nil {
		t.Fatal(err)
	}
	realWin := filepath.Join(realDir, "vramless-window")
	if err := os.WriteFile(realWin, []byte("#!/bin/sh\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "vramless")
	if err := os.Symlink(realExe, link); err != nil {
		t.Skipf("no symlinks on this system: %v", err)
	}
	sym := env
	sym.getenv = func(string) string { return "" }
	sym.executable = func() (string, error) { return link, nil }
	if got, err := sym.windowProgram(); err != nil || got != realWin {
		t.Errorf("through the symlink: %q, %v; want %q", got, err, realWin)
	}

	// In a whole Vramless.app, the bundle's own program.
	contents := filepath.Join(realTempDir(t), "Vramless.app", "Contents")
	bundled := env
	bundled.getenv = func(string) string { return "" }
	bundled.executable = func() (string, error) { return filepath.Join(contents, "Resources", "bin", "vramless"), nil }
	inBundle := filepath.Join(contents, "MacOS", "Vramless")
	for path, dir := range map[string]string{inBundle: "MacOS", filepath.Join(contents, "Resources", "bin", "vramless"): filepath.Join("Resources", "bin")} {
		if err := os.MkdirAll(filepath.Join(contents, dir), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("binary"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := bundled.windowProgram(); err != nil || got != inBundle {
		t.Errorf("in a bundle: %q, %v; want %q", got, err, inBundle)
	}

	// Windows: the window is the CLI's own.
	w := env
	w.goos = "windows"
	if got, err := w.windowProgram(); err != nil || got != "" {
		t.Errorf("windows: %q, %v; want an empty path", got, err)
	}
}

// recordingPipe is a stdioPipe for the tests: it keeps what the app wrote.
type recordingPipe struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (p *recordingPipe) Read([]byte) (int, error) { return 0, io.EOF }

func (p *recordingPipe) Write(b []byte) (int, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.buf.Write(b)
}

func (p *recordingPipe) Close() error { return nil }

func (p *recordingPipe) text() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.buf.String()
}

// With --window-pipe the error reaches the window through Fail, and nothing
// else is written to stdout: it belongs to the conversation with the window.
func TestAppWindowPipeError(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the pipe is for the window program on macOS and Linux; Windows has its window in the CLI")
	}
	h := newHarness(t)
	t.Setenv(envWindowBinary, "") // the window program is missing: the window runs already
	var pipe *recordingPipe
	orig := newWindowPipe
	newWindowPipe = func() io.ReadWriteCloser { pipe = &recordingPipe{}; return pipe }
	t.Cleanup(func() { newWindowPipe = orig })

	// Swap stdout: whatever the app prints there would corrupt the tests' own
	// output, and nothing may be printed there anyway.
	stdout, err := os.CreateTemp(t.TempDir(), "stdout")
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stdout
	os.Stdout = stdout

	_, runErr := h.run(appCmd(h.load, h.env, func(context.Context, app.Options) error {
		return errors.New("the port is taken")
	}), "", "--window-pipe")

	os.Stdout = old
	data, _ := os.ReadFile(stdout.Name())
	_ = stdout.Close()

	if runErr == nil || !strings.Contains(runErr.Error(), "the port is taken") {
		t.Fatalf("err = %v, want the app's error", runErr)
	}
	if pipe == nil {
		t.Fatal("the window was not given the pipe")
	}
	if !strings.Contains(pipe.text(), "the port is taken") {
		t.Errorf("the window did not receive the error through Fail: %q", pipe.text())
	}
	if len(data) != 0 {
		t.Errorf("the app wrote to stdout: %q", data)
	}
}

// --window-pipe implies --background: the command's output goes to the log
// file, not to the terminal.
func TestAppWindowPipeImpliesBackground(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("hideConsole belongs to Windows' Start menu; the pipe is for macOS and Linux")
	}
	h := newHarness(t)
	t.Setenv(envWindowBinary, "")
	orig := newWindowPipe
	newWindowPipe = func() io.ReadWriteCloser { return &recordingPipe{} }
	t.Cleanup(func() { newWindowPipe = orig })
	out, err := h.run(appCmd(h.load, h.env, func(context.Context, app.Options) error { return nil }), "", "--window-pipe")
	if err != nil {
		t.Fatalf("app: %v", err)
	}
	if strings.TrimSpace(out) != "" {
		t.Errorf("the command printed to the terminal instead of the log file: %q", out)
	}
	if _, err := os.Stat(filepath.Join(h.home, ".vramless", "app.log")); err != nil {
		t.Errorf("no log file: %v", err)
	}
}
