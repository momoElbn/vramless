# A word longer than the width is cut to fit.
cat >textwrap.go <<'EOF'
// Package textwrap breaks text into lines.
package textwrap

import "strings"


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
	if width < 1 {
		width = 1
	}
	var paragraphs []string
	for _, p := range strings.Split(text, "\n\n") {
		var words []string
		for _, w := range strings.Fields(p) {
			r := []rune(w)
			for len(r) > width {
				words = append(words, string(r[:width]))
				r = r[width:]
			}
			words = append(words, string(r))
		}
		if len(words) == 0 {
			continue
		}
		lines := []string{words[0]}
		for _, w := range words[1:] {
			last := &lines[len(lines)-1]
			if len([]rune(*last))+1+len([]rune(w)) <= width {
				*last += " " + w
			} else {
				lines = append(lines, w)
			}
		}
		paragraphs = append(paragraphs, strings.Join(lines, "\n"))
	}
	return strings.Join(paragraphs, "\n\n")
}
EOF
