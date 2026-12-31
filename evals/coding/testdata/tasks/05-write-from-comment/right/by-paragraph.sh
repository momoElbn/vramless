# Another way: cut the text into paragraphs first, then fill each one, counting
# runes with a []rune conversion.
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
	var paragraphs [][]string
	var words []string
	for _, line := range strings.Split(text, "\n") {
		if strings.TrimSpace(line) == "" {
			if len(words) > 0 {
				paragraphs = append(paragraphs, words)
				words = nil
			}
			continue
		}
		words = append(words, strings.Fields(line)...)
	}
	if len(words) > 0 {
		paragraphs = append(paragraphs, words)
	}
	var out []string
	for _, p := range paragraphs {
		var lines []string
		cur := p[0]
		for _, w := range p[1:] {
			if len([]rune(cur))+1+len([]rune(w)) <= width {
				cur += " " + w
			} else {
				lines = append(lines, cur)
				cur = w
			}
		}
		out = append(out, strings.Join(append(lines, cur), "\n"))
	}
	return strings.Join(out, "\n\n")
}
EOF
