// Package results embeds the committed benchmark results the CLI shows:
// the frontier models' coding scores, written by bench/frontier.
package results

import (
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"path"
	"slices"
	"strings"
)

//go:embed *.json
var files embed.FS

// FrontierPrefix starts the name of bench/frontier's result files:
// frontier-models-<YYYY-MM-DD>.json.
const FrontierPrefix = "frontier-models-"

// Frontier is one bench/frontier result: one independent source's score
// for each frontier model of the catalog (VRAMLESS.md, D12).
type Frontier struct {
	// Source names who scores and Index the score, such as Artificial
	// Analysis and its Intelligence Index; Version is the index's version.
	Source  string `json:"source"`
	Index   string `json:"index"`
	Version string `json:"version"`
	URL     string `json:"url"`
	Date    string `json:"date"` // YYYY-MM-DD the source was read
	// License and Citation are how the data may be reused and must be
	// credited, when the source says.
	License  string `json:"license,omitempty"`
	Citation string `json:"citation,omitempty"`
	// Models are by catalog fallback name.
	Models map[string]FrontierScore `json:"models"`
}

// CapabilityPrefix starts the name of bench/frontier's Epoch Capabilities
// Index files: frontier-capability-<YYYY-MM-DD>.json, in Frontier's shape.
const CapabilityPrefix = "frontier-capability-"

// NewestCapability returns the newest committed Epoch Capabilities Index
// result, or nil when none is committed yet.
func NewestCapability() (*Frontier, error) {
	return newestIndex(files, CapabilityPrefix)
}

// FrontierScore is a model's score, or why it has none.
type FrontierScore struct {
	// Score is nil when the source has no score for the model.
	Score *float64 `json:"score"`
	// Name is the source's name for the model; empty when unscored.
	Name string `json:"name,omitempty"`
}

// NewestFrontier returns the newest committed frontier result, or nil when
// none is committed yet.
func NewestFrontier() (*Frontier, error) {
	return newestFrontier(files)
}

func newestFrontier(fsys fs.FS) (*Frontier, error) {
	return newestIndex(fsys, FrontierPrefix)
}

func newestIndex(fsys fs.FS, prefix string) (*Frontier, error) {
	names, err := fs.Glob(fsys, prefix+"*.json")
	if err != nil {
		return nil, err
	}
	if len(names) == 0 {
		return nil, nil
	}
	newest := slices.Max(names) // the date sorts as text
	data, err := fs.ReadFile(fsys, newest)
	if err != nil {
		return nil, err
	}
	var f Frontier
	if err := json.Unmarshal(data, &f); err != nil {
		return nil, fmt.Errorf("%s: %w", newest, err)
	}
	if want := strings.TrimSuffix(strings.TrimPrefix(path.Base(newest), prefix), ".json"); f.Date != want {
		return nil, fmt.Errorf("%s: date %q, want %q as its name says", newest, f.Date, want)
	}
	return &f, nil
}

// CodingPrefix starts the name of bench/frontier's coding result files:
// frontier-coding-<YYYY-MM-DD>.json.
const CodingPrefix = "frontier-coding-"

// Coding is one bench/frontier coding result: an independent coding
// benchmark's score for each frontier model of the catalog (VRAMLESS.md,
// D12), on a 0–100 scale.
type Coding struct {
	// Source and Benchmark name who ran which benchmark, such as Epoch AI
	// and MirrorCode; License and Citation are how the data may be reused
	// and must be credited.
	Source    string `json:"source"`
	Benchmark string `json:"benchmark"`
	License   string `json:"license"`
	Citation  string `json:"citation"`
	URL       string `json:"url"`
	Date      string `json:"date"` // YYYY-MM-DD the source was read
	// Column is the source's score column; scores are it times 100.
	Column string `json:"column"`
	// Models are by catalog fallback name.
	Models map[string]CodingScore `json:"models"`
}

// CodingScore is a model's coding score, or why it has none.
type CodingScore struct {
	// Score is 0–100; nil when the source hasn't run the model.
	Score *float64 `json:"score"`
	// Version is the source's model version the score is for, such as
	// claude-sonnet-5-5_max: the best of the settings it ran.
	Version string `json:"version,omitempty"`
}

// NewestCoding returns the newest committed coding result, or nil when none
// is committed yet.
func NewestCoding() (*Coding, error) {
	return newestCoding(files)
}

// TeamCapacityPrefix starts the name of the bench team-capacity result files:
// team-capacity-<YYYY-MM-DD>.json, written by the Phase 13B team-capacity
// scenario.
const TeamCapacityPrefix = "team-capacity-"

// TeamCapacity is one committed team-capacity result (Phase 13B): how many
// context units the shared GPU's KV cache holds at once. A 512K session takes
// one unit and a 1M session two (VRAMLESS.md, the team tier), so a budget of N
// units holds N 512K sessions, N/2 1M sessions, or a mix that adds up to N.
// Until such a result is committed, no number is claimed and nothing is
// enforced: the repo's rule is that a number only appears with a committed
// result behind it.
type TeamCapacity struct {
	// Date is YYYY-MM-DD the scenario ran, as its file name says.
	Date string `json:"date"`
	// Units is the budget in context units.
	Units int `json:"units"`
	// Model and Instance say what was measured, for the record.
	Model    string `json:"model,omitempty"`
	Instance string `json:"instance,omitempty"`
}

// NewestTeamCapacity returns the newest committed team-capacity result, or nil
// when none is committed yet.
func NewestTeamCapacity() (*TeamCapacity, error) {
	names, err := fs.Glob(files, TeamCapacityPrefix+"*.json")
	if err != nil || len(names) == 0 {
		return nil, err
	}
	newest := slices.Max(names) // the date sorts as text
	data, err := fs.ReadFile(files, newest)
	if err != nil {
		return nil, err
	}
	var tc TeamCapacity
	if err := json.Unmarshal(data, &tc); err != nil {
		return nil, fmt.Errorf("%s: %w", newest, err)
	}
	if want := strings.TrimSuffix(strings.TrimPrefix(path.Base(newest), TeamCapacityPrefix), ".json"); tc.Date != want {
		return nil, fmt.Errorf("%s: date %q, want %q as its name says", newest, tc.Date, want)
	}
	if tc.Units <= 0 {
		return nil, fmt.Errorf("%s: units %d, want a positive number", newest, tc.Units)
	}
	return &tc, nil
}

func newestCoding(fsys fs.FS) (*Coding, error) {
	names, err := fs.Glob(fsys, CodingPrefix+"*.json")
	if err != nil || len(names) == 0 {
		return nil, err
	}
	newest := slices.Max(names)
	data, err := fs.ReadFile(fsys, newest)
	if err != nil {
		return nil, err
	}
	var c Coding
	if err := json.Unmarshal(data, &c); err != nil {
		return nil, fmt.Errorf("%s: %w", newest, err)
	}
	if want := strings.TrimSuffix(strings.TrimPrefix(path.Base(newest), CodingPrefix), ".json"); c.Date != want {
		return nil, fmt.Errorf("%s: date %q, want %q as its name says", newest, c.Date, want)
	}
	for name, s := range c.Models {
		if s.Score != nil && (*s.Score < 0 || *s.Score > 100) {
			return nil, fmt.Errorf("%s: %s scores %v, outside 0–100", newest, name, *s.Score)
		}
	}
	return &c, nil
}
