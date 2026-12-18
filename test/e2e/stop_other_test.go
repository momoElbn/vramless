//go:build !windows

package e2e

import (
	"os"
	"os/exec"
)

// stopLikeCtrlC makes cancelling cmd's context send it SIGINT, as Ctrl-C does.
func stopLikeCtrlC(cmd *exec.Cmd) {
	cmd.Cancel = func() error { return cmd.Process.Signal(os.Interrupt) }
}
