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
	"os/exec"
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

// The host's service has no stack, and no variables: `vramless host` reads the
// person's shell itself.
func TestRenderTheHostsGolden(t *testing.T) {
	for goos, golden := range map[string]string{"darwin": "com.vramless.host.plist", "linux": "vramless-host.service", "windows": "host-task.xml"} {
		t.Run(goos, func(t *testing.T) {
			m := Manager{GOOS: goos, Home: "/home/me", User: "pc-me", Host: true}
			got, err := m.Render(Spec{Executable: "/home/a b/bin/vram$less", LogPath: "/home/a b/.vramless/host.log"})
			if err != nil {
				t.Fatal(err)
			}
			got = bytes.ReplaceAll(got, []byte(`\`), []byte("/"))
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
			if want = bytes.ReplaceAll(want, []byte("\r\n"), []byte("\n")); !bytes.Equal(got, want) {
				t.Errorf("%s differs; run go test ./internal/service -update\ngot:\n%s", path, got)
			}
			if filepath.Base(m.Path("")) != golden {
				t.Errorf("Path = %s", m.Path(""))
			}
		})
	}
}

// With vramless-app.exe next to it, no terminal opens at the logon.
func TestWindowsTaskWithTheStarter(t *testing.T) {
	m, s := windowsManager(t, &recorder{})
	s.Starter = filepath.Join(filepath.Dir(s.Executable), "vramless-app.exe")
	for host, args := range map[bool]string{false: StarterFlag + " serve --env-file ", true: StarterFlag + " host --log-file "} {
		m.Host = host
		got, err := m.Render(s)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(got), "<Command>"+s.Starter+"</Command>") || !strings.Contains(string(got), "<Arguments>"+args) {
			t.Errorf("host %v: the task is\n%s", host, got)
		}
	}
	s.Starter = `C:\a"b\vramless-app.exe`
	if _, err := m.Render(s); err == nil {
		t.Error("a quotation mark in the path is accepted")
	}
}

// The switch in the app doesn't stop the service that runs: it may be the very
// server that was asked.
func TestForgetLeavesTheRunningOne(t *testing.T) {
	for _, goos := range []string{"darwin", "linux", "windows"} {
		t.Run(goos, func(t *testing.T) {
			var ran []string
			home := t.TempDir()
			m := Manager{GOOS: goos, Home: home, User: "pc-me", Host: true, Run: func(_ context.Context, name string, args ...string) ([]byte, error) {
				ran = append(ran, name+" "+strings.Join(args, " "))
				return nil, nil
			}}
			if err := m.Install(t.Context(), Spec{Executable: "/bin/vramless", LogPath: filepath.Join(home, ".vramless", "host.log")}); err != nil {
				t.Fatal(err)
			}
			if !m.Installed("") {
				t.Fatalf("%s isn't there", m.Path(""))
			}
			ran = nil
			if err := m.Forget(t.Context(), ""); err != nil {
				t.Fatal(err)
			}
			if m.Installed("") {
				t.Error("the service file is still there")
			}
			for _, r := range ran {
				if strings.Contains(r, "bootout") || strings.Contains(r, "--now") || strings.Contains(r, "/End") {
					t.Errorf("it stopped the running one: %s", r)
				}
			}
		})
	}
}

// Up to v0.9.0 the host's unit went to $XDG_CONFIG_HOME too, and systemd may not
// know it.
func TestLinuxForgetsAUnitInConfigHome(t *testing.T) {
	home := t.TempDir()
	m := Manager{GOOS: "linux", Home: home, ConfigHome: filepath.Join(home, "xdg"), Host: true, Run: func(context.Context, string, ...string) ([]byte, error) {
		return []byte("Failed to disable unit: Unit vramless-host.service does not exist"), errors.New("exit status 1")
	}}
	old := filepath.Join(m.ConfigHome, "systemd", "user", m.Name(""))
	if err := os.MkdirAll(filepath.Dir(old), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(old, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := m.Forget(t.Context(), ""); err != nil {
		t.Fatal(err)
	}
	if m.Installed("") {
		t.Error("the service file is still there")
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
	// Not in $XDG_CONFIG_HOME: systemd reads its own, which may be another.
	if got, want := m.Path("dev"), filepath.Join("/h", ".config", "systemd", "user", "vramless-gateway-dev.service"); got != want {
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

// linuxManager is a Linux manager in a temporary home, on a system that systemd
// runs or doesn't.
func linuxManager(t *testing.T, booted bool, run RunFunc) (Manager, Spec) {
	t.Helper()
	home := t.TempDir()
	m := Manager{GOOS: "linux", Home: home, SystemdDir: filepath.Join(home, "run-systemd"), Run: run}
	if booted {
		if err := os.Mkdir(m.SystemdDir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	s := spec()
	s.LogPath = filepath.Join(home, "gateway.log")
	return m, s
}

// noBus is what systemctl --user says without a session, and also where systemd
// doesn't run at all.
func noBus(context.Context, string, ...string) ([]byte, error) {
	return []byte("Failed to connect to bus: No medium found\n"), errors.New("exit status 1")
}

func TestLinuxInstallSaysWhatIsMissing(t *testing.T) {
	notFound := func(context.Context, string, ...string) ([]byte, error) {
		return nil, &exec.Error{Name: "systemctl", Err: exec.ErrNotFound}
	}
	newerNoBus := func(context.Context, string, ...string) ([]byte, error) {
		return []byte("Failed to connect to user scope bus via local transport: $DBUS_SESSION_BUS_ADDRESS and $XDG_RUNTIME_DIR not defined\n"), errors.New("exit status 1")
	}
	const session, systemd, wsl = "log in on the desktop or over SSH", "systemd isn't running", "/etc/wsl.conf"
	for name, tc := range map[string]struct {
		booted, wsl bool
		run         RunFunc
		want        []string
		not         []string
		keeps       bool // the unit file stays
	}{
		"no session":           {booted: true, run: noBus, want: []string{session, "No medium found"}, not: []string{systemd, wsl}},
		"no session, newer":    {booted: true, run: newerNoBus, want: []string{session}, not: []string{systemd, wsl}},
		"no session on WSL":    {booted: true, wsl: true, run: noBus, want: []string{session}, not: []string{systemd, wsl}},
		"no systemd":           {run: noBus, want: []string{systemd, "No medium found"}, not: []string{session, wsl}},
		"no systemd on WSL":    {wsl: true, run: noBus, want: []string{systemd, wsl, "wsl --shutdown"}, not: []string{session}},
		"no systemctl":         {run: notFound, want: []string{systemd}, not: []string{session, wsl}},
		"another error on WSL": {booted: true, wsl: true, run: (&recorder{fail: "restart"}).run, want: []string{"restart", "boom"}, not: []string{session, systemd, wsl}, keeps: true},
	} {
		t.Run(name, func(t *testing.T) {
			m, s := linuxManager(t, tc.booted, tc.run)
			m.WSL = tc.wsl
			err := m.Install(t.Context(), s)
			if err == nil {
				t.Fatal("Install succeeded")
			}
			for _, w := range tc.want {
				if !strings.Contains(err.Error(), w) {
					t.Errorf("%q doesn't say %q", err, w)
				}
			}
			for _, w := range tc.not {
				if strings.Contains(err.Error(), w) {
					t.Errorf("%q says %q", err, w)
				}
			}
			if m.Installed("dev") != tc.keeps {
				t.Errorf("the unit file is there: %v, want %v", m.Installed("dev"), tc.keeps)
			}
		})
	}
}

// A service that was installed before may be running in a session this shell
// can't reach.
func TestLinuxInstallKeepsAnEarlierUnit(t *testing.T) {
	m, s := linuxManager(t, true, (&recorder{}).run)
	if err := m.Install(t.Context(), s); err != nil {
		t.Fatal(err)
	}
	m.Run = noBus
	if err := m.Install(t.Context(), s); err == nil {
		t.Fatal("Install succeeded without a session")
	}
	if !m.Installed("dev") {
		t.Error("the earlier unit file is gone")
	}
}

// Up to v0.9.0 the unit went to $XDG_CONFIG_HOME/systemd/user.
func TestLinuxReplacesAUnitInConfigHome(t *testing.T) {
	setup := func(t *testing.T) (Manager, Spec, *recorder, string) {
		rec := &recorder{}
		m, s := linuxManager(t, true, rec.run)
		m.ConfigHome = filepath.Join(m.Home, "xdg")
		old := filepath.Join(m.ConfigHome, "systemd", "user", m.Name("dev"))
		if err := os.MkdirAll(filepath.Dir(old), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(old, []byte("[Unit]\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if !m.Installed("dev") {
			t.Fatal("the earlier unit doesn't count as installed")
		}
		return m, s, rec, old
	}
	gone := func(t *testing.T, path string) {
		t.Helper()
		if _, err := os.Lstat(path); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("%s is still there: %v", path, err)
		}
	}

	t.Run("install", func(t *testing.T) {
		m, s, rec, old := setup(t)
		if err := m.Install(t.Context(), s); err != nil {
			t.Fatal(err)
		}
		gone(t, old)
		if _, err := os.Stat(m.Path("dev")); err != nil {
			t.Error(err)
		}
		// Its links are in the way of the new unit's.
		want := []string{
			"systemctl --user daemon-reload",
			"systemctl --user disable vramless-gateway-dev.service",
			"systemctl --user enable vramless-gateway-dev.service",
			"systemctl --user restart vramless-gateway-dev.service",
		}
		if !slices.Equal(rec.calls, want) {
			t.Errorf("ran %q, want %q", rec.calls, want)
		}
	})
	t.Run("remove", func(t *testing.T) {
		m, _, _, old := setup(t)
		if err := m.Remove(t.Context(), "dev"); err != nil {
			t.Fatal(err)
		}
		gone(t, old)
		if m.Installed("dev") {
			t.Error("still installed")
		}
	})
	// ~/.config is often a link into a folder of dotfiles, which
	// $XDG_CONFIG_HOME then names: one file, two paths.
	t.Run("the same folder", func(t *testing.T) {
		m, s, _, _ := setup(t)
		if err := os.Symlink(m.ConfigHome, filepath.Join(m.Home, ".config")); err != nil {
			t.Skip(err) // Windows without the right to create links
		}
		if err := m.Install(t.Context(), s); err != nil {
			t.Fatal(err)
		}
		if data, err := os.ReadFile(m.Path("dev")); err != nil || !strings.Contains(string(data), "ExecStart=") {
			t.Errorf("the new unit: %q, %v", data, err)
		}
	})
}

// Where systemd doesn't look in ~/.config, the unit is enabled by its path.
func TestLinuxEnablesByPathWhatSystemdDoesNotFind(t *testing.T) {
	rec := &recorder{}
	m, s := linuxManager(t, true, func(ctx context.Context, name string, args ...string) ([]byte, error) {
		out, err := rec.run(ctx, name, args...)
		if slices.Equal(args, []string{"--user", "enable", "vramless-gateway-dev.service"}) {
			return []byte("Failed to enable unit: Unit file vramless-gateway-dev.service does not exist."), errors.New("exit status 1")
		}
		return out, err
	})
	if err := m.Install(t.Context(), s); err != nil {
		t.Fatal(err)
	}
	want := []string{
		"systemctl --user daemon-reload",
		"systemctl --user enable vramless-gateway-dev.service",
		"systemctl --user enable " + m.Path("dev"),
		"systemctl --user restart vramless-gateway-dev.service",
	}
	if !slices.Equal(rec.calls, want) {
		t.Errorf("ran %q, want %q", rec.calls, want)
	}
}

func TestLinuxRemoveWithoutAUnitToStop(t *testing.T) {
	// systemd doesn't find the unit; the commands in fail fail too.
	unknown := func(fail ...string) RunFunc {
		return func(_ context.Context, _ string, args ...string) ([]byte, error) {
			if slices.Contains(args, "disable") {
				return []byte("Failed to disable unit: Unit file vramless-gateway-dev.service does not exist.\n"), errors.New("exit status 1")
			}
			if slices.Contains(fail, args[1]) {
				return []byte("can't " + args[1]), errors.New("exit status 3")
			}
			return nil, nil
		}
	}
	for name, tc := range map[string]struct {
		booted bool
		run    RunFunc
		want   string // in the error; empty means the file goes
	}{
		"systemd doesn't know it": {booted: true, run: unknown("is-active", "stop")},
		"it still runs":           {booted: true, run: unknown()},
		"it runs and won't stop":  {booted: true, run: unknown("stop"), want: "can't stop"},
		"systemd doesn't run":     {run: noBus},
		"no session":              {booted: true, run: noBus, want: "log in on the desktop or over SSH"},
		"another error":           {booted: true, run: (&recorder{fail: "disable"}).run, want: "boom"},
	} {
		t.Run(name, func(t *testing.T) {
			m, s := linuxManager(t, tc.booted, (&recorder{}).run)
			if err := m.Install(t.Context(), s); err != nil {
				t.Fatal(err)
			}
			m.Run = tc.run
			err := m.Remove(t.Context(), "dev")
			if tc.want == "" && err != nil || tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)) {
				t.Errorf("Remove: %v, want %q", err, tc.want)
			}
			if m.Installed("dev") != (tc.want != "") {
				t.Errorf("the unit file is there: %v", m.Installed("dev"))
			}
		})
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

func TestStartsAtLogin(t *testing.T) {
	ctx := context.Background()
	rec := &recorder{}
	m, s := windowsManager(t, rec)
	if m.StartsAtLogin(ctx, "dev") || len(rec.calls) != 0 {
		t.Errorf("nothing is installed: %v", rec.calls)
	}
	if err := m.Install(ctx, s); err != nil {
		t.Fatal(err)
	}
	if !m.StartsAtLogin(ctx, "dev") {
		t.Error("the task is there")
	}
	// An antivirus took the task, and only its file came back.
	m.Run = func(context.Context, string, ...string) ([]byte, error) { return nil, errors.New("exit status 1") }
	if m.StartsAtLogin(ctx, "dev") || !m.Installed("dev") {
		t.Error("the file alone starts nothing")
	}
}
