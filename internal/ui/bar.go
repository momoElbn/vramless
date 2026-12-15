package ui

import (
	"fmt"
	"io"
	"strings"
	"time"
)

const (
	barWidth = 24
	// A rate and a time left are shown once the work has run this long, and
	// not before: the first seconds say nothing about the rest.
	rateAfter = 10 * time.Second
	// Without a terminal, a line is printed each time this many percent are
	// done.
	linePercent = 10
)

// Bar shows how far a long job has got, from the bytes done of the total. On a
// terminal it is one line that redraws; elsewhere, such as a log file or a
// pipe, it is a line for every ten percent.
type Bar struct {
	out   io.Writer
	env   Env
	now   func() time.Time
	label string

	started time.Time
	first   int64 // bytes done when it was first seen
	drawn   bool  // a bar is on the current line
	printed int   // the last percent printed without a terminal; -1 before any
}

// NewBar returns a Bar for the job called label ("copying the weights").
func NewBar(out io.Writer, env Env, now func() time.Time, label string) *Bar {
	return &Bar{out: out, env: env, now: now, label: label, printed: -1}
}

// Update shows done of total.
func (b *Bar) Update(done, total int64) {
	if total <= 0 {
		return
	}
	done = min(max(done, 0), total)
	pct := int(done * 100 / total)
	if b.started.IsZero() {
		b.started, b.first = b.now(), done
	}
	if !b.env.Terminal {
		if b.printed < 0 || pct/linePercent > b.printed/linePercent {
			fmt.Fprintf(b.out, "  %s: %d%% (%s of %s)\n", b.label, pct, Size(done), Size(total))
			b.printed = pct
		}
		return
	}
	fill := int(done * barWidth / total)
	bar := strings.Repeat("=", fill)
	if fill < barWidth {
		bar += ">" + strings.Repeat(" ", barWidth-fill-1)
	}
	label := strings.ToUpper(b.label[:1]) + b.label[1:]
	line := fmt.Sprintf("  %s [%s] %3d%%  %s of %s", label, bar, pct, Size(done), Size(total))
	if el := b.now().Sub(b.started); el >= rateAfter && done > b.first {
		rate := float64(done-b.first) / el.Seconds()
		line += fmt.Sprintf("  %s/s", Size(int64(rate)))
		if left := time.Duration(float64(total-done) / rate * float64(time.Second)); done < total {
			line += "  ~" + left.Round(time.Second).String() + " left"
		}
	}
	// \r returns to the line's start; \x1b[K clears what a longer line left.
	fmt.Fprintf(b.out, "\r%s\x1b[K", line)
	b.drawn = true
}

// Finish ends the bar's line, so that whatever is printed next starts a new
// one.
func (b *Bar) Finish() {
	if b.drawn {
		fmt.Fprintln(b.out)
		b.drawn = false
	}
}

// Size writes bytes in binary units.
func Size(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for m := n / unit; m >= unit && exp < 4; m /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", float64(n)/float64(div), "KMGTP"[exp])
}
