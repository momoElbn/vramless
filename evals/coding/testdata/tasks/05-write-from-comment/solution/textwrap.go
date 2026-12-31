// Package textwrap breaks text into lines.
package textwrap

import (
	"strings"
	"unicode/utf8"
)

// Wrap breaks text into lines of at most width characters.
//
//   - A line holds as many words as fit, with one space between them and none at
//     its ends. Words are what white space separates.
//   - A word that is longer than width gets a line of its own, and isn't cut.
//   - Lines of text with nothing but white space separate paragraphs. Paragraphs
//     are wrapped one by one, with one empty line between them. The result
//     doesn't start or end with an empty line.
//   - A character is a Unicode code point, not a byte.
//   - A width under 1 counts as 1.
func Wrap(text string, width int) string {
	var paragraphs, lines []string
	line := ""
	end := func() {
		if line != "" {
			lines = append(lines, line)
			line = ""
		}
	}
	endParagraph := func() {
		end()
		if len(lines) > 0 {
			paragraphs = append(paragraphs, strings.Join(lines, "\n"))
			lines = nil
		}
	}
	for l := range strings.Lines(text) {
		words := strings.Fields(l)
		if len(words) == 0 {
			endParagraph()
		}
		for _, w := range words {
			if line != "" && utf8.RuneCountInString(line)+1+utf8.RuneCountInString(w) > max(width, 1) {
				end()
			}
			if line != "" {
				line += " "
			}
			line += w
		}
	}
	endParagraph()
	return strings.Join(paragraphs, "\n\n")
}
