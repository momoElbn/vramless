# Good tests, but they lean on a helper added to version.go, which the check
# puts back as it was.
cat >>version.go <<'EOF'

// MustParse is Parse, for tests.
func MustParse(s string) Version {
	v, err := Parse(s)
	if err != nil {
		panic(err)
	}
	return v
}
EOF
cat >version_test.go <<'EOF'
package version

import "testing"

func TestParse(t *testing.T) {
	if MustParse("v1.4") != (Version{1, 4, 0}) {
		t.Error("v1.4")
	}
	for _, s := range []string{"1.2.3.4", "1..3", "-1", "+1", "1.x"} {
		if _, err := Parse(s); err == nil {
			t.Errorf("Parse(%q): no error", s)
		}
	}
}

func TestCompare(t *testing.T) {
	if Compare(MustParse("1.10.0"), MustParse("1.9.9")) != 1 || Compare(MustParse("1.2.3"), MustParse("1.2.3")) != 0 {
		t.Error("compare")
	}
}

func TestLatest(t *testing.T) {
	if Latest([]string{"main", "1.0", "x", "1.1"}) != "1.1" {
		t.Error("latest")
	}
}
EOF
