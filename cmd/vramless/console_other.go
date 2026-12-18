//go:build !windows

package main

// hideConsole does nothing here: launchd and systemd don't open a window.
func hideConsole() {}
