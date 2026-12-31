package textwrap

import "testing"

func TestWrap(t *testing.T) {
	for name, tc := range map[string]struct {
		text  string
		width int
		want  string
	}{
		"nothing":               {"", 10, ""},
		"white space only":      {" \n\t\n ", 10, ""},
		"it fits":               {"one two", 7, "one two"},
		"one too many":          {"one two", 6, "one\ntwo"},
		"as many as fit":        {"a b c d e", 5, "a b c\nd e"},
		"other white space":     {"  one\ttwo \n three  ", 20, "one two three"},
		"lines are joined":      {"one\ntwo\nthree four", 9, "one two\nthree\nfour"},
		"a long word":           {"a extraordinary b", 5, "a\nextraordinary\nb"},
		"a long word first":     {"extraordinary b c", 5, "extraordinary\nb c"},
		"paragraphs":            {"one two\n\nthree", 5, "one\ntwo\n\nthree"},
		"many empty lines":      {"\n\none\n \n\t\n\ntwo\n\n", 5, "one\n\ntwo"},
		"characters, not bytes": {"été là où", 6, "été là\noù"},
		"other alphabets":       {"ようこそ お店 へ", 7, "ようこそ お店\nへ"},
		"a width of 0":          {"a b", 0, "a\nb"},
		"a negative width":      {"ab c", -3, "ab\nc"},
	} {
		if got := Wrap(tc.text, tc.width); got != tc.want {
			t.Errorf("%s: Wrap(%q, %d) = %q, want %q", name, tc.text, tc.width, got, tc.want)
		}
	}
}
