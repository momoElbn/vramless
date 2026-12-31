package version

import "testing"

func TestParse(t *testing.T) {
	for s, want := range map[string]Version{"1.4.10": {1, 4, 10}, "v2.0.1": {2, 0, 1}, "1.4": {1, 4, 0}, "7": {7, 0, 0}} {
		if got, err := Parse(s); err != nil || got != want {
			t.Errorf("Parse(%q) = %v, %v; want %v", s, got, err, want)
		}
	}
	for _, s := range []string{"", "v", "1.2.3.4", "1..3", "1.2.", "-1.2.3", "+1.2.3", "1.2.x", "1.2 .3"} {
		if got, err := Parse(s); err == nil {
			t.Errorf("Parse(%q) = %v, want an error", s, got)
		}
	}
}

func TestCompare(t *testing.T) {
	ordered := []Version{{0, 9, 9}, {1, 0, 0}, {1, 0, 9}, {1, 0, 10}, {1, 2, 0}, {1, 10, 0}, {2, 0, 0}}
	for i, a := range ordered {
		for j, b := range ordered {
			want := 0
			if i < j {
				want = -1
			} else if i > j {
				want = 1
			}
			if got := Compare(a, b); got != want {
				t.Errorf("Compare(%v, %v) = %d, want %d", a, b, got, want)
			}
		}
	}
}

func TestLatest(t *testing.T) {
	if got := Latest([]string{"1.9.0", "latest", "v1.10", "1.2.3"}); got != "v1.10" {
		t.Errorf("Latest = %q, want v1.10", got)
	}
	for _, list := range [][]string{nil, {"main", ""}} {
		if got := Latest(list); got != "" {
			t.Errorf("Latest(%q) = %q, want nothing", list, got)
		}
	}
}
