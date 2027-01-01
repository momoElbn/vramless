//go:build !windows

// Package noconsole starts programs whose output this one reads without a
// terminal window of their own.
package noconsole

import "os/exec"

// Hide does nothing here: only Windows opens a window for a program.
func Hide(*exec.Cmd) {}
