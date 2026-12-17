package ui

import (
	"fmt"
	"strings"
)

// Card is one small box of Cards: a title and a few short lines.
type Card struct {
	Title string
	Lines []string
}

// cardGap is the columns between two cards on a row.
const cardGap = 2

// Cards draws small boxes next to each other, in the compact view; a card
// that would go past the terminal's width starts a new row. Elsewhere it
// writes nothing: the plain output says the same things in sentences.
func (u *UI) Cards(cards ...Card) {
	if !u.Pretty() || len(cards) == 0 {
		return
	}
	// Every card is as tall as the tallest, so that a row's boxes line up.
	height := 0
	for _, c := range cards {
		height = max(height, len(c.Lines))
	}
	padded := make([]Card, len(cards))
	for i, c := range cards {
		c.Lines = append(append([]string{}, c.Lines...), make([]string, height-len(c.Lines))...)
		padded[i] = c
	}
	cards = padded
	u.mu.Lock()
	defer u.mu.Unlock()
	limit := 0 // the columns a row may take, after its two-column indent
	if u.env.Width > 0 {
		limit = max(u.env.Width-4, 24)
	}
	var row [][]string
	used := 0
	flush := func() {
		if len(row) == 0 {
			return
		}
		height := 0
		for _, c := range row {
			height = max(height, len(c))
		}
		for i := 0; i < height; i++ {
			var b strings.Builder
			b.WriteString("  ")
			for j, c := range row {
				if j > 0 {
					b.WriteString(strings.Repeat(" ", cardGap))
				}
				b.WriteString(c[i])
			}
			fmt.Fprintln(u.out, b.String())
		}
		row, used = nil, 0
	}
	for _, c := range cards {
		drawn := u.drawCard(c, limit)
		w := visibleLen(drawn[0])
		if len(row) > 0 && limit > 0 && used+cardGap+w > limit {
			flush()
		}
		if len(row) > 0 {
			used += cardGap
		}
		row, used = append(row, drawn), used+w
	}
	flush()
}

// drawCard returns the lines of one card, all of the same width. A line that
// is wider than limit is cut with an ellipsis.
func (u *UI) drawCard(c Card, limit int) []string {
	inner := visibleLen(c.Title) + 2
	for _, l := range c.Lines {
		inner = max(inner, visibleLen(l))
	}
	if limit > 0 {
		inner = min(inner, limit-4)
	}
	edge := func(s string) string { return u.Accent(s) }
	title := c.Title
	if visibleLen(title)+2 > inner {
		title = cut(title, inner-2)
	}
	out := []string{edge("╭─") + " " + u.Bold(title) + " " + edge(strings.Repeat("─", max(inner-visibleLen(title)-1, 0))+"╮")}
	for _, l := range c.Lines {
		if visibleLen(l) > inner {
			l = cut(l, inner)
		}
		out = append(out, edge("│")+" "+l+strings.Repeat(" ", max(inner-visibleLen(l), 0))+" "+edge("│"))
	}
	return append(out, edge("╰"+strings.Repeat("─", inner+2)+"╯"))
}

// cut shortens a plain line to width columns, ending it with an ellipsis. A
// line with colour codes is kept whole.
func cut(s string, width int) string {
	if width <= 0 || visibleLen(s) <= width || strings.Contains(s, "\x1b") {
		return s
	}
	r := []rune(s)
	return string(r[:max(width-1, 0)]) + "…"
}
