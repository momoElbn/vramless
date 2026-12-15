package service

import (
	"bytes"
	"context"
	"errors"
	"flag"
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
		"darwin": "com.vramless.gateway.dev.plist",
		"linux":  "vramless-gateway-dev.service",
	} {
		t.Run(goos, func(t *testing.T) {
			m := Manager{GOOS: goos, Home: "/home/me"}
			got, err := m.Render(spec())
			if err != nil {
				t.Fatal(err)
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
			if filepath.Base(m.Path("dev")) != golden {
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

func TestWindowsIsUnsupported(t *testing.T) {
	m := Manager{GOOS: "windows", Home: t.TempDir()}
	if err := m.Install(context.Background(), spec()); !errors.Is(err, ErrUnsupported) {
		t.Errorf("err = %v", err)
	}
	if m.Installed("dev") || m.Running(context.Background(), "dev") {
		t.Error("installed on Windows")
	}
}
