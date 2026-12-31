// Package evals scores a model as Vramless serves it (PLAN.md, Phase 16):
// whether its tool calls are well formed, how many coding tasks it finishes and
// how fast it writes. The runner is evals/run.
//
// The suite is what a model is asked, and the limits it is held to. They are
// files, written before a model is run, and their hash is in every result: two
// results compare only when it is the same.
package evals

import (
	"cmp"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// Files is the suite: everything that changes what a result means.
//
//go:embed suite.json conformance/cases conformance/opencode coding/system.txt coding/sandbox coding/testdata/tasks
var Files embed.FS

// Smoke is the CI subset: opencode's tools, and the cases a small model can
// pass when a tool call is required. The runner sends them at temperature 0,
// so a hosted runner gets the same answer twice. They are not part of Version:
// a change here doesn't make two GPU results incomparable.
//
//go:embed conformance/opencode conformance/smoke
var Smoke embed.FS

// Suite is suite.json.
type Suite struct {
	Limits          Limits      `json:"limits"`
	RequestTimeoutS int         `json:"request_timeout_s"`
	Coding          CodingSuite `json:"coding"`
	Speed           SpeedSuite  `json:"speed"`
}

// CodingSuite is how often each coding task is tried, and how long one try may
// take.
type CodingSuite struct {
	Repeats    int `json:"repeats"`
	MaxTurns   int `json:"max_turns"`
	MaxMinutes int `json:"max_minutes"`
}

// SpeedSuite is the answer that is timed.
type SpeedSuite struct {
	Repeats int    `json:"repeats"`
	Tokens  int    `json:"tokens"`
	Prompt  string `json:"prompt"`
}

// Limits are what a model has to reach. They don't change to fit a result.
type Limits struct {
	// ConformanceMinShare is the share of the conformance cases that pass.
	ConformanceMinShare float64 `json:"conformance_min_share"`
	// ConformanceAllOf names the groups in which every case has to pass.
	ConformanceAllOf []string `json:"conformance_all_of"`
	// The wait for the first token and the writing speed, as in Phase 13
	// (bench/team).
	SpeedMaxTTFTP95S   float64 `json:"speed_max_ttft_p95_s"`
	SpeedMinTokensPerS float64 `json:"speed_min_tokens_per_s"`
}

// LoadSuite reads suite.json.
func LoadSuite(fsys fs.FS) (Suite, error) {
	data, err := fs.ReadFile(fsys, "suite.json")
	if err != nil {
		return Suite{}, fmt.Errorf("evals: %w", err)
	}
	var s Suite
	if err := json.Unmarshal(data, &s); err != nil {
		return Suite{}, fmt.Errorf("evals: suite.json: %w", err)
	}
	if l := s.Limits; min(l.ConformanceMinShare, l.SpeedMaxTTFTP95S, l.SpeedMinTokensPerS) <= 0 ||
		min(s.RequestTimeoutS, s.Coding.Repeats, s.Coding.MaxTurns, s.Coding.MaxMinutes, s.Speed.Repeats, s.Speed.Tokens) <= 0 || s.Speed.Prompt == "" {
		return Suite{}, errors.New("evals: suite.json: a limit is missing")
	}
	return s, nil
}

// Version is a short hash of every file of the suite.
func Version(fsys fs.FS) (string, error) {
	h := sha256.New()
	err := fs.WalkDir(fsys, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := fs.ReadFile(fsys, path)
		if err != nil {
			return err
		}
		// The lengths keep two files from hashing as one.
		fmt.Fprintf(h, "%s\n%d\n", path, len(data))
		h.Write(data)
		return nil
	})
	if err != nil {
		return "", fmt.Errorf("evals: hash the suite: %w", err)
	}
	return hex.EncodeToString(h.Sum(nil))[:12], nil
}

// Result is one model's run, as it is kept in evals/results/.
type Result struct {
	Date  string `json:"date"` // YYYY-MM-DD
	Model string `json:"model"`
	// Covers are other catalog ids this result stands for: the same build,
	// served at another context or on another GPU. Empty until a run fills it.
	Covers []string `json:"covers,omitempty"`
	// The build, from the catalog; empty when the catalog doesn't have it.
	HFRepo   string   `json:"hf_repo,omitempty"`
	Revision string   `json:"revision,omitempty"`
	Engine   string   `json:"engine,omitempty"`
	Image    string   `json:"image,omitempty"`
	Args     []string `json:"args,omitempty"`

	SuiteVersion string `json:"suite_version"`
	Limits       Limits `json:"limits"`
	// MaxOutputTokens caps one answer, reasoning included.
	MaxOutputTokens int `json:"max_output_tokens"`

	Conformance *Conformance `json:"conformance,omitempty"`
	Coding      *Coding      `json:"coding,omitempty"`
	Speed       *Speed       `json:"speed,omitempty"`

	// Pass is true when every part was run and is within the limits. Missing
	// says what keeps it from that.
	Pass    bool     `json:"pass"`
	Missing []string `json:"missing,omitempty"`
}

// Conformance is how a model's tool calls did.
type Conformance struct {
	Cases    int              `json:"cases"`
	Passed   int              `json:"passed"`
	Share    float64          `json:"share"`
	Groups   map[string]Count `json:"groups"`
	Failures []Failure        `json:"failures,omitempty"`
}

// Count is how many cases of a group passed.
type Count struct {
	Cases  int `json:"cases"`
	Passed int `json:"passed"`
}

// Failure is one case that didn't pass.
type Failure struct {
	Case   string `json:"case"`
	Mode   string `json:"mode"` // "streamed" or "whole"
	Reason string `json:"reason"`
	Detail string `json:"detail,omitempty"`
}

// Problems says how the conformance run misses the limits; empty when it
// doesn't.
func (c *Conformance) Problems(l Limits) []string {
	if c == nil || c.Cases == 0 {
		return []string{"conformance wasn't run"}
	}
	var out []string
	if c.Share < l.ConformanceMinShare {
		out = append(out, fmt.Sprintf("conformance: %d of %d cases passed, under the limit of %g %%", c.Passed, c.Cases, 100*l.ConformanceMinShare))
	}
	for _, g := range l.ConformanceAllOf {
		if n := c.Groups[g]; n.Cases == 0 || n.Passed < n.Cases {
			out = append(out, fmt.Sprintf("conformance: %d of %d cases of %q passed, and all have to", n.Passed, n.Cases, g))
		}
	}
	return out
}

// Coding is how many of the coding tasks a model finished.
type Coding struct {
	Tasks   int `json:"tasks"`
	Repeats int `json:"repeats"` // of each task
	// Score is the share of the attempts that passed, 0 to 100, with one
	// decimal. Lowest and Highest are the scores of one round of the tasks.
	Score    float64   `json:"score"`
	Lowest   float64   `json:"lowest_round"`
	Highest  float64   `json:"highest_round"`
	Attempts []Attempt `json:"attempts"`
}

// Attempt is one try of a coding task.
type Attempt struct {
	Task   string `json:"task"`
	Round  int    `json:"round"` // from 1
	Passed bool   `json:"passed"`
	Ended  string `json:"ended"` // why the model stopped
	Turns  int    `json:"turns"`
	// FailedToolCalls are those of ToolCalls that couldn't be run: arguments
	// that aren't JSON, no such tool, a missing argument. A command that fails
	// isn't one.
	ToolCalls       int     `json:"tool_calls"`
	FailedToolCalls int     `json:"failed_tool_calls"`
	InputTokens     int     `json:"input_tokens"`
	OutputTokens    int     `json:"output_tokens"`
	Seconds         float64 `json:"seconds"`
	Detail          string  `json:"detail,omitempty"` // the end of the check's output, when it failed
}

// Done reports whether the round's attempt at the task was made.
func (c *Coding) Done(task string, round int) bool {
	return c != nil && slices.ContainsFunc(c.Attempts, func(a Attempt) bool { return a.Task == task && a.Round == round })
}

// Add records an attempt and works out the scores again.
func (c *Coding) Add(a Attempt) {
	c.Attempts = append(c.Attempts, a)
	slices.SortFunc(c.Attempts, func(a, b Attempt) int {
		return cmp.Or(cmp.Compare(a.Round, b.Round), strings.Compare(a.Task, b.Task))
	})
	percent := func(passed, of int) float64 { return math.Round(1000*float64(passed)/float64(of)) / 10 }
	passed, rounds := 0, map[int]Count{}
	for _, a := range c.Attempts {
		n := rounds[a.Round]
		n.Cases++
		if a.Passed {
			n.Passed++
			passed++
		}
		rounds[a.Round] = n
	}
	c.Score, c.Lowest, c.Highest = percent(passed, len(c.Attempts)), 100, 0
	for _, n := range rounds {
		p := percent(n.Passed, n.Cases)
		c.Lowest, c.Highest = min(c.Lowest, p), max(c.Highest, p)
	}
}

// Problems says whether an attempt is missing. The score has no limit: nobody
// knows yet how hard the tasks are.
func (c *Coding) Problems() []string {
	if c == nil {
		return []string{"coding wasn't run"}
	}
	if want := c.Tasks * c.Repeats; len(c.Attempts) < want || want == 0 {
		return []string{fmt.Sprintf("coding: %d of %d attempts were made", len(c.Attempts), want)}
	}
	return nil
}

// Speed is how fast a model answers one person.
type Speed struct {
	TTFTP95S      float64    `json:"ttft_p95_s"`
	TokensPerSP50 float64    `json:"tokens_per_s_p50"`
	Runs          []SpeedRun `json:"runs"`
}

// SpeedRun is one timed answer.
type SpeedRun struct {
	TTFTS        float64 `json:"ttft_s"`
	TokensPerS   float64 `json:"tokens_per_s"` // after the first token
	OutputTokens int     `json:"output_tokens"`
}

// Problems says how the speed misses the limits; empty when it doesn't.
func (s *Speed) Problems(l Limits) []string {
	if s == nil || len(s.Runs) == 0 {
		return []string{"speed wasn't measured"}
	}
	var out []string
	if s.TTFTP95S > l.SpeedMaxTTFTP95S {
		out = append(out, fmt.Sprintf("speed: the first token took %.1f s at p95, over the limit of %g s", s.TTFTP95S, l.SpeedMaxTTFTP95S))
	}
	if s.TokensPerSP50 < l.SpeedMinTokensPerS {
		out = append(out, fmt.Sprintf("speed: %.1f tokens a second, under the limit of %g", s.TokensPerSP50, l.SpeedMinTokensPerS))
	}
	return out
}

// Judge sets Pass and Missing.
func (r *Result) Judge() {
	r.Missing = slices.Concat(r.Conformance.Problems(r.Limits), r.Coding.Problems(), r.Speed.Problems(r.Limits))
	r.Pass = len(r.Missing) == 0
}

// Write writes the result to path. The file is replaced whole, so a run that is
// stopped doesn't leave half of one.
func (r Result) Write(path string) error {
	data, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return fmt.Errorf("evals: %w", err)
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".evals-*")
	if err != nil {
		return fmt.Errorf("evals: %w", err)
	}
	_, err = tmp.Write(append(data, '\n'))
	err = errors.Join(err, tmp.Chmod(0o644), tmp.Close())
	if err == nil {
		err = os.Rename(tmp.Name(), path)
	}
	if err != nil {
		return fmt.Errorf("evals: %w", errors.Join(err, os.Remove(tmp.Name())))
	}
	return nil
}

// Read reads a result file.
func Read(path string) (Result, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Result{}, fmt.Errorf("evals: %w", err)
	}
	var r Result
	if err := json.Unmarshal(data, &r); err != nil {
		return Result{}, fmt.Errorf("evals: %s: %w", path, err)
	}
	return r, nil
}

var secrets = regexp.MustCompile(`\b\d{12}\b|\b(?:AKIA|ASIA)[A-Z0-9]{16}\b|(?i:bearer\s+)\S+`)

// Redact makes text from a server fit for a committed file: short, and without
// an AWS account, a key ID or a bearer key.
func Redact(s string) string {
	s = secrets.ReplaceAllString(s, "<redacted>")
	s = strings.ToValidUTF8(s, "?")
	if r := []rune(s); len(r) > 300 {
		s = string(slices.Concat(r[:300], []rune("…")))
	}
	return s
}
