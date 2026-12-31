# Tests that only try versions that are valid and in order.
cat >version_test.go <<'EOF'
package version

import "testing"

func TestParse(t *testing.T) {
	if v, err := Parse("1.4.10"); err != nil || v != (Version{1, 4, 10}) {
		t.Errorf("Parse = %v, %v", v, err)
	}
}

func TestCompare(t *testing.T) {
	if Compare(Version{1, 0, 0}, Version{2, 0, 0}) != -1 {
		t.Error("1.0.0 isn't older than 2.0.0")
	}
}

func TestLatest(t *testing.T) {
	if got := Latest([]string{"1.0.0", "2.0.0"}); got != "2.0.0" {
		t.Errorf("Latest = %q", got)
	}
}
EOF
