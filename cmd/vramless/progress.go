package main

import (
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"golang.org/x/term"

	"github.com/momoElbn/vramless/internal/agent"
)

const (
	barWidth = 24
	// A rate and a time left are shown once the copy has run this long, and
	// not before: the first seconds say nothing about the rest.
	rateAfter = 10 * time.Second
	// Without a terminal, a line is printed each time this many percent are
	// done.
	linePercent = 10
)

// weightsBar shows how far the copy of the model's weights has got, from the
// agent's /healthz. On a terminal it is one line that redraws; elsewhere,
// such as a log file or a pipe, it is a line for every ten percent. Phase 8B
// moves it into internal/ui.
type weightsBar struct {
	out io.Writer
	tty bool
	now func() time.Time

	started time.Time
	first   int64 // bytes copied when it was first seen
	drawn   bool  // a bar is on the current line
	printed int   // the last percent printed without a terminal; -1 before any
}

func newWeightsBar(out io.Writer, now func() time.Time) *weightsBar {
	f, ok := out.(*os.File)
	return &weightsBar{out: out, tty: ok && term.IsTerminal(int(f.Fd())), now: now, printed: -1}
}

// update shows p.
func (b *weightsBar) update(p agent.Progress) {
	if p.Total <= 0 {
		return
	}
	copied := min(max(p.Copied, 0), p.Total)
	pct := int(copied * 100 / p.Total)
	if b.started.IsZero() {
		b.started, b.first = b.now(), copied
	}
	if !b.tty {
		if b.printed < 0 || pct/linePercent > b.printed/linePercent {
			fmt.Fprintf(b.out, "  copying the weights: %d%% (%s of %s)\n", pct, size(copied), size(p.Total))
			b.printed = pct
		}
		return
	}
	fill := int(copied * barWidth / p.Total)
	bar := strings.Repeat("=", fill)
	if fill < barWidth {
		bar += ">" + strings.Repeat(" ", barWidth-fill-1)
	}
	line := fmt.Sprintf("  Copying the weights [%s] %3d%%  %s of %s", bar, pct, size(copied), size(p.Total))
	if el := b.now().Sub(b.started); el >= rateAfter && copied > b.first {
		rate := float64(copied-b.first) / el.Seconds()
		line += fmt.Sprintf("  %s/s", size(int64(rate)))
		if left := time.Duration(float64(p.Total-copied) / rate * float64(time.Second)); copied < p.Total {
			line += "  ~" + left.Round(time.Second).String() + " left"
		}
	}
	// \r returns to the line's start; \x1b[K clears what a longer line left.
	fmt.Fprintf(b.out, "\r%s\x1b[K", line)
	b.drawn = true
}

// finish ends the bar's line, so that whatever is printed next starts a new
// one.
func (b *weightsBar) finish() {
	if b.drawn {
		fmt.Fprintln(b.out)
		b.drawn = false
	}
}

// size writes bytes in binary units.
func size(n int64) string {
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
