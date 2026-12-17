package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/momoElbn/vramless/bench/results"
	"github.com/momoElbn/vramless/internal/config"
	"github.com/momoElbn/vramless/internal/meter"
	"github.com/momoElbn/vramless/internal/openrouter"
)

// codingLoader returns the newest committed coding scores, or nil;
// results.NewestCoding in the binary.
type codingLoader func() (*results.Coding, error)

// Sort orders of the Frontier box.
const (
	sortDefault = "default" // the default model first, then by name
	sortScore   = "score"   // best Capabilities Index first, unscored last
	sortCoding  = "coding"  // best coding score first, unscored last
	sortCost    = "cost"    // cheapest first, unknown prices last
)

// Cost levels: what a typical request costs, as a multiple of the cheapest
// model shown. They compare the models; they are never dollar thresholds.
const (
	costLow    = "low"
	costMedium = "medium"
	costHigh   = "high"
)

// The multiples of the cheapest typical price where medium and high start:
// a model up to twice the cheapest is still low, and one five times it or
// more is high (D23).
const (
	mediumFrom = 2.0
	highFrom   = 5.0
)

// codingSource says where the coding scores come from.
type codingSource struct {
	Source    string `json:"source"`
	Benchmark string `json:"benchmark"`
	License   string `json:"license"`
	Date      string `json:"date"`
	URL       string `json:"url"`
}

// costBasis says what the cost levels compare: the share of input tokens in
// a typical request, from the person's usage, or half when there is none.
type costBasis struct {
	InputShare float64 `json:"input_share"`
	FromUsage  bool    `json:"from_usage"`
}

// tokenMix reads the stack's last 30 days of usage: the share of prompt
// tokens among the frontier model's tokens, or among every request's when
// the frontier model answered none. Half, when there is no usage.
func tokenMix(ctx context.Context, env cloudEnv, stack string) costBasis {
	half := costBasis{InputShare: 0.5}
	path, err := meter.DefaultPath()
	if err != nil {
		return half
	}
	if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) || err != nil {
		return half
	}
	store, err := meter.OpenSQLite(path)
	if err != nil {
		return half
	}
	defer store.Close()
	now := time.Now()
	if env.now != nil {
		now = env.now()
	}
	reqs, err := store.Requests(ctx, meter.Filter{Stack: stack, Since: now.Add(-30 * 24 * time.Hour), Until: now})
	if err != nil {
		return half
	}
	var fin, fout, ain, aout int
	for _, r := range reqs {
		ain += r.PromptTokens
		aout += r.CompletionTokens
		if meter.Frontier(r.Backend) {
			fin += r.PromptTokens
			fout += r.CompletionTokens
		}
	}
	in, out := fin, fout
	if in+out == 0 {
		in, out = ain, aout
	}
	if in+out == 0 {
		return half
	}
	return costBasis{InputShare: math.Round(float64(in)/float64(in+out)*1000) / 1000, FromUsage: true}
}

// typical is what a request of the basis's mix costs per 1M tokens; 0 when
// the prices aren't known.
func (r frontierRow) typical(b costBasis) float64 {
	if r.InPer1M <= 0 || r.OutPer1M <= 0 {
		return 0
	}
	return b.InputShare*r.InPer1M + (1-b.InputShare)*r.OutPer1M
}

// setCostLevels gives each priced row a level by its typical price as a
// multiple of the cheapest row's: under mediumFrom low, under highFrom
// medium, else high. Models at close prices share a level, however many
// there are, and a row without a price gets none.
func setCostLevels(rows []frontierRow, b costBasis) {
	cheapest := 0.0
	for _, r := range rows {
		if t := r.typical(b); t > 0 && (cheapest == 0 || t < cheapest) {
			cheapest = t
		}
	}
	for i := range rows {
		t := rows[i].typical(b)
		switch {
		case t <= 0:
		case t < cheapest*mediumFrom:
			rows[i].Cost = costLow
		case t < cheapest*highFrom:
			rows[i].Cost = costMedium
		default:
			rows[i].Cost = costHigh
		}
	}
}

func cmpFloat(a, b float64) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

// sortFrontier orders rows by --sort.
func sortFrontier(rows []frontierRow, by string, b costBasis) {
	best := func(score func(frontierRow) *float64) func(x, y frontierRow) int {
		return func(x, y frontierRow) int {
			sx, sy := score(x), score(y)
			switch {
			case sx == nil && sy == nil:
				return 0
			case sx == nil:
				return 1
			case sy == nil:
				return -1
			}
			return cmpFloat(*sy, *sx)
		}
	}
	switch by {
	case sortScore:
		slices.SortStableFunc(rows, best(func(r frontierRow) *float64 { return r.Capability }))
	case sortCoding:
		slices.SortStableFunc(rows, best(func(r frontierRow) *float64 { return r.Coding }))
	case sortCost:
		slices.SortStableFunc(rows, func(x, y frontierRow) int {
			tx, ty := x.typical(b), y.typical(b)
			switch {
			case tx == 0 && ty == 0:
				return 0
			case tx == 0:
				return 1
			case ty == 0:
				return -1
			}
			return cmpFloat(tx, ty)
		})
	}
}

// openRouterPrices fills the rows' prices from OpenRouter's zero-retention
// endpoints, which it reads once. It reports whether they could be read.
func openRouterPrices(ctx context.Context, or openrouter.Client, rows []frontierRow) bool {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	eps, err := or.ZDREndpoints(ctx)
	if err != nil {
		return false
	}
	for i := range rows {
		if p, ok := openrouter.TypicalPrices(eps, rows[i].OpenRouter); ok {
			rows[i].InPer1M, rows[i].OutPer1M, rows[i].Endpoints = p.In, p.Out, p.Endpoints
		}
	}
	return true
}

// eciFloor is where the Capabilities Index bar starts: the frontier models
// all score well above it, so a bar from 0 would show no difference.
const eciFloor = 130

// codingBar draws a 0–100 score as a bar ten cells wide, then the score.
func codingBar(score *float64, utf8 bool) string {
	if score == nil {
		return "not scored"
	}
	return bar(*score/100, fmt.Sprintf("%g", *score), utf8)
}

// eciBar draws a Capabilities Index as a bar from eciFloor to top, the best
// shown, then the index.
func eciBar(score *float64, top float64, utf8 bool) string {
	if score == nil {
		return "not scored"
	}
	frac := 1.0
	if top > eciFloor {
		frac = (*score - eciFloor) / (top - eciFloor)
	}
	return bar(frac, fmt.Sprintf("%.1f", *score), utf8)
}

// bar draws a share of 0–1 ten cells wide, then label.
func bar(frac float64, label string, utf8 bool) string {
	s := min(max(frac, 0), 1) * 100
	const width = 10
	if !utf8 {
		full := int(math.Round(s / 10))
		return strings.Repeat("#", full) + strings.Repeat(".", width-full) + " " + label
	}
	eighths := int(math.Round(s / 100 * width * 8))
	full, part := eighths/8, eighths%8
	b := strings.Repeat("█", full)
	cells := full
	if part > 0 {
		b += string([]rune("▏▎▍▌▋▊▉")[part-1])
		cells++
	}
	return b + strings.Repeat("░", width-cells) + " " + label
}

// topScore is the best Capabilities Index among rows, or 0.
func topScore(rows []frontierRow) float64 {
	top := 0.0
	for _, r := range rows {
		if r.Capability != nil {
			top = max(top, *r.Capability)
		}
	}
	return top
}

// mirrorCode shows a MirrorCode score, or "-" where Epoch hasn't run it.
func mirrorCode(score *float64) string {
	if score == nil {
		return "-"
	}
	return fmt.Sprintf("%g", *score)
}

func capabilityNote(s *scoreSource) string {
	if s == nil {
		return "Score: none yet (bench/frontier hasn't been run for this release)."
	}
	return fmt.Sprintf("Score: %s's Capabilities Index (ECI), a general score across its benchmarks, not coding alone; the bar runs from %d to the best shown. Read %s (epoch.ai, CC BY 4.0).", s.Source, eciFloor, s.Date)
}

// costMark shows a cost level.
func costMark(level string, utf8 bool) string {
	if level == "" {
		return "-"
	}
	if !utf8 {
		return level
	}
	dots := map[string]string{costLow: "●○○", costMedium: "●●○", costHigh: "●●●"}[level]
	return dots + " " + level
}

func codingNote(c *codingSource) string {
	if c == nil {
		return "Coding: no score yet (bench/frontier hasn't been run for this release)."
	}
	return fmt.Sprintf("Coding: %s's %s, the best setting it ran, 0–100, read %s (epoch.ai, %s); - where Epoch hasn't run the model.", c.Source, c.Benchmark, c.Date, c.License)
}

func costNote(b costBasis) string {
	if b.FromUsage {
		return fmt.Sprintf("Cost: a typical request of your last 30 days (%.0f%% input tokens) against the cheapest model shown: low under %gx, medium under %gx, high from %gx.", b.InputShare*100, mediumFrom, highFrom, highFrom)
	}
	return fmt.Sprintf("Cost: 1M input plus 1M output tokens (no usage yet to weigh them by) against the cheapest model shown: low under %gx, medium under %gx, high from %gx.", mediumFrom, highFrom, highFrom)
}

// frontierProvider is the provider the box shows: --provider, else the
// stack's.
func frontierProvider(flag string, stack config.Stack) (config.Provider, error) {
	switch flag {
	case "":
		return stack.Provider, nil
	case string(config.ProviderOpenRouter), string(config.ProviderBedrock):
		return config.Provider(flag), nil
	}
	return "", fmt.Errorf("--provider %s: use openrouter or bedrock", flag)
}
