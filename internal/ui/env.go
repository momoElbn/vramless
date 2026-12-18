// Package ui is how the CLI talks to a person: the headline, step output,
// prompts and a progress bar (PLAN.md, Contracts: CLI output). Every function
// writes plain text when the output isn't a terminal, so a pipe or a log file
// never gets colour, marks that redraw or the headline.
package ui

import (
	"io"
	"os"
	"strings"

	"golang.org/x/term"
)

// Colour is how many colours the terminal shows.
type Colour int

// The colour levels, from none to 24-bit.
const (
	NoColour Colour = iota
	ANSI16
	ANSI256
	TrueColour
)

// Env describes where output goes. Detect fills it from the real terminal;
// tests write the fields they need.
type Env struct {
	// Terminal is set when the output is a terminal a person is reading.
	Terminal bool
	// Width is the terminal's columns; 0 when unknown.
	Width int
	// UTF8 is set when the terminal can show the box and check characters.
	UTF8   bool
	Colour Colour
}

// Detect looks at out and the environment. Colour is off when NO_COLOR is set
// to anything, when TERM is dumb, and when out isn't a terminal. On Windows it
// also turns on the console's escape sequences and UTF-8, which RestoreConsole
// turns back off.
func Detect(out io.Writer, getenv func(string) string) Env {
	f, ok := out.(*os.File)
	if !ok || !term.IsTerminal(int(f.Fd())) {
		return Env{}
	}
	e := Env{Terminal: true, UTF8: isUTF8(getenv)}
	if w, _, err := term.GetSize(int(f.Fd())); err == nil {
		e.Width = w
	}
	e.Colour = colourLevel(getenv)
	prepareConsole(f, &e)
	return e
}

func isUTF8(getenv func(string) string) bool {
	// The first of these that is set decides, as in the C library.
	for _, k := range []string{"LC_ALL", "LC_CTYPE", "LANG"} {
		if v := getenv(k); v != "" {
			v = strings.ToLower(v)
			return strings.Contains(v, "utf-8") || strings.Contains(v, "utf8")
		}
	}
	return false
}

func colourLevel(getenv func(string) string) Colour {
	if getenv("NO_COLOR") != "" || getenv("TERM") == "dumb" {
		return NoColour
	}
	if ct := strings.ToLower(getenv("COLORTERM")); ct == "truecolor" || ct == "24bit" {
		return TrueColour
	}
	if strings.Contains(getenv("TERM"), "256color") {
		return ANSI256
	}
	return ANSI16
}

// Accent is the one colour of the CLI: blue #1F6FEB.
var accentRGB = [3]int{0x1F, 0x6F, 0xEB}

// AccentHex is the accent colour as lipgloss and huh take it.
const AccentHex = "#1F6FEB"

// accentCode is the escape sequence that starts the accent colour at the
// terminal's level; empty for none.
func accentCode(c Colour) string {
	switch c {
	case TrueColour:
		return "\x1b[38;2;31;111;235m"
	case ANSI256:
		return "\x1b[38;5;" + itoa(nearest256(accentRGB)) + "m"
	case ANSI16:
		return "\x1b[" + itoa(nearest16(accentRGB)) + "m"
	}
	return ""
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for ; n > 0; n /= 10 {
		b = append([]byte{byte('0' + n%10)}, b...)
	}
	return string(b)
}

// nearest256 is the xterm 256-colour index closest to rgb, among the 6x6x6
// cube and the grey ramp.
func nearest256(rgb [3]int) int {
	levels := [6]int{0, 95, 135, 175, 215, 255}
	pick := func(v int) int {
		best := 0
		for i, l := range levels {
			if abs(v-l) < abs(v-levels[best]) {
				best = i
			}
		}
		return best
	}
	ri, gi, bi := pick(rgb[0]), pick(rgb[1]), pick(rgb[2])
	cube := 16 + 36*ri + 6*gi + bi
	cubeDist := dist(rgb, [3]int{levels[ri], levels[gi], levels[bi]})
	// The ramp: 24 greys from 8 to 238 in steps of 10.
	avg := (rgb[0] + rgb[1] + rgb[2]) / 3
	g := min(max((avg-8+5)/10, 0), 23)
	grey := 8 + 10*g
	if dist(rgb, [3]int{grey, grey, grey}) < cubeDist {
		return 232 + g
	}
	return cube
}

// nearest16 is the SGR code (30-37, 90-97) of the standard colour closest to
// rgb. The values are xterm's.
func nearest16(rgb [3]int) int {
	palette := [16][3]int{
		{0, 0, 0}, {205, 0, 0}, {0, 205, 0}, {205, 205, 0}, {0, 0, 238}, {205, 0, 205}, {0, 205, 205}, {229, 229, 229},
		{127, 127, 127}, {255, 0, 0}, {0, 255, 0}, {255, 255, 0}, {92, 92, 255}, {255, 0, 255}, {0, 255, 255}, {255, 255, 255},
	}
	best := 0
	for i, c := range palette {
		if dist(rgb, c) < dist(rgb, palette[best]) {
			best = i
		}
	}
	if best < 8 {
		return 30 + best
	}
	return 90 + best - 8
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

func dist(a, b [3]int) int {
	d := 0
	for i := range a {
		d += (a[i] - b[i]) * (a[i] - b[i])
	}
	return d
}
