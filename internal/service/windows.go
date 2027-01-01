package service

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/xml"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/momoElbn/vramless/internal/private"
)

// On Windows the gateway is a Scheduled Task of the person running vramless: it
// starts at their logon and is started again a minute after it fails. The task
// runs `vramless serve` itself, with its settings in files next to its definition:
//
//   - --env-file: the variables the other systems put in the service file (a
//     task has no environment of its own);
//   - --log-file: where the output goes (a task has no redirection).
//
// The task logs on with the person's own token, so it needs no password and no
// administrator: a task that runs without a logon (S4U) is refused to anyone else.
// vramless is a console program, so Windows would open a terminal for it at each
// logon: vramless-app.exe, which has no window, runs it and ends with it. Without
// that program `vramless serve` closes the terminal itself. The task isn't hidden in Task
// Scheduler: people, and their antivirus, can see what starts at their logon (D96).

// taskFolder holds the tasks, so that they sit together in Task Scheduler.
const taskFolder = `Vramless\`

// StarterFlag has vramless-app.exe run the vramless next to it with the arguments
// after it, for as long as that runs.
const StarterFlag = "--service"

// task is the task's name in its folder.
func (m Manager) task(stack string) string {
	if m.Host {
		return "host"
	}
	return "gateway-" + stack
}

// windowsTaskName is the task's full name: its folder and the stack.
func (m Manager) windowsTaskName(stack string) string { return taskFolder + m.task(stack) }

// windowsFile is a file of the task, kept in the stack's folder: gateway-<name>.
// The host's is host-<name>.
func (m Manager) windowsFile(stack, name string) string {
	if m.Host {
		return filepath.Join(m.Home, ".vramless", "host-"+name)
	}
	return filepath.Join(m.Home, ".vramless", "stacks", stack, "gateway-"+name)
}

// EnvPath is the environment file of the stack's gateway on Windows.
func (m Manager) EnvPath(stack string) string {
	return filepath.Join(m.Home, ".vramless", "stacks", stack, "gateway.env")
}

// windowsTask renders the task definition, as Task Scheduler's XML (UTF-8: Install
// converts it).
func (m Manager) windowsTask(s Spec) ([]byte, error) {
	if m.User == "" {
		return nil, errors.New("service: the Windows user is unknown")
	}
	// A path with a quote can't be quoted in the command line below.
	for _, v := range []string{s.Executable, s.Starter, s.LogPath, m.EnvPath(s.Stack)} {
		if strings.Contains(v, `"`) {
			return nil, fmt.Errorf("service: %q holds a quotation mark", v)
		}
	}
	esc := func(v string) string {
		var b bytes.Buffer
		_ = xml.EscapeText(&b, []byte(v)) // a bytes.Buffer never fails
		return b.String()
	}
	args := fmt.Sprintf(`serve --env-file "%s" --log-file "%s"`, m.EnvPath(s.Stack), s.LogPath)
	if m.Host { // the person's own variables are a task's too
		args = fmt.Sprintf(`host --log-file "%s"`, s.LogPath)
	}
	program := s.Executable
	if s.Starter != "" {
		program, args = s.Starter, StarterFlag+" "+args
	}
	by, removes := m.written()
	var b bytes.Buffer
	fmt.Fprintf(&b, `<?xml version="1.0" encoding="UTF-16"?>
<Task version="1.4" xmlns="http://schemas.microsoft.com/windows/2004/02/mit/task">
  <RegistrationInfo>
    <Description>%s. Written by `+"`%s`; `%s`"+` removes it.</Description>
  </RegistrationInfo>
  <Triggers>
    <LogonTrigger>
      <Enabled>true</Enabled>
      <UserId>%s</UserId>
    </LogonTrigger>
  </Triggers>
  <Principals>
    <Principal id="Author">
      <UserId>%s</UserId>
      <LogonType>InteractiveToken</LogonType>
      <RunLevel>LeastPrivilege</RunLevel>
    </Principal>
  </Principals>
  <Settings>
    <MultipleInstancesPolicy>IgnoreNew</MultipleInstancesPolicy>
    <DisallowStartIfOnBatteries>false</DisallowStartIfOnBatteries>
    <StopIfGoingOnBatteries>false</StopIfGoingOnBatteries>
    <AllowHardTerminate>true</AllowHardTerminate>
    <StartWhenAvailable>true</StartWhenAvailable>
    <ExecutionTimeLimit>PT0S</ExecutionTimeLimit>
    <RestartOnFailure>
      <Interval>PT1M</Interval>
      <Count>999</Count>
    </RestartOnFailure>
    <Enabled>true</Enabled>
    <Hidden>false</Hidden>
  </Settings>
  <Actions Context="Author">
    <Exec>
      <Command>%s</Command>
      <Arguments>%s</Arguments>
    </Exec>
  </Actions>
</Task>
`, esc(m.describe(s.Stack)), by, removes, esc(m.User), esc(m.User), esc(program), esc(args))
	return b.Bytes(), nil
}

// utf16LE is what schtasks reads a task definition as: UTF-16 with a byte order mark.
func utf16LE(text []byte) []byte {
	units := utf16.Encode([]rune(string(text)))
	out := make([]byte, 2, 2+2*len(units))
	out[0], out[1] = 0xFF, 0xFE
	for _, u := range units {
		out = binary.LittleEndian.AppendUint16(out, u)
	}
	return out
}

// installWindows writes the task's files and (re)starts it.
func (m Manager) installWindows(ctx context.Context, s Spec, task []byte) error {
	if !m.Host {
		env, err := FormatEnv(s.Env)
		if err != nil {
			return err
		}
		if err := private.WriteFile(m.EnvPath(s.Stack), env); err != nil {
			return fmt.Errorf("service: %w", err)
		}
	}
	path, name := m.Path(s.Stack), m.windowsTaskName(s.Stack)
	if err := private.WriteFile(path, utf16LE(task)); err != nil {
		return fmt.Errorf("service: %w", err)
	}
	_, _ = m.Run(ctx, "schtasks", "/End", "/TN", name) // not running is fine
	// /F replaces a task of the same name, so that the new binary and settings apply.
	for _, args := range [][]string{{"/Create", "/TN", name, "/XML", path, "/F"}, {"/Run", "/TN", name}} {
		if err := m.run(ctx, "schtasks", args...); err != nil {
			return err
		}
	}
	return nil
}

// removeWindows stops the task and deletes it and its files.
func (m Manager) removeWindows(ctx context.Context, stack string) error {
	_, _ = m.Run(ctx, "schtasks", "/End", "/TN", m.windowsTaskName(stack)) // not running is fine
	return m.deleteTask(ctx, stack)
}

// deleteTask deletes the task and its files. A task that runs goes on.
func (m Manager) deleteTask(ctx context.Context, stack string) error {
	name := m.windowsTaskName(stack)
	if err := m.run(ctx, "schtasks", "/Delete", "/TN", name, "/F"); err != nil {
		// A task someone deleted in Task Scheduler is gone already: that is
		// what we want, so only an error that leaves it there is one.
		if _, qerr := m.Run(ctx, "schtasks", "/Query", "/TN", name); qerr == nil {
			return err
		}
	}
	files := []string{m.Path(stack)}
	if !m.Host {
		files = append(files, m.EnvPath(stack))
	}
	for _, p := range files {
		if err := os.Remove(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("service: %w", err)
		}
	}
	return nil
}

// runningWindows asks Task Scheduler for the task's state. schtasks words it in the
// person's language; Get-ScheduledTask gives the state's name, "Running".
func (m Manager) runningWindows(ctx context.Context, stack string) bool {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	script := "(Get-ScheduledTask -TaskPath '\\" + taskFolder + "' -TaskName '" + m.task(stack) + "' -ErrorAction Stop).State"
	out, err := m.Run(ctx, "powershell", "-NoProfile", "-NonInteractive", "-Command", script)
	return err == nil && strings.TrimSpace(string(out)) == "Running"
}
