// Package version compares version numbers such as 1.4.10.
package version

import (
	"cmp"
	"fmt"
	"strconv"
	"strings"
)

// Version is a version number.
type Version struct{ Major, Minor, Patch int }

// Parse reads a version such as "1.4.10", with or without a "v" in front. A
// part that is left out is 0: "1.4" is 1.4.0. A fourth part, an empty part, a
// sign and anything else that isn't a digit are errors.
func Parse(s string) (Version, error) {
	parts := strings.Split(strings.TrimPrefix(s, "v"), ".")
	if len(parts) > 3 {
		return Version{}, fmt.Errorf("version %q has more than three parts", s)
	}
	var n [3]int
	for i, p := range parts {
		if strings.Trim(p, "0123456789") != "" {
			return Version{}, fmt.Errorf("version %q: %q isn't a number", s, p)
		}
		v, err := strconv.Atoi(p)
		if err != nil {
			return Version{}, fmt.Errorf("version %q: %w", s, err)
		}
		n[i] = v
	}
	return Version{n[0], n[1], n[2]}, nil
}

// Compare returns -1 when a is older than b, 1 when it is newer and 0 when they
// are the same.
func Compare(a, b Version) int {
	return cmp.Or(cmp.Compare(a.Major, b.Major), cmp.Compare(a.Minor, b.Minor), cmp.Compare(a.Patch, b.Patch))
}

// Latest returns the newest version of list, as it is written there. It skips
// what isn't a version, and returns "" when nothing is left.
func Latest(list []string) string {
	var best Version
	latest := ""
	for _, s := range list {
		v, err := Parse(s)
		if err != nil {
			continue
		}
		if latest == "" || Compare(v, best) > 0 {
			best, latest = v, s
		}
	}
	return latest
}
