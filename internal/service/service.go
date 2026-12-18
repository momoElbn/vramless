// Package service installs the gateway as a user service: a launchd agent on
// macOS, a systemd user unit on Linux (PLAN.md, Phase 8) and a Scheduled Task on
// Windows (Phase 11C). The service file holds no secrets: the gateway reads the
// API key from SSM.
package service

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/momoElbn/vramless/internal/private"
)

// Spec is the gateway service of one stack.
type Spec struct {
	Stack string
	// Executable is the vramless binary, run as `vramless serve`.
	Executable string
	// Env is the service's whole set of extra variables, such as AWS_PROFILE.
	// Never a secret: the service file is readable.
	Env map[string]string
	// LogPath gets the gateway's output.
	LogPath string
}

// RunFunc runs a program and returns its combined output; Exec in the binary.
type RunFunc func(ctx context.Context, name string, args ...string) ([]byte, error)

// Exec runs the program with os/exec.
func Exec(ctx context.Context, name string, args ...string) ([]byte, error) {
	return exec.CommandContext(ctx, name, args...).CombinedOutput()
}

// Manager installs services for one user.
type Manager struct {
	GOOS string // runtime.GOOS
	Home string
	// ConfigHome is $XDG_CONFIG_HOME; empty means ~/.config.
	ConfigHome string
	UID        int
	// User is the Windows account, DOMAIN\name, that the task runs as.
	User string
	Run  RunFunc
}

// ErrUnsupported is returned on systems without launchd, systemd or Task Scheduler.
var ErrUnsupported = errors.New("the gateway runs as a user service on macOS, Linux and Windows only")

// Supported reports whether this system can run the service.
func (m Manager) Supported() bool {
	return m.GOOS == "darwin" || m.GOOS == "linux" || m.GOOS == "windows"
}

// Name is the service's name: a launchd label, a systemd unit or a task.
func (m Manager) Name(stack string) string {
	if m.GOOS == "windows" {
		return windowsTaskName(stack)
	}
	if m.GOOS == "darwin" {
		return "com.vramless.gateway." + stack
	}
	return "vramless-gateway-" + stack + ".service"
}

// Path is where the service file goes: on Windows, the task's definition.
func (m Manager) Path(stack string) string {
	if m.GOOS == "windows" {
		return m.windowsFile(stack, "gateway-task.xml")
	}
	if m.GOOS == "darwin" {
		return filepath.Join(m.Home, "Library", "LaunchAgents", m.Name(stack)+".plist")
	}
	base := m.ConfigHome
	if base == "" {
		base = filepath.Join(m.Home, ".config")
	}
	return filepath.Join(base, "systemd", "user", m.Name(stack))
}

// Installed reports whether the stack's service file exists.
func (m Manager) Installed(stack string) bool {
	if !m.Supported() {
		return false
	}
	_, err := os.Stat(m.Path(stack))
	return err == nil
}

// Running reports whether the service runs now.
func (m Manager) Running(ctx context.Context, stack string) bool {
	switch m.GOOS {
	case "darwin":
		out, err := m.Run(ctx, "launchctl", "print", m.target(stack))
		return err == nil && bytes.Contains(out, []byte("state = running"))
	case "linux":
		_, err := m.Run(ctx, "systemctl", "--user", "is-active", "--quiet", m.Name(stack))
		return err == nil
	case "windows":
		return m.runningWindows(ctx, stack)
	}
	return false
}

func (m Manager) domain() string             { return "gui/" + strconv.Itoa(m.UID) }
func (m Manager) target(stack string) string { return m.domain() + "/" + m.Name(stack) }

// Render returns the service file.
func (m Manager) Render(s Spec) ([]byte, error) {
	if !m.Supported() {
		return nil, ErrUnsupported
	}
	for _, v := range append([]string{s.Executable, s.LogPath}, slices.Collect(maps.Values(s.Env))...) {
		if strings.ContainsAny(v, "\n\r\x00") {
			return nil, fmt.Errorf("service: %q holds a line break", v)
		}
	}
	switch m.GOOS {
	case "darwin":
		return m.plist(s), nil
	case "windows":
		return m.windowsTask(s)
	}
	return unit(s), nil
}

func (m Manager) plist(s Spec) []byte {
	esc := func(v string) string {
		var b bytes.Buffer
		_ = xml.EscapeText(&b, []byte(v)) // a bytes.Buffer never fails
		return b.String()
	}
	var b bytes.Buffer
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<!-- Written by ` + "`vramless up`; `vramless down`" + ` removes it. -->
<plist version="1.0">
<dict>
`)
	fmt.Fprintf(&b, "  <key>Label</key>\n  <string>%s</string>\n", esc(m.Name(s.Stack)))
	fmt.Fprintf(&b, "  <key>ProgramArguments</key>\n  <array>\n    <string>%s</string>\n    <string>serve</string>\n  </array>\n", esc(s.Executable))
	b.WriteString("  <key>EnvironmentVariables</key>\n  <dict>\n")
	for _, k := range slices.Sorted(maps.Keys(s.Env)) {
		fmt.Fprintf(&b, "    <key>%s</key>\n    <string>%s</string>\n", esc(k), esc(s.Env[k]))
	}
	b.WriteString("  </dict>\n")
	b.WriteString("  <key>RunAtLoad</key>\n  <true/>\n")
	// Restarted when it fails, not when it is stopped.
	b.WriteString("  <key>KeepAlive</key>\n  <dict>\n    <key>SuccessfulExit</key>\n    <false/>\n  </dict>\n")
	fmt.Fprintf(&b, "  <key>StandardOutPath</key>\n  <string>%s</string>\n", esc(s.LogPath))
	fmt.Fprintf(&b, "  <key>StandardErrorPath</key>\n  <string>%s</string>\n", esc(s.LogPath))
	b.WriteString("</dict>\n</plist>\n")
	return b.Bytes()
}

// quote writes v as one quoted word of a systemd unit.
func quote(v string) string {
	v = strings.NewReplacer(`\`, `\\`, `"`, `\"`, "%", "%%").Replace(v)
	return `"` + v + `"`
}

func unit(s Spec) []byte {
	var b bytes.Buffer
	b.WriteString("# Written by `vramless up`; `vramless down` removes it.\n")
	fmt.Fprintf(&b, "[Unit]\nDescription=Vramless gateway of stack %s\n\n[Service]\n", s.Stack)
	// ExecStart also expands $VARIABLES.
	fmt.Fprintf(&b, "ExecStart=%s serve\n", strings.ReplaceAll(quote(s.Executable), "$", "$$"))
	for _, k := range slices.Sorted(maps.Keys(s.Env)) {
		fmt.Fprintf(&b, "Environment=%s\n", quote(k+"="+s.Env[k]))
	}
	b.WriteString("Restart=on-failure\nRestartSec=5\n")
	log := strings.ReplaceAll(s.LogPath, "%", "%%")
	fmt.Fprintf(&b, "StandardOutput=append:%s\nStandardError=append:%s\n", log, log)
	b.WriteString("\n[Install]\nWantedBy=default.target\n")
	return b.Bytes()
}

// Install writes the service file and (re)starts the service, so that it runs
// the current binary with the current settings.
func (m Manager) Install(ctx context.Context, s Spec) error {
	data, err := m.Render(s)
	if err != nil {
		return err
	}
	path := m.Path(s.Stack)
	for _, dir := range []string{filepath.Dir(path), filepath.Dir(s.LogPath)} {
		if err := private.MkdirAll(dir); err != nil {
			return fmt.Errorf("service: %w", err)
		}
	}
	// Created first, so the log is private whoever writes it.
	log, err := os.OpenFile(s.LogPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("service: %w", err)
	}
	if err := log.Close(); err != nil {
		return fmt.Errorf("service: %w", err)
	}
	if m.GOOS == "windows" {
		return m.installWindows(ctx, s, data)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return fmt.Errorf("service: %w", err)
	}
	if m.GOOS == "darwin" {
		_, _ = m.Run(ctx, "launchctl", "bootout", m.target(s.Stack)) // not loaded is fine
		// bootout returns before the old service is gone, and bootstrap
		// fails until it is.
		var err error
		for attempt := range 10 {
			if err = m.run(ctx, "launchctl", "bootstrap", m.domain(), path); err == nil {
				return nil
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(time.Duration(attempt+1) * 100 * time.Millisecond):
			}
		}
		return err
	}
	name := m.Name(s.Stack)
	for _, args := range [][]string{{"daemon-reload"}, {"enable", name}, {"restart", name}} {
		if err := m.run(ctx, "systemctl", append([]string{"--user"}, args...)...); err != nil {
			return fmt.Errorf("%w (on WSL, systemd needs `[boot] systemd=true` in /etc/wsl.conf)", err)
		}
	}
	return nil
}

// Remove stops the service and deletes its file, so that it doesn't start
// again at the next login. A service that isn't installed is fine.
func (m Manager) Remove(ctx context.Context, stack string) error {
	if !m.Installed(stack) {
		return nil
	}
	if m.GOOS == "windows" {
		return m.removeWindows(ctx, stack)
	}
	if m.GOOS == "darwin" {
		_, _ = m.Run(ctx, "launchctl", "bootout", m.target(stack)) // not loaded is fine
	} else if err := m.run(ctx, "systemctl", "--user", "disable", "--now", m.Name(stack)); err != nil {
		return err
	}
	if err := os.Remove(m.Path(stack)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("service: %w", err)
	}
	if m.GOOS == "linux" {
		return m.run(ctx, "systemctl", "--user", "daemon-reload")
	}
	return nil
}

func (m Manager) run(ctx context.Context, name string, args ...string) error {
	out, err := m.Run(ctx, name, args...)
	if err != nil {
		return fmt.Errorf("%s %s: %w: %s", name, strings.Join(args, " "), err, strings.TrimSpace(string(out)))
	}
	return nil
}
