//go:build windows

// Command vramless-app is what the Start menu's "Vramless" runs: it starts
// `vramless app`, which is next to it, without a console window. vramless itself
// is a console program, so Windows would flash a black window for it.
//
// The installer (packaging/windows) also has it add the folder to the person's
// PATH (--installed), and undo that and the gateway's task (--uninstalling). The
// tasks that start at sign-in run vramless through it too (--service).
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"github.com/momoElbn/vramless/internal/service"
)

func main() {
	if len(os.Args) > 2 && os.Args[1] == service.StarterFlag {
		exe, err := os.Executable()
		if err != nil {
			os.Exit(1)
		}
		os.Exit(serve(filepath.Join(filepath.Dir(exe), "vramless.exe"), os.Args[2:])) // no dialog: nobody started it by hand
	}
	if err := run(os.Args[1:]); err != nil {
		text, _ := windows.UTF16PtrFromString(err.Error()) // nil shows an empty dialog
		title, _ := windows.UTF16PtrFromString("Vramless")
		_, _ = windows.MessageBox(0, text, title, windows.MB_OK|windows.MB_ICONERROR)
		os.Exit(1)
	}
}

func run(args []string) error {
	exe, err := os.Executable()
	if err != nil {
		return fmt.Errorf("find this program: %w", err)
	}
	if real, err := filepath.EvalSymlinks(exe); err == nil {
		exe = real
	}
	dir := filepath.Dir(exe)
	switch {
	case len(args) == 1 && args[0] == "--installed":
		return editPath(func(path string) string { return withDir(path, dir) })
	case len(args) == 1 && args[0] == "--uninstalling":
		removeGateways()
		return editPath(func(path string) string { return withoutDir(path, dir) })
	case len(args) == 2 && args[0] == "--after": // an update of the app from inside it
		waitFor(strings.Split(args[1], ","))
	case len(args) > 0:
		return errors.New("this program takes no arguments: use vramless in a terminal")
	}
	cmd := exec.Command(filepath.Join(dir, "vramless.exe"), "app", "--background") //nolint:gosec,noctx // G204: the program next to this one, which outlives it
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("Vramless isn't complete, install it again: %w", err) //nolint:staticcheck,revive // ST1005: a dialog's text
	}
	return cmd.Process.Release()
}

// serve runs program, which is vramless, and returns its exit code. When Task Scheduler ends
// this program, vramless ends with it. What vramless started goes on, as it does
// when the task runs vramless itself: an update opens the new version that way.
func serve(program string, args []string) int {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return 1
	}
	defer func() { _ = windows.CloseHandle(job) }()
	limits := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{BasicLimitInformation: windows.JOBOBJECT_BASIC_LIMIT_INFORMATION{
		LimitFlags: windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE | windows.JOB_OBJECT_LIMIT_SILENT_BREAKAWAY_OK,
	}}
	if _, err := windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&limits)), uint32(unsafe.Sizeof(limits))); err != nil {
		return 1
	}
	cmd := exec.Command(program, args...) //nolint:gosec,noctx // G204: the program next to this one
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW}
	if err := cmd.Start(); err != nil {
		return 1
	}
	err = errors.New("not in the job")
	if h, herr := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(cmd.Process.Pid)); herr == nil { //nolint:gosec // G115: a process ID fits in 32 bits
		err = windows.AssignProcessToJobObject(job, h)
		_ = windows.CloseHandle(h)
	}
	if err != nil { // the task couldn't end it
		_ = cmd.Process.Kill()
	}
	_ = cmd.Wait() // the exit code says it
	return cmd.ProcessState.ExitCode()
}

// waitFor waits until the programs with these process ids have ended, 30 s at most.
func waitFor(pids []string) {
	deadline := time.Now().Add(30 * time.Second)
	for _, p := range pids {
		id, err := strconv.ParseUint(p, 10, 32)
		if err != nil {
			continue
		}
		h, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(id))
		if err != nil {
			continue // it has ended
		}
		_, _ = windows.WaitForSingleObject(h, uint32(max(time.Until(deadline), 0).Milliseconds())) //nolint:gosec // G115: at most 30,000
		_ = windows.CloseHandle(h)
	}
}

// removeGateways ends the gateways and their Scheduled Tasks, as `vramless down`
// does, and the one of `vramless host`: they run the program that is being removed. One that is left behind
// can't start, and does no harm.
func removeGateways() {
	home, err := os.UserHomeDir()
	if err != nil {
		return
	}
	m := service.Manager{GOOS: "windows", Home: home, Run: func(ctx context.Context, name string, args ...string) ([]byte, error) {
		cmd := exec.CommandContext(ctx, name, args...)
		cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW}
		return cmd.CombinedOutput()
	}}
	stacks, _ := os.ReadDir(filepath.Join(home, ".vramless", "stacks")) // none: no gateways
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	for _, s := range stacks {
		if m.Installed(s.Name()) {
			_ = m.Remove(ctx, s.Name())
		}
	}
	m.Host = true // `vramless host`, for the person's other computers
	_ = m.Remove(ctx, "")
}

// editPath changes the person's own Path in the registry. It keeps the value's
// type: a Path with %VARIABLES% in it stops working as a plain string.
func editPath(edit func(string) string) error {
	key, _, err := registry.CreateKey(registry.CURRENT_USER, "Environment", registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return fmt.Errorf("read your PATH: %w", err)
	}
	defer key.Close()
	old, kind, err := key.GetStringValue("Path")
	if err != nil && !errors.Is(err, registry.ErrNotExist) {
		return fmt.Errorf("read your PATH: %w", err)
	}
	path := edit(old)
	if path == old {
		return nil
	}
	if kind == registry.SZ {
		err = key.SetStringValue("Path", path)
	} else {
		err = key.SetExpandStringValue("Path", path)
	}
	if err != nil {
		return fmt.Errorf("change your PATH: %w", err)
	}
	// New terminals read it once Explorer knows.
	const broadcast, settingChange, abortIfHung = 0xffff, 0x001A, 0x0002
	name, _ := windows.UTF16PtrFromString("Environment")
	_, _, _ = windows.NewLazySystemDLL("user32.dll").NewProc("SendMessageTimeoutW").Call(
		broadcast, settingChange, 0, uintptr(unsafe.Pointer(name)), abortIfHung, 5000, 0)
	return nil
}

func same(entry, dir string) bool {
	return strings.EqualFold(strings.TrimRight(strings.Trim(entry, `" `), `\`), strings.TrimRight(dir, `\`))
}

// withDir is a Path with dir at its end, unless it has it already.
func withDir(path, dir string) string {
	for _, entry := range strings.Split(path, ";") {
		if same(entry, dir) {
			return path
		}
	}
	if path == "" || strings.HasSuffix(path, ";") {
		return path + dir
	}
	return path + ";" + dir
}

// withoutDir is a Path without dir. The rest stays as it is.
func withoutDir(path, dir string) string {
	var kept []string
	for _, entry := range strings.Split(path, ";") {
		if !same(entry, dir) {
			kept = append(kept, entry)
		}
	}
	return strings.Join(kept, ";")
}
