package ui

import (
	"bytes"
	"strings"
	"testing"
)

func cardsFor(env Env, cards ...Card) string {
	var out bytes.Buffer
	New(&out, env).Cards(cards...)
	return out.String()
}

var sampleCards = []Card{
	{Title: "Model", Lines: []string{"qwen4-35b-budget", "1M context · 4-bit IQ4_XS", "Strata"}},
	{Title: "Plan agent", Lines: []string{"Amazon Ergo 1.0", "$1.1 / $3.3 per 1M tokens", "Bedrock · US"}},
}

func TestCardsSideBySide(t *testing.T) {
	got := cardsFor(Env{Terminal: true, UTF8: true, Width: 100}, sampleCards...)
	golden(t, "cards-utf8.golden", got)
	lines := strings.Split(strings.TrimRight(got, "\n"), "\n")
	if len(lines) != 5 {
		t.Fatalf("%d lines, want the cards' 5 side by side:\n%s", len(lines), got)
	}
	for _, l := range lines {
		if n := len([]rune(l)); n != len([]rune(lines[0])) {
			t.Errorf("line %q is %d columns, the first is %d", l, n, len([]rune(lines[0])))
		}
	}
}

func TestCardsWrapOnANarrowTerminal(t *testing.T) {
	got := cardsFor(Env{Terminal: true, UTF8: true, Width: 40}, sampleCards...)
	golden(t, "cards-narrow.golden", got)
	for _, l := range strings.Split(got, "\n") {
		if n := len([]rune(l)); n > 40 {
			t.Errorf("line %q is %d columns on a 40-column terminal", l, n)
		}
	}
}

func TestCardsAreSilentOutsideTheCompactView(t *testing.T) {
	for name, env := range map[string]Env{
		"pipe":      {},
		"no UTF-8":  {Terminal: true, Width: 100},
		"no colour": {Terminal: true, UTF8: true, Colour: NoColour, Width: 100},
	} {
		got := cardsFor(env, sampleCards...)
		if name == "no colour" {
			if got == "" {
				t.Errorf("%s: nothing drawn", name)
			}
			continue
		}
		if got != "" {
			t.Errorf("%s: wrote %q", name, got)
		}
	}
	var out bytes.Buffer
	u := New(&out, Env{Terminal: true, UTF8: true, Width: 100})
	u.SetVerbose(true)
	u.Cards(sampleCards...)
	if out.Len() != 0 {
		t.Errorf("--verbose wrote %q", out.String())
	}
}

// Cards of different heights make a row of boxes of one height.
func TestCardsOfDifferentHeights(t *testing.T) {
	got := cardsFor(Env{Terminal: true, UTF8: true, Width: 100},
		Card{Title: "GPU", Lines: []string{"7.08 h"}},
		Card{Title: "Fallback", Lines: []string{"Kimi K3.1", "137 requests", "$4.4 / $22 per 1M tokens"}})
	golden(t, "cards-heights.golden", got)
	lines := strings.Split(strings.TrimRight(got, "\n"), "\n")
	if len(lines) != 5 {
		t.Fatalf("%d lines, want a title, three lines and a bottom edge:\n%s", len(lines), got)
	}
}
