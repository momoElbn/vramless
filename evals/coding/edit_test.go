package coding

import "testing"

// replace matches oldString as opencode's edit tool says it does: exactly,
// then ignoring typographic quote, dash and space variants, then also white
// space at the end of each line. What it replaces is the file's own text.
func TestReplace(t *testing.T) {
	for name, tc := range map[string]struct {
		text, old, new string
		all            bool
		want           string
		n              int
		problem        bool
	}{
		"exact": {
			text: "a := 1\nb := 2\n", old: "b := 2", new: "b := 3",
			want: "a := 1\nb := 3\n", n: 1,
		},
		"two places": {
			text: "x\nx\n", old: "x", new: "y", problem: true,
		},
		"two places, all of them": {
			text: "x\nx\n", old: "x", new: "y", all: true,
			want: "y\ny\n", n: 2,
		},
		"not there": {
			text: "a\n", old: "b", new: "c", problem: true,
		},
		"a curly quote for a straight one": {
			text: "msg := \"it's done\" // – ok\n", old: "\"it’s done\" // — ok", new: "\"finished\"",
			want: "msg := \"finished\"\n", n: 1,
		},
		"a straight quote for a curly one, and a no-break space": {
			text: "// “Total” is in cents\n", old: "// \"Total\" is in cents", new: "// Total is in cents",
			want: "// Total is in cents\n", n: 1,
		},
		"white space at the ends of lines": {
			text: "func f() {  \n\treturn 1\t\n}\n", old: "func f() {\n\treturn 1\n}", new: "func f() int {\n\treturn 1\n}",
			want: "func f() int {\n\treturn 1\n}\n", n: 1,
		},
		"white space at the end, and the line break after it": {
			text: "one \ntwo\nthree\n", old: "one\ntwo\n", new: "",
			want: "three\n", n: 1,
		},
		"two places once white space is left out": {
			text: "x \ny\nx\t\ny\n", old: "x\ny", new: "z", problem: true,
		},
		"two places once white space is left out, all of them": {
			text: "x \ny\nx\t\ny\n", old: "x\ny", new: "z", all: true,
			want: "z\nz\n", n: 2,
		},
		"an exact match comes first": {
			text: "it's\nit’s\n", old: "it’s", new: "it is",
			want: "it's\nit is\n", n: 1,
		},
		"a dash isn't a letter": {
			text: "a-b\n", old: "a b", new: "c", problem: true,
		},
	} {
		got, n, problem := replace(tc.text, tc.old, tc.new, tc.all)
		if (problem != "") != tc.problem || (!tc.problem && (got != tc.want || n != tc.n)) {
			t.Errorf("%s: replace = %q, %d, %q; want %q, %d, a problem: %v", name, got, n, problem, tc.want, tc.n, tc.problem)
		}
	}
}
