package ui

import (
	"fmt"
	"io"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	dimCode  = "\x1b[2m"
	boldCode = "\x1b[1m"
	// clearLine returns to the line's start and clears it.
	clearLine = "\r\x1b[K"
	// tick is how often a running step redraws its spinner and clock.
	tick = 100 * time.Millisecond
	// showElapsed is how long a step must take before its time is shown.
	showElapsed = 2 * time.Second
	// stepBar is the width of a running step's progress bar.
	stepBar = 20
)

// Pretty reports whether the output gets the compact view: steps that redraw
// in place, with the details left out. That is a UTF-8 terminal, unless
// verbose asked for every detail.
func (u *UI) Pretty() bool { return u.env.Terminal && u.env.UTF8 && !u.verbose }

// SetVerbose makes the UI print every detail as plain lines, on a terminal
// too.
func (u *UI) SetVerbose(v bool) { u.verbose = v }

// SetClock replaces time.Now, for tests.
func (u *UI) SetClock(now func() time.Time) { u.now = now }

// Dim writes s faint, when there is colour.
func (u *UI) Dim(s string) string { return u.style(dimCode, s) }

// Bold writes s bold, when there is colour.
func (u *UI) Bold(s string) string { return u.style(boldCode, s) }

func (u *UI) style(code, s string) string {
	if u.env.Colour == NoColour || s == "" {
		return s
	}
	return code + s + reset
}

// Header is the compact headline of a command: the name in the accent, then
// what it works on. Only the compact view has it.
func (u *UI) Header(parts ...string) {
	if !u.Pretty() {
		return
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	fmt.Fprintf(u.out, "\n  %s  %s\n\n", u.Accent(u.Bold("vramless")), u.Dim(strings.Join(parts, "  ·  ")))
}

// Detailf writes a line that only a pipe, a log or --verbose gets: what the
// compact view leaves out.
func (u *UI) Detailf(format string, args ...any) {
	if u.Pretty() {
		return
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	fmt.Fprintf(u.out, format+"\n", args...)
}

// Details is where text for Detailf goes: the output, or nowhere in the
// compact view.
func (u *UI) Details() io.Writer {
	if u.Pretty() {
		return io.Discard
	}
	return u.out
}

// Notef writes a line everyone gets; it is faint in the compact view.
func (u *UI) Notef(format string, args ...any) {
	u.print(func() {
		if u.Pretty() {
			// Blank lines before the note stay blank, without the indent.
			text := fmt.Sprintf(format, args...)
			trimmed := strings.TrimLeft(text, "\n")
			fmt.Fprintf(u.out, "%s  %s\n", text[:len(text)-len(trimmed)], u.Dim(trimmed))
			return
		}
		fmt.Fprintf(u.out, format+"\n", args...)
	})
}

// Donef writes something that is done: a check mark in the compact view, the
// plain sentence elsewhere.
func (u *UI) Donef(format string, args ...any) {
	u.print(func() {
		if u.Pretty() {
			fmt.Fprintf(u.out, "  %s %s\n", u.Accent("✓"), fmt.Sprintf(format, args...))
			return
		}
		fmt.Fprintf(u.out, format+"\n", args...)
	})
}

// Alertf writes a problem that doesn't stop the command. A running step is
// redrawn under it.
func (u *UI) Alertf(format string, args ...any) {
	u.print(func() {
		if u.Pretty() {
			fmt.Fprintf(u.out, "  %s %s\n", u.Bold("!"), fmt.Sprintf(format, args...))
			return
		}
		fmt.Fprintf(u.out, "  "+format+"\n", args...)
	})
}

// print writes above the running step, if there is one, and redraws it.
func (u *UI) print(write func()) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.active != nil && u.Pretty() {
		fmt.Fprint(u.out, clearLine)
	}
	write()
	if u.active != nil && u.Pretty() {
		u.active.draw()
	}
}

// Box writes lines in a frame with a title, in the compact view; elsewhere
// the title and the lines, indented.
func (u *UI) Box(title string, lines ...string) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if !u.Pretty() {
		fmt.Fprintf(u.out, "%s:\n", title)
		for _, l := range lines {
			fmt.Fprintf(u.out, "  %s\n", l)
		}
		return
	}
	limit := 0 // the widest inner part, from the terminal
	if u.env.Width > 0 {
		limit = max(u.env.Width-6, 24)
	}
	var wrapped []string
	for _, l := range lines {
		wrapped = append(wrapped, wrap(l, limit-4)...)
	}
	lines = wrapped
	inner := visibleLen(title) + 4
	for _, l := range lines {
		inner = max(inner, visibleLen(l)+4)
	}
	// A table's row is kept whole, as wrapping would squeeze its columns, and
	// the box grows to hold it.
	if limit > 0 && !hasTable(lines, limit-4) {
		inner = min(inner, limit)
	}
	edge := func(s string) string { return u.Accent(s) }
	fmt.Fprintf(u.out, "  %s %s %s\n", edge("╭─"), u.Bold(title), edge(strings.Repeat("─", max(inner-visibleLen(title)-3, 1))+"╮"))
	for _, l := range append(append([]string{""}, lines...), "") {
		pad := max(inner-visibleLen(l)-2, 0)
		fmt.Fprintf(u.out, "  %s  %s%s%s\n", edge("│"), l, strings.Repeat(" ", pad), edge("│"))
	}
	fmt.Fprintf(u.out, "  %s\n", edge("╰"+strings.Repeat("─", inner)+"╯"))
}

// Stop ends the running step, if there is one, as failed: a command that
// returns early leaves no spinner behind.
func (u *UI) Stop() {
	u.mu.Lock()
	s := u.active
	u.mu.Unlock()
	if s != nil {
		s.Fail("")
	}
}

// isTableRow is a line with columns: two spaces inside it, after its text
// starts.
func isTableRow(line string) bool {
	return strings.Contains(strings.TrimLeft(line, " "), "  ")
}

// hasTable reports whether a line wider than width is a table row.
func hasTable(lines []string, width int) bool {
	for _, l := range lines {
		if visibleLen(l) > width && isTableRow(l) {
			return true
		}
	}
	return false
}

// wrap breaks a line at spaces so that none is wider than width; width 0
// keeps it whole. A line with colour codes is kept whole too.
func wrap(line string, width int) []string {
	if width <= 0 || visibleLen(line) <= width || strings.Contains(line, "\x1b") || isTableRow(line) {
		return []string{line}
	}
	var out []string
	cur := ""
	for _, w := range strings.Fields(line) {
		switch {
		case cur == "":
			cur = w
		case len([]rune(cur))+1+len([]rune(w)) <= width:
			cur += " " + w
		default:
			out = append(out, cur)
			cur = w
		}
	}
	return append(out, cur)
}

// Step is one thing a command does that takes a while. In the compact view it
// is one line with a spinner, which turns into a check mark; elsewhere it is
// a line when it starts and one when it ends.
type Step struct {
	u      *UI
	title  string
	start  time.Time
	detail string
	label  string // what the progress counts
	done   int64
	total  int64
	// from and first are when the progress was first seen, and how far it
	// was then: the rate counts from there.
	from  time.Time
	first int64
	frame int
	plain *Bar // the progress without a terminal
	stop  chan struct{}
	ended chan struct{}
	once  sync.Once
}

// Step starts a step called title ("Creating the AWS setup"). Only one runs
// at a time.
func (u *UI) Step(title string) *Step {
	s := &Step{u: u, title: title, start: u.clock()}
	if !u.Pretty() {
		u.mu.Lock()
		switch {
		case title == "": // a step only the compact view shows
		case strings.HasSuffix(title, ".") || strings.HasSuffix(title, "…") || strings.HasSuffix(title, ":"):
			fmt.Fprintln(u.out, title)
		default:
			fmt.Fprintf(u.out, "%s...\n", title)
		}
		u.mu.Unlock()
		return s
	}
	s.stop, s.ended = make(chan struct{}), make(chan struct{})
	u.mu.Lock()
	u.active = s
	s.draw()
	u.mu.Unlock()
	go s.spin()
	return s
}

func (s *Step) spin() {
	defer close(s.ended)
	t := time.NewTicker(tick)
	defer t.Stop()
	for {
		select {
		case <-s.stop:
			return
		case <-t.C:
			s.u.mu.Lock()
			s.frame++
			s.draw()
			s.u.mu.Unlock()
		}
	}
}

// Detail says what the step is on, after its title ("m7i.xlarge · ca-central-1a").
// Only the compact view shows it.
func (s *Step) Detail(text string) {
	if !s.u.Pretty() {
		return
	}
	s.u.mu.Lock()
	defer s.u.mu.Unlock()
	s.detail, s.total = text, 0
	s.draw()
}

// Progress shows done of total bytes of the job called label ("copying the
// weights"): a bar in the compact view, a line every ten percent elsewhere.
func (s *Step) Progress(label string, done, total int64) {
	if total <= 0 {
		return
	}
	if !s.u.Pretty() {
		if s.plain == nil || s.plain.label != label {
			s.plain = NewBar(s.u.out, Env{}, s.u.clock, label)
		}
		s.u.mu.Lock()
		defer s.u.mu.Unlock()
		s.plain.Update(done, total)
		return
	}
	s.u.mu.Lock()
	defer s.u.mu.Unlock()
	if s.label != label || s.total == 0 {
		s.label, s.from, s.first = label, s.u.clock(), done
	}
	s.detail, s.done, s.total = "", min(max(done, 0), total), total
	s.draw()
}

// Done ends the step with what came of it; "" says the title again.
func (s *Step) Done(result string) { s.end("✓", result, true) }

// Fail ends the step with what went wrong.
func (s *Step) Fail(result string) { s.end("✗", result, true) }

// Hide ends a step that turned out not to matter: the compact view takes its
// line away, and a plain output says nothing more.
func (s *Step) Hide() { s.end("", "", false) }

func (s *Step) end(mark, result string, keep bool) {
	s.once.Do(func() {
		u := s.u
		if !u.Pretty() {
			if keep && result != "" {
				u.mu.Lock()
				fmt.Fprintln(u.out, result)
				u.mu.Unlock()
			}
			return
		}
		close(s.stop)
		<-s.ended
		u.mu.Lock()
		defer u.mu.Unlock()
		u.active = nil
		fmt.Fprint(u.out, clearLine)
		if !keep {
			return
		}
		if result == "" {
			result = s.title
		}
		if mark == "✓" {
			mark = u.Accent(mark)
		} else {
			mark = u.Bold(mark)
		}
		line := fmt.Sprintf("  %s %s", mark, result)
		if el := u.clock().Sub(s.start); el >= showElapsed {
			line += "  " + u.Dim(Duration(el))
		}
		fmt.Fprintln(u.out, line)
	})
}

// draw writes the step's line. The caller holds u.mu.
func (s *Step) draw() {
	u := s.u
	parts := []string{s.title}
	width := 2 + 2 + visibleLen(s.title)
	switch {
	case s.total > 0:
		pct := int(s.done * 100 / s.total)
		fill := int(s.done * stepBar / s.total)
		bar := u.Accent(strings.Repeat("━", fill))
		if fill < stepBar {
			bar += u.Dim(strings.Repeat("━", stepBar-fill))
		}
		text := fmt.Sprintf("%3d%%  %s of %s", pct, Size(s.done), Size(s.total))
		if el := u.clock().Sub(s.from); el >= rateAfter && s.done > s.first && s.done < s.total {
			rate := float64(s.done-s.first) / el.Seconds()
			left := time.Duration(float64(s.total-s.done) / rate * float64(time.Second))
			text += fmt.Sprintf(" · %s/s · %s left", Size(int64(rate)), Duration(left))
		}
		parts = append(parts, u.Dim(s.label), bar, text)
		width += 2 + len(s.label) + 2 + stepBar + 2 + len(text)
	case s.detail != "":
		parts = append(parts, u.Dim(s.detail))
		width += 2 + visibleLen(s.detail)
	}
	if el := u.clock().Sub(s.start); el >= showElapsed {
		clock := Duration(el)
		if u.env.Width == 0 || width+2+len(clock) < u.env.Width {
			parts = append(parts, u.Dim(clock))
		}
	}
	spinner := u.Accent(frames[s.frame%len(frames)])
	line := "  " + spinner + " " + strings.Join(parts, "  ")
	if u.env.Width > 0 && width >= u.env.Width {
		// Too long for the terminal: the title alone, so that the line
		// never wraps and the redraw stays on one line.
		line = "  " + spinner + " " + truncate(s.title, u.env.Width-6)
	}
	fmt.Fprint(u.out, clearLine+line)
}

// Duration writes d the way a person reads it: 42s, 3m 05s, 1h 02m.
func Duration(d time.Duration) string {
	d = d.Round(time.Second)
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%dm %02ds", int(d.Minutes()), int(d.Seconds())%60)
	}
	return fmt.Sprintf("%dh %02dm", int(d.Hours()), int(d.Minutes())%60)
}

func truncate(s string, n int) string {
	if n <= 1 || utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return string(r[:n-1]) + "…"
}

// visibleLen is the columns s takes, without its colour codes.
func visibleLen(s string) int {
	n, esc := 0, false
	for _, r := range s {
		switch {
		case esc:
			if r >= '@' && r <= '~' && r != '[' {
				esc = false
			}
		case r == '\x1b':
			esc = true
		case wide(r):
			n += 2
		default:
			n++
		}
	}
	return n
}

// wide reports whether a terminal draws r two cells wide: the emoji Vramless
// prints, such as the circles of vramless models.
func wide(r rune) bool { return r >= 0x1F300 && r <= 0x1FAFF }
