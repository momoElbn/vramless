//go:build windows

package main

import "golang.org/x/sys/windows"

// hideConsole closes the console window that Task Scheduler opens for a program
// run at logon: the gateway has a log file, not a terminal. The window is there for
// a moment, and nothing is lost: a program that is the only one attached to a
// console takes it with it when it leaves.
func hideConsole() {
	_, _, _ = windows.NewLazySystemDLL("kernel32.dll").NewProc("FreeConsole").Call()
}
