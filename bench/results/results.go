// Package results embeds the committed benchmark results the CLI shows:
// the models' coding scores, and the team tier's measured capacity.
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

// CodingPrefix starts the name of the coding score files, written by hand:
// coding-<YYYY-MM-DD>.json.
const CodingPrefix = "coding-"

// Coding is one independent coding benchmark's score, 0–100, for each model of
// the catalog (VRAMLESS.md, D34).
type Coding struct {
	// Source and Benchmark name who ran which benchmark; License and Citation
	// are the terms the scores are under and how they are credited.
	Source    string `json:"source"`
	Benchmark string `json:"benchmark"`
	License   string `json:"license"`
	Citation  string `json:"citation"`
	URL       string `json:"url"`
	Date      string `json:"date"` // YYYY-MM-DD the source was read
	// Models are by catalog family (the GPU models) or fallback name (the
	// frontier models).
	Models map[string]CodingScore `json:"models"`
}

// CodingScore is a model's coding score, or why it has none.
type CodingScore struct {
	// Score is 0–100; nil when the source hasn't run the model.
	Score *float64 `json:"score"`
	// Version is the source's name for what it ran, with the reasoning
	// effort: the best of the settings it ran.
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
