//go:build windows

package e2e

import (
	"os/exec"
	"syscall"

	"golang.org/x/sys/windows"
)

// stopLikeCtrlC makes cancelling cmd's context do what Ctrl-C does: Windows can't
// send os.Interrupt to another process, so cmd gets its own process group and a
// Ctrl-Break, which Go's signal package reports as an interrupt. If that fails
// the process is killed.
func stopLikeCtrlC(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NEW_PROCESS_GROUP}
	cmd.Cancel = func() error {
		if err := windows.GenerateConsoleCtrlEvent(windows.CTRL_BREAK_EVENT, uint32(cmd.Process.Pid)); err != nil { //nolint:gosec // G115: a process ID fits in 32 bits
			return cmd.Process.Kill()
		}
		return nil
	}
}
