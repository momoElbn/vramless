//go:build !windows

package ui

import "os"

// prepareConsole does nothing here: a terminal takes escape sequences and UTF-8
// as it is, and Detect reads the locale for the latter.
func prepareConsole(*os.File, *Env) {}

// RestoreConsole does nothing here; on Windows it undoes what Detect changed.
func RestoreConsole() {}
