//go:build windows

package ui

import (
	"os"
	"sync"

	"golang.org/x/sys/windows"
)

// A Windows console shows neither ANSI escape sequences nor UTF-8 until it is told
// to: its output mode needs ENABLE_VIRTUAL_TERMINAL_PROCESSING, and its code page
// is the person's legacy one (437, 850...), which turns the headline's box
// characters and the check marks into noise. Both belong to the console, not to
// this process, so what was there is put back when the command ends.
// cpUTF8 is the UTF-8 code page.
const cpUTF8 = 65001

var console struct {
	sync.Mutex
	modes  map[windows.Handle]uint32 // output mode to restore, by handle
	cp     uint32                    // code page to restore
	cpSet  bool                      // cp is ours to restore
	failed bool                      // the code page can't be changed
}

// prepareConsole readies the console f is for drawing and fills e in. A console
// that can't take escape sequences gets the plain output a pipe gets.
func prepareConsole(f *os.File, e *Env) {
	console.Lock()
	defer console.Unlock()

	h := windows.Handle(f.Fd())
	var mode uint32
	if err := windows.GetConsoleMode(h, &mode); err != nil {
		*e = Env{}
		return
	}
	if mode&windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING == 0 {
		if err := windows.SetConsoleMode(h, mode|windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING); err != nil {
			*e = Env{} // before Windows 10 1511
			return
		}
		if console.modes == nil {
			console.modes = map[windows.Handle]uint32{}
		}
		console.modes[h] = mode
	}

	cp, err := windows.GetConsoleOutputCP()
	switch {
	case err != nil:
		e.UTF8 = false
	case cp == cpUTF8:
		e.UTF8 = true
	case console.failed:
		e.UTF8 = false
	default:
		if err := windows.SetConsoleOutputCP(cpUTF8); err != nil {
			console.failed = true
			e.UTF8 = false
			break
		}
		if !console.cpSet {
			console.cp, console.cpSet = cp, true
		}
		e.UTF8 = true
	}
	if os.Getenv("WT_SESSION") != "" && e.Colour == ANSI16 {
		e.Colour = TrueColour // Windows Terminal
	}
}

// RestoreConsole puts back what Detect changed in the console: its output mode and
// its code page. A command calls it when it ends.
func RestoreConsole() {
	console.Lock()
	defer console.Unlock()
	for h, mode := range console.modes {
		_ = windows.SetConsoleMode(h, mode)
	}
	console.modes = nil
	if console.cpSet {
		_ = windows.SetConsoleOutputCP(console.cp)
		console.cpSet = false
	}
}
