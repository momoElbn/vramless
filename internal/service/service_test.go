package service

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"flag"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

var update = flag.Bool("update", false, "rewrite the golden files")

// spec has characters that each format must escape.
func spec() Spec {
	return Spec{
		Stack:      "dev",
		Executable: "/home/a b/bin/vram$less",
		Env: map[string]string{
			"VRAMLESS_STACK": "dev",
			"AWS_PROFILE":    `me & "you" <100%>`,
			"PATH":           "/usr/local/bin:/usr/bin",
		},
		LogPath: "/home/a b/.vramless/stacks/dev/gateway.log",
	}
}

func TestRenderGolden(t *testing.T) {
	for goos, golden := range map[string]string{
		"darwin":  "com.vramless.gateway.dev.plist",
		"linux":   "vramless-gateway-dev.service",
		"windows": "gateway-task.xml",
	} {
		t.Run(goos, func(t *testing.T) {
			m := Manager{GOOS: goos, Home: "/home/me", User: "pc-me"}
			got, err := m.Render(spec())
			if err != nil {
				t.Fatal(err)
			}
			if goos == "windows" {
				// Paths take the separator of the system the test runs on; the golden file has /.
				got = bytes.ReplaceAll(got, []byte(`\`), []byte("/"))
			}
			path := filepath.Join("testdata", golden)
			if *update {
				if err := os.WriteFile(path, got, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			want, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			// A checkout may convert line endings.
			want = bytes.ReplaceAll(want, []byte("\r\n"), []byte("\n"))
			if !bytes.Equal(got, want) {
				t.Errorf("%s differs; run go test ./internal/service -update\ngot:\n%s", path, got)
			}
			if goos != "windows" && filepath.Base(m.Path("dev")) != golden || goos == "windows" && filepath.Base(m.Path("dev")) != "gateway-task.xml" {
				t.Errorf("Path = %s", m.Path("dev"))
			}
		})
	}
}

func TestRenderRefusesLineBreaks(t *testing.T) {
	s := spec()
	s.Env["AWS_PROFILE"] = "a\nExecStartPre=/bin/true"
	if _, err := (Manager{GOOS: "linux"}).Render(s); err == nil {
		t.Error("a line break in a value was accepted")
	}
}

func TestPaths(t *testing.T) {
	m := Manager{GOOS: "linux", Home: "/h", ConfigHome: "/xdg"}
	if got, want := m.Path("dev"), filepath.Join("/xdg", "systemd", "user", "vramless-gateway-dev.service"); got != want {
		t.Errorf("Path = %s, want %s", got, want)
	}
	m = Manager{GOOS: "darwin", Home: "/h"}
	if got, want := m.Path("dev"), filepath.Join("/h", "Library", "LaunchAgents", "com.vramless.gateway.dev.plist"); got != want {
		t.Errorf("Path = %s, want %s", got, want)
	}
}

type recorder struct {
	calls []string
	fail  string // a command that fails
}

func (r *recorder) run(_ context.Context, name string, args ...string) ([]byte, error) {
	call := name + " " + strings.Join(args, " ")
	r.calls = append(r.calls, call)
	if r.fail != "" && strings.Contains(call, r.fail) {
		return []byte("boom"), errors.New("exit status 1")
	}
	if name == "powershell" {
		return []byte("Running\r\n"), nil
	}
	return []byte("\tstate = running\n"), nil
}

func TestInstallAndRemove(t *testing.T) {
	for goos, want := range map[string]struct{ install, remove []string }{
		"linux": {
			install: []string{
				"systemctl --user daemon-reload",
				"systemctl --user enable vramless-gateway-dev.service",
				"systemctl --user restart vramless-gateway-dev.service",
			},
			remove: []string{
				"systemctl --user disable --now vramless-gateway-dev.service",
				"systemctl --user daemon-reload",
			},
		},
		"darwin": {
			install: []string{"launchctl bootout gui/501/com.vramless.gateway.dev", "launchctl bootstrap gui/501 PATH"},
			remove:  []string{"launchctl bootout gui/501/com.vramless.gateway.dev"},
		},
	} {
		t.Run(goos, func(t *testing.T) {
			ctx := context.Background()
			home := t.TempDir()
			rec := &recorder{}
			m := Manager{GOOS: goos, Home: home, UID: 501, Run: rec.run}
			s := spec()
			s.LogPath = filepath.Join(home, ".vramless", "stacks", "dev", "gateway.log")

			if err := m.Remove(ctx, "dev"); err != nil || len(rec.calls) != 0 {
				t.Fatalf("removing what isn't installed: %v, %v", err, rec.calls)
			}
			if err := m.Install(ctx, s); err != nil {
				t.Fatal(err)
			}
			for i := range rec.calls {
				rec.calls[i] = strings.Replace(rec.calls[i], m.Path("dev"), "PATH", 1)
			}
			if !slices.Equal(rec.calls, want.install) {
				t.Errorf("install ran %q, want %q", rec.calls, want.install)
			}
			if !m.Installed("dev") || !m.Running(ctx, "dev") {
				t.Error("not installed and running")
			}
			if _, err := os.Stat(s.LogPath); err != nil {
				t.Errorf("log: %v", err)
			}

			rec.calls = nil
			if err := m.Remove(ctx, "dev"); err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(rec.calls, want.remove) {
				t.Errorf("remove ran %q, want %q", rec.calls, want.remove)
			}
			if m.Installed("dev") {
				t.Error("still installed")
			}
		})
	}
}

func TestInstallReportsTheFailure(t *testing.T) {
	home := t.TempDir()
	rec := &recorder{fail: "restart"}
	m := Manager{GOOS: "linux", Home: home, Run: rec.run}
	s := spec()
	s.LogPath = filepath.Join(home, "gateway.log")
	err := m.Install(context.Background(), s)
	if err == nil || !strings.Contains(err.Error(), "boom") {
		t.Errorf("err = %v", err)
	}
}

func TestOtherSystemsAreUnsupported(t *testing.T) {
	m := Manager{GOOS: "freebsd", Home: t.TempDir()}
	if m.Supported() {
		t.Error("freebsd is supported")
	}
	if err := m.Install(context.Background(), spec()); !errors.Is(err, ErrUnsupported) {
		t.Errorf("err = %v", err)
	}
	if m.Installed("dev") || m.Running(context.Background(), "dev") {
		t.Error("installed on freebsd")
	}
}

// windowsManager is a Windows manager whose files are in a temporary directory.
// What it runs is recorded: Task Scheduler is not touched.
func windowsManager(t *testing.T, rec *recorder) (Manager, Spec) {
	t.Helper()
	home := t.TempDir()
	s := spec()
	s.Executable = filepath.Join(home, "scoop", "apps", "vramless", "current", "vramless.exe")
	s.LogPath = filepath.Join(home, ".vramless", "stacks", "dev", "gateway.log")
	return Manager{GOOS: "windows", Home: home, User: `PC\me`, Run: rec.run}, s
}

func TestWindowsInstallAndRemove(t *testing.T) {
	ctx := context.Background()
	rec := &recorder{}
	m, s := windowsManager(t, rec)

	if err := m.Remove(ctx, "dev"); err != nil || len(rec.calls) != 0 {
		t.Fatalf("removing what isn't installed: %v, %v", err, rec.calls)
	}
	if err := m.Install(ctx, s); err != nil {
		t.Fatal(err)
	}
	// The task is replaced, so that the new binary and settings apply, then started.
	xmlPath := m.Path("dev")
	want := []string{
		`schtasks /End /TN Vramless\gateway-dev`,
		`schtasks /Create /TN Vramless\gateway-dev /XML ` + xmlPath + ` /F`,
		`schtasks /Run /TN Vramless\gateway-dev`,
	}
	if !slices.Equal(rec.calls, want) {
		t.Errorf("install ran %q, want %q", rec.calls, want)
	}
	if !m.Installed("dev") || !m.Running(ctx, "dev") {
		t.Error("not installed and running")
	}

	// schtasks reads UTF-16 with a byte order mark.
	raw, err := os.ReadFile(xmlPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(raw) < 4 || raw[0] != 0xFF || raw[1] != 0xFE {
		t.Fatalf("the task definition has no UTF-16 byte order mark: % x", raw[:min(len(raw), 4)])
	}
	env, err := os.ReadFile(m.EnvPath("dev"))
	if err != nil {
		t.Fatal(err)
	}
	got, err := ParseEnv(env)
	if err != nil || got["AWS_PROFILE"] != s.Env["AWS_PROFILE"] || got["PATH"] != s.Env["PATH"] {
		t.Errorf("environment file = %v, %v", got, err)
	}

	rec.calls = nil
	if err := m.Remove(ctx, "dev"); err != nil {
		t.Fatal(err)
	}
	want = []string{`schtasks /End /TN Vramless\gateway-dev`, `schtasks /Delete /TN Vramless\gateway-dev /F`}
	if !slices.Equal(rec.calls, want) {
		t.Errorf("remove ran %q, want %q", rec.calls, want)
	}
	for _, p := range []string{xmlPath, m.EnvPath("dev")} {
		if _, err := os.Stat(p); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("%s is still there: %v", p, err)
		}
	}
}

func TestWindowsRemoveForgivesATaskThatIsGone(t *testing.T) {
	ctx := context.Background()
	rec := &recorder{}
	m, s := windowsManager(t, rec)
	if err := m.Install(ctx, s); err != nil {
		t.Fatal(err)
	}
	// Deleted in Task Scheduler: /Delete and /Query both say it isn't there.
	rec.fail = "/TN Vramless"
	rec.calls = nil
	if err := m.Remove(ctx, "dev"); err != nil {
		t.Fatalf("Remove: %v", err)
	}
	if m.Installed("dev") {
		t.Error("the files are still there")
	}

	// A task that can't be deleted but is still there is an error.
	if err := m.Install(ctx, s); err == nil {
		t.Fatal("Install succeeded while every schtasks call failed")
	}
	rec.fail = "/Delete"
	if err := m.Remove(ctx, "dev"); err == nil || !strings.Contains(err.Error(), "boom") {
		t.Errorf("Remove: %v", err)
	}
	if !m.Installed("dev") {
		t.Error("the files went while the task stayed")
	}
}

func TestWindowsRunningReadsTheTaskState(t *testing.T) {
	m := Manager{GOOS: "windows", Home: t.TempDir(), User: `PC\me`}
	for out, want := range map[string]bool{
		"Running\r\n": true, "Ready\r\n": false, "Disabled\r\n": false, "": false,
	} {
		m.Run = func(_ context.Context, name string, args ...string) ([]byte, error) {
			if name != "powershell" || !strings.Contains(strings.Join(args, " "), `-TaskPath '\Vramless\' -TaskName 'gateway-dev'`) {
				t.Errorf("ran %s %q", name, args)
			}
			return []byte(out), nil
		}
		if got := m.Running(context.Background(), "dev"); got != want {
			t.Errorf("Running with %q = %v", out, got)
		}
	}
	m.Run = func(context.Context, string, ...string) ([]byte, error) { return nil, errors.New("no such task") }
	if m.Running(context.Background(), "dev") {
		t.Error("a missing task is running")
	}
}

func TestWindowsTaskDefinition(t *testing.T) {
	m, s := windowsManager(t, &recorder{})
	s.Executable = `C:\Users\me\scoop\apps\vramless\current\vramless.exe`
	data, err := m.Render(s)
	if err != nil {
		t.Fatal(err)
	}
	var task struct {
		Triggers struct {
			Logon struct {
				UserID string `xml:"UserId"`
			} `xml:"LogonTrigger"`
		}
		Principals struct {
			Principal struct{ LogonType, RunLevel string }
		}
		Settings struct {
			Restart struct{ Interval string } `xml:"RestartOnFailure"`
			Limit   string                    `xml:"ExecutionTimeLimit"`
		}
		Actions struct {
			Exec struct{ Command, Arguments string }
		}
	}
	// The declaration says UTF-16, which Go's decoder has no reader for: the
	// content is what is checked.
	if err := xml.Unmarshal(bytes.Replace(data, []byte("UTF-16"), []byte("UTF-8"), 1), &task); err != nil {
		t.Fatalf("the task definition is not XML: %v\n%s", err, data)
	}
	if task.Triggers.Logon.UserID != `PC\me` {
		t.Errorf("the task starts at the logon of %q", task.Triggers.Logon.UserID)
	}
	// Anything but the person's own interactive token needs an administrator.
	if p := task.Principals.Principal; p.LogonType != "InteractiveToken" || p.RunLevel != "LeastPrivilege" {
		t.Errorf("principal = %+v", p)
	}
	if task.Settings.Restart.Interval != "PT1M" || task.Settings.Limit != "PT0S" {
		t.Errorf("settings = %+v", task.Settings)
	}
	if task.Actions.Exec.Command != s.Executable {
		t.Errorf("command = %q", task.Actions.Exec.Command)
	}
	wantArgs := `serve --env-file "` + m.EnvPath("dev") + `" --log-file "` + s.LogPath + `"`
	if task.Actions.Exec.Arguments != wantArgs {
		t.Errorf("arguments = %q, want %q", task.Actions.Exec.Arguments, wantArgs)
	}
}

func TestWindowsRefusesWhatItCannotQuote(t *testing.T) {
	m, s := windowsManager(t, &recorder{})
	if _, err := (Manager{GOOS: "windows", Home: m.Home}).Render(s); err == nil {
		t.Error("a task without a user was accepted")
	}
	s.Executable = `C:\a "b"\vramless.exe`
	if _, err := m.Render(s); err == nil {
		t.Error("a quotation mark in the path was accepted")
	}
}

func TestUTF16LE(t *testing.T) {
	got := utf16LE([]byte("a€😀"))
	want := []byte{0xFF, 0xFE, 'a', 0, 0xAC, 0x20, 0x3D, 0xD8, 0x00, 0xDE}
	if !bytes.Equal(got, want) {
		t.Errorf("utf16LE = % x, want % x", got, want)
	}
}

func TestEnvFileRoundTrip(t *testing.T) {
	in := map[string]string{"A": "1", "PATH": `C:\Program Files (x86)\x;C:\y`, "EMPTY": "", "EQ": "a=b"}
	data, err := FormatEnv(in)
	if err != nil {
		t.Fatal(err)
	}
	out, err := ParseEnv(append([]byte("\r\n# a comment\r\n"), data...))
	if err != nil || !maps.Equal(in, out) {
		t.Errorf("ParseEnv = %v, %v; want %v", out, err, in)
	}
	for _, bad := range []map[string]string{{"A": "x\ny"}, {"A=B": "x"}, {"": "x"}} {
		if _, err := FormatEnv(bad); err == nil {
			t.Errorf("FormatEnv(%q) succeeded", bad)
		}
	}
	if _, err := ParseEnv([]byte("no equals sign\n")); err == nil {
		t.Error("a line without = was accepted")
	}
}
