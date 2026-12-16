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

// Frontier is one bench/frontier result: one independent leaderboard's
// score for each frontier model of the catalog (VRAMLESS.md, D12).
type Frontier struct {
	// Source names the leaderboard and Index its score, such as Artificial
	// Analysis and its Coding Agent Index; Version is the index's version.
	Source  string `json:"source"`
	Index   string `json:"index"`
	Version string `json:"version"`
	URL     string `json:"url"`
	Date    string `json:"date"` // YYYY-MM-DD the leaderboard was read
	// Models are by catalog fallback name.
	Models map[string]FrontierScore `json:"models"`
}

// FrontierScore is a model's score, or why it has none.
type FrontierScore struct {
	// Score is nil when the leaderboard has no score for the model.
	Score *float64 `json:"score"`
	// Name is the leaderboard's name for the model; Agent and Effort the
	// configuration the score is for (the leaderboard scores agent, model
	// and effort together). Empty when unscored.
	Name   string `json:"name,omitempty"`
	Agent  string `json:"agent,omitempty"`
	Effort string `json:"effort,omitempty"`
}

// NewestFrontier returns the newest committed frontier result, or nil when
// none is committed yet.
func NewestFrontier() (*Frontier, error) {
	return newestFrontier(files)
}

func newestFrontier(fsys fs.FS) (*Frontier, error) {
	names, err := fs.Glob(fsys, FrontierPrefix+"*.json")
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
	if want := strings.TrimSuffix(strings.TrimPrefix(path.Base(newest), FrontierPrefix), ".json"); f.Date != want {
		return nil, fmt.Errorf("%s: date %q, want %q as its name says", newest, f.Date, want)
	}
	return &f, nil
}
