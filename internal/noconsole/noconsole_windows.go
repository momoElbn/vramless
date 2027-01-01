// Package noconsole starts programs whose output this one reads without a
// terminal window of their own.
package noconsole

import (
	"os/exec"
	"syscall"

	"golang.org/x/sys/windows"
)

// Hide keeps cmd from opening a window. Windows opens one for a console program
// that is started by a program without a console, such as the gateway's task.
func Hide(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW}
}
