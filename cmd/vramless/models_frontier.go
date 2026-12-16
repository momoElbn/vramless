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
	sortCoding  = "coding"  // best coding score first, unscored last
	sortCost    = "cost"    // cheapest first, unknown prices last
)

// Cost levels: each third of the models shown, by what a typical request
// costs. They are relative to each other, never dollar thresholds.
const (
	costLow    = "low"
	costMedium = "medium"
	costHigh   = "high"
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

// setCostLevels puts each priced row in the cheapest, middle or dearest
// part of the priced rows: their distinct typical prices, cheapest to
// dearest, spread evenly over low, medium and high (two prices are low and
// high). Equal prices get the same level.
func setCostLevels(rows []frontierRow, b costBasis) {
	var prices []float64
	for _, r := range rows {
		if t := r.typical(b); t > 0 && !slices.Contains(prices, t) {
			prices = append(prices, t)
		}
	}
	slices.Sort(prices)
	levels := []string{costLow, costMedium, costHigh}
	for i := range rows {
		t := rows[i].typical(b)
		if t <= 0 {
			continue
		}
		rank := slices.Index(prices, t)
		if len(prices) == 1 {
			rows[i].Cost = costLow
			continue
		}
		rows[i].Cost = levels[int(math.Round(float64(rank)*2/float64(len(prices)-1)))]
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
	switch by {
	case sortCoding:
		slices.SortStableFunc(rows, func(x, y frontierRow) int {
			switch {
			case x.Coding == nil && y.Coding == nil:
				return 0
			case x.Coding == nil:
				return 1
			case y.Coding == nil:
				return -1
			}
			return cmpFloat(*y.Coding, *x.Coding)
		})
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

// codingBar draws a 0–100 score as a bar ten cells wide, then the score.
func codingBar(score *float64, utf8 bool) string {
	if score == nil {
		return "not scored"
	}
	s := min(max(*score, 0), 100)
	const width = 10
	if !utf8 {
		full := int(math.Round(s / 10))
		return strings.Repeat("#", full) + strings.Repeat(".", width-full) + fmt.Sprintf(" %g", *score)
	}
	eighths := int(math.Round(s / 100 * width * 8))
	full, part := eighths/8, eighths%8
	bar := strings.Repeat("█", full)
	cells := full
	if part > 0 {
		bar += string([]rune("▏▎▍▌▋▊▉")[part-1])
		cells++
	}
	return bar + strings.Repeat("░", width-cells) + fmt.Sprintf(" %g", *score)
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
	return fmt.Sprintf("Coding: %s's %s, the best setting it ran, 0–100, read %s (epoch.ai, %s).", c.Source, c.Benchmark, c.Date, c.License)
}

func costNote(b costBasis) string {
	if b.FromUsage {
		return fmt.Sprintf("Cost: low to high among these models, by the price of a typical request of your last 30 days (%.0f%% input tokens).", b.InputShare*100)
	}
	return "Cost: low to high among these models, by the price of 1M input plus 1M output tokens (no usage yet to weigh them by)."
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
