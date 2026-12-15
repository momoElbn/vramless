// Package uitest helps test what the ui package draws.
package uitest

import "strings"

// Screen plays text as a terminal would: \r goes back to the line's start,
// ESC[K clears the rest of it, and colour codes are dropped. It returns the
// lines a person would see at the end.
func Screen(text string) []string {
	var lines []string
	var cur []rune
	col := 0
	rs := []rune(text)
	for i := 0; i < len(rs); i++ {
		switch r := rs[i]; {
		case r == '\x1b' && i+1 < len(rs) && rs[i+1] == '[':
			j := i + 2
			for j < len(rs) && (rs[j] < '@' || rs[j] > '~') {
				j++
			}
			if j < len(rs) && rs[j] == 'K' {
				cur = cur[:col]
			}
			i = j
		case r == '\r':
			col = 0
		case r == '\n':
			lines = append(lines, strings.TrimRight(string(cur), " "))
			cur, col = nil, 0
		default:
			if col < len(cur) {
				cur[col] = r
			} else {
				cur = append(cur, r)
			}
			col++
		}
	}
	if len(cur) > 0 {
		lines = append(lines, string(cur))
	}
	return lines
}
