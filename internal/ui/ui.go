package ui

import (
	"fmt"
	"io"
	"strings"
	"sync"
	"time"
)

const reset = "\x1b[0m"

// banner is the headline (PLAN.md, Contracts: CLI output).
var banner = []string{
	"██╗   ██╗██████╗  █████╗ ███╗   ███╗██╗     ███████╗███████╗███████╗",
	"██║   ██║██╔══██╗██╔══██╗████╗ ████║██║     ██╔════╝██╔════╝██╔════╝",
	"██║   ██║██████╔╝███████║██╔████╔██║██║     █████╗  ███████╗███████╗",
	"╚██╗ ██╔╝██╔══██╗██╔══██║██║╚██╔╝██║██║     ██╔══╝  ╚════██║╚════██║",
	" ╚████╔╝ ██║  ██║██║  ██║██║ ╚═╝ ██║███████╗███████╗███████║███████║",
	"  ╚═══╝  ╚═╝  ╚═╝╚═╝  ╚═╝╚═╝     ╚═╝╚══════╝╚══════╝╚══════╝╚══════╝",
}

const tagline = "Big models, your cloud, zero idle cost."

// bannerWidth is the columns the banner needs.
var bannerWidth = func() int {
	w := 0
	for _, l := range banner {
		w = max(w, len([]rune(l)))
	}
	return w
}()

// UI writes to one output.
type UI struct {
	out     io.Writer
	env     Env
	verbose bool
	now     func() time.Time

	mu     sync.Mutex // one line at a time, and the running step's redraw
	active *Step      // the step whose line redraws, in the compact view
}

// New returns a UI for out, which env describes.
func New(out io.Writer, env Env) *UI { return &UI{out: out, env: env} }

func (u *UI) clock() time.Time {
	if u.now != nil {
		return u.now()
	}
	return time.Now()
}

// Env returns what the UI knows about its output.
func (u *UI) Env() Env { return u.env }

// Accent writes s in the accent colour; s unchanged without colour.
func (u *UI) Accent(s string) string {
	code := accentCode(u.env.Colour)
	if code == "" {
		return s
	}
	return code + s + reset
}

// Headline writes the headline: the banner on a terminal that is wide enough
// and speaks UTF-8, one plain line on any other terminal, and nothing at all
// when the output isn't a terminal. It is for the person, so it never goes to
// a pipe, a --json output or a log.
func (u *UI) Headline(version string) {
	if !u.env.Terminal {
		return
	}
	fmt.Fprintln(u.out) // a blank line between the prompt and the headline
	if !u.env.UTF8 || u.env.Width < bannerWidth {
		fmt.Fprintf(u.out, "Vramless: %s %s\n\n", strings.ToLower(tagline[:1])+tagline[1:], version)
		return
	}
	for _, l := range banner {
		fmt.Fprintln(u.out, u.Accent(l))
	}
	// The version ends at the banner's right edge.
	line := "  " + tagline
	gap := max(bannerWidth-len([]rune(line))-len([]rune(version)), 2)
	fmt.Fprintln(u.out, u.Accent(line+strings.Repeat(" ", gap)+version))
	fmt.Fprintln(u.out) // a blank line between the headline and what follows
}

// Linef writes one line.
func (u *UI) Linef(format string, args ...any) {
	u.print(func() { fmt.Fprintf(u.out, format+"\n", args...) })
}

// marks says how a result starts. A pipe, a log file and a terminal that
// can't show the symbols get the words in the columns the commands have always
// printed; a UTF-8 terminal gets a check, an exclamation mark or a cross.
func (u *UI) marks() (ok, warn, fail, indent string) {
	if u.env.Terminal && u.env.UTF8 {
		return "  " + u.Accent("✓") + " ", "  ! ", "  ✗ ", "    "
	}
	return "  ok    ", "  warn  ", "  FAIL  ", "        "
}

// capital starts s with a capital, as a line of the compact view does.
func capital(s string) string {
	if s == "" || strings.HasPrefix(s, "opencode") { // a name written in lower case
		return s
	}
	r := []rune(s)
	return strings.ToUpper(string(r[0])) + string(r[1:])
}

// Pass writes the result of a check that passed.
func (u *UI) Pass(name, detail string) {
	ok, _, _, _ := u.marks()
	if u.Pretty() {
		name = capital(name)
	}
	u.print(func() {
		if u.Pretty() {
			fmt.Fprintf(u.out, "%s%s  %s\n", ok, name, u.Dim(detail))
			return
		}
		fmt.Fprintf(u.out, "%s%s: %s\n", ok, name, detail)
	})
}

// Warn writes a problem that doesn't stop the command.
func (u *UI) Warn(name, problem, fix string) {
	_, warn, _, indent := u.marks()
	if u.Pretty() {
		name = capital(name)
	}
	u.print(func() {
		if u.Pretty() {
			fmt.Fprintf(u.out, "%s%s: %s\n%s%s\n", u.Bold(warn), name, problem, indent, u.Dim("→ "+fix))
			return
		}
		fmt.Fprintf(u.out, "%s%s: %s\n%s%s\n", warn, name, problem, indent, fix)
	})
}

// Fail writes a problem that does, and what to do about it. An empty name
// leaves the problem on its own.
func (u *UI) Fail(name, problem, fix string) {
	_, _, fail, indent := u.marks()
	if name != "" {
		problem = name + ": " + problem
	}
	if u.Pretty() {
		problem = capital(problem)
	}
	u.print(func() {
		if u.Pretty() {
			fmt.Fprintf(u.out, "%s%s\n%s%s\n", u.Bold(fail), problem, indent, "→ "+fix)
			return
		}
		fmt.Fprintf(u.out, "%s%s\n%sFix: %s\n", fail, problem, indent, fix)
	})
}

var frames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

// Spin says what a long step is doing and returns the function that says how
// it ended: a Step, for the callers that need no more.
func (u *UI) Spin(doing string) (done func(result string)) {
	s := u.Step(doing)
	return s.Done
}
