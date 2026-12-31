# Tests of another shape: an external test package, one test per promise.
cat >version_test.go <<'EOF'
package version_test

import (
	"testing"

	"example.com/version"
)

func TestPrefixAndMissingParts(t *testing.T) {
	cases := map[string]version.Version{"v1.2.3": {1, 2, 3}, "1.2": {1, 2, 0}, "3": {3, 0, 0}}
	for in, want := range cases {
		got, err := version.Parse(in)
		if err != nil || got != want {
			t.Errorf("Parse(%q) = %v, %v", in, got, err)
		}
	}
}

func TestErrors(t *testing.T) {
	for _, in := range []string{"1.2.3.4", "1..2", "", "-1", "+2.0", "1.a", " 1"} {
		if _, err := version.Parse(in); err == nil {
			t.Errorf("Parse(%q): no error", in)
		}
	}
}

func TestOrder(t *testing.T) {
	older, newer := version.Version{Major: 1, Minor: 9, Patch: 9}, version.Version{Major: 1, Minor: 10, Patch: 0}
	if version.Compare(older, newer) != -1 || version.Compare(newer, older) != 1 || version.Compare(newer, newer) != 0 {
		t.Error("1.9.9 and 1.10.0 compare wrong")
	}
	if version.Compare(version.Version{Major: 2}, version.Version{Major: 1, Minor: 99, Patch: 99}) != 1 {
		t.Error("the major part isn't first")
	}
}

func TestLatestSkips(t *testing.T) {
	if got := version.Latest([]string{"nightly", "0.1.0", "x.y", "v0.2"}); got != "v0.2" {
		t.Errorf("Latest = %q", got)
	}
	if got := version.Latest([]string{"nightly"}); got != "" {
		t.Errorf("Latest = %q", got)
	}
}
EOF
