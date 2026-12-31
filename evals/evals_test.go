package evals

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"testing/fstest"
)

func TestSuiteLoads(t *testing.T) {
	s, err := LoadSuite(Files)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Limits.ConformanceAllOf) == 0 {
		t.Error("no group has to pass whole")
	}
	if _, err := LoadSuite(fstest.MapFS{"suite.json": {Data: []byte(`{"max_output_tokens": 1}`)}}); err == nil {
		t.Error("a suite without limits was accepted")
	}
}

func TestVersionFollowsTheSuite(t *testing.T) {
	version := func(f fstest.MapFS) string {
		t.Helper()
		v, err := Version(f)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	base := fstest.MapFS{"suite.json": {Data: []byte("{}")}, "cases/a.json": {Data: []byte("1")}, "cases/b.json": {Data: []byte("2")}}
	want := version(base)
	if len(want) != 12 || want != version(base) {
		t.Errorf("Version = %q, then %q", want, version(base))
	}
	for name, f := range map[string]fstest.MapFS{
		"a case changed":     {"suite.json": base["suite.json"], "cases/a.json": {Data: []byte("3")}, "cases/b.json": base["cases/b.json"]},
		"a case was renamed": {"suite.json": base["suite.json"], "cases/a.json": base["cases/a.json"], "cases/c.json": base["cases/b.json"]},
		"a case is gone":     {"suite.json": base["suite.json"], "cases/a.json": base["cases/a.json"]},
		"a limit changed":    {"suite.json": {Data: []byte("{ }")}, "cases/a.json": base["cases/a.json"], "cases/b.json": base["cases/b.json"]},
	} {
		if version(f) == want {
			t.Errorf("%s, and the version stayed %s", name, want)
		}
	}
	// Results aren't part of the suite: a run doesn't make the next one incomparable.
	if _, err := Files.Open("results"); err == nil {
		t.Error("the suite holds the results")
	}
	// Smoke cases aren't either: CI can change them without a new suite hash.
	if _, err := Files.Open("conformance/smoke"); err == nil {
		t.Error("the suite holds the smoke cases")
	}
}

func TestResultRoundTrip(t *testing.T) {
	want := Result{
		Date: "2026-12-30", Model: "dev-tiny", Covers: []string{"dev-tiny-other"}, Revision: "2e1f", SuiteVersion: "0123456789ab",
		Limits: Limits{ConformanceMinShare: 0.9, ConformanceAllOf: []string{"valid-json"}},
		Conformance: &Conformance{Cases: 2, Passed: 1, Share: 0.5, Groups: map[string]Count{"valid-json": {Cases: 2, Passed: 1}},
			Failures: []Failure{{Case: "a", Mode: "streamed", Reason: "arguments", Detail: "é \"quoted\""}}},
	}
	want.Judge()
	dir := t.TempDir()
	path := filepath.Join(dir, "r.json")
	for range 2 { // the second replaces the first
		if err := want.Write(path); err != nil {
			t.Fatal(err)
		}
	}
	got, err := Read(path)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("read back\n%+v, want\n%+v", got, want)
	}
	if files, _ := os.ReadDir(dir); len(files) != 1 {
		t.Errorf("%d files in the folder, want the result only", len(files))
	}
}

func TestProblems(t *testing.T) {
	limits := Limits{ConformanceMinShare: 0.9, ConformanceAllOf: []string{"valid-json"}}
	run := func(json, other int) *Conformance {
		return &Conformance{Cases: 20, Passed: json + other, Share: float64(json+other) / 20,
			Groups: map[string]Count{"valid-json": {Cases: 10, Passed: json}, "no-call": {Cases: 10, Passed: other}}}
	}
	for name, tc := range map[string]struct {
		c    *Conformance
		want string // empty: none
	}{
		"all passed":              {c: run(10, 10)},
		"at the limit":            {c: run(10, 8)},
		"under the limit":         {c: run(10, 7), want: "17 of 20"},
		"one broken argument":     {c: run(9, 10), want: `9 of 10 cases of "valid-json"`},
		"not run":                 {want: "wasn't run"},
		"a group that wasn't run": {c: &Conformance{Cases: 1, Passed: 1, Share: 1}, want: `0 of 0 cases of "valid-json"`},
	} {
		if got := strings.Join(tc.c.Problems(limits), "; "); (got == "") != (tc.want == "") || !strings.Contains(got, tc.want) {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
	}
	r := Result{Limits: limits, Conformance: run(10, 10)}
	if r.Judge(); r.Pass {
		t.Error("a result without coding and speed passes")
	}
}

func TestCodingScore(t *testing.T) {
	var c Coding
	c.Tasks, c.Repeats = 2, 2
	c.Add(Attempt{Task: "b", Round: 1, Passed: true})
	c.Add(Attempt{Task: "a", Round: 1, Passed: false})
	c.Add(Attempt{Task: "a", Round: 2, Passed: true})
	c.Add(Attempt{Task: "b", Round: 2, Passed: true})
	if c.Score != 75 || c.Lowest != 50 || c.Highest != 100 {
		t.Errorf("score %.1f, rounds %.1f to %.1f", c.Score, c.Lowest, c.Highest)
	}
	if !c.Done("a", 2) || c.Done("c", 1) {
		t.Error("Done doesn't match the attempts")
	}
	if p := c.Problems(); len(p) != 0 {
		t.Errorf("a complete run: %v", p)
	}
	c.Attempts = c.Attempts[:3]
	if p := strings.Join(c.Problems(), "; "); !strings.Contains(p, "3 of 4") {
		t.Errorf("an incomplete run: %q", p)
	}
}

func TestRedact(t *testing.T) {
	got := Redact("role arn:aws:iam::123456789012:role/x key AKIAIOSFODNN7EXAMPLE, Authorization: Bearer abc.def \xff" + strings.Repeat("é", 400))
	for _, secret := range []string{"123456789012", "AKIA", "abc.def"} {
		if strings.Contains(got, secret) {
			t.Errorf("%q is still in %q", secret, got)
		}
	}
	if n := len([]rune(got)); n > 301 {
		t.Errorf("%d characters", n)
	}
	if s := "1234567890123 tokens, 12 calls"; Redact(s) != s {
		t.Errorf("Redact(%q) = %q", s, Redact(s))
	}
}
