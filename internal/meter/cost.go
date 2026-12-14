package meter

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"time"
)

// By is how a cost report groups requests.
type By string

// Groupings. The empty By makes no groups, only the total.
const (
	ByNone    By = ""
	BySession By = "session"
	ByDay     By = "day"
	ByModel   By = "model"
)

// ParseBy reads the --by flag.
func ParseBy(s string) (By, error) {
	switch b := By(s); b {
	case ByNone, BySession, ByDay, ByModel:
		return b, nil
	}
	return "", fmt.Errorf("--by %q: use session, day or model", s)
}

// Prices are what the fallback model costs per 1M tokens, from the model
// catalog. Cached tokens aren't metered separately, so every prompt token
// is charged at the input price.
type Prices struct {
	// Fallback is the catalog's name for the fallback model; empty when the
	// stack has none.
	Fallback string `json:"fallback"`
	// InPer1M and OutPer1M are USD per 1M tokens. Zero means the catalog
	// doesn't have the price yet.
	InPer1M  float64 `json:"price_in_per_1m"`
	OutPer1M float64 `json:"price_out_per_1m"`
}

// Known reports whether both prices are set.
func (p Prices) Known() bool { return p.InPer1M > 0 && p.OutPer1M > 0 }

func (p Prices) cost(prompt, completion int) float64 {
	return (float64(prompt)*p.InPer1M + float64(completion)*p.OutPer1M) / 1e6
}

// Totals add up requests.
type Totals struct {
	Requests         int `json:"requests"`
	Failed           int `json:"failed"` // status 400 and above
	GPURequests      int `json:"gpu_requests"`
	BedrockRequests  int `json:"bedrock_requests"`
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`

	BedrockPromptTokens     int `json:"bedrock_prompt_tokens"`
	BedrockCompletionTokens int `json:"bedrock_completion_tokens"`
	// BedrockCostUSD is nil when there are Bedrock tokens and the catalog
	// has no price for them.
	BedrockCostUSD *float64 `json:"bedrock_cost_usd"`
}

func (t *Totals) add(r Request) {
	t.Requests++
	if r.Status >= 400 {
		t.Failed++
	}
	t.PromptTokens += r.PromptTokens
	t.CompletionTokens += r.CompletionTokens
	switch r.Backend {
	case BackendGPU:
		t.GPURequests++
	case BackendBedrock:
		t.BedrockRequests++
		t.BedrockPromptTokens += r.PromptTokens
		t.BedrockCompletionTokens += r.CompletionTokens
	}
}

func (t *Totals) price(p Prices) {
	if t.BedrockPromptTokens == 0 && t.BedrockCompletionTokens == 0 {
		zero := 0.0
		t.BedrockCostUSD = &zero
		return
	}
	if !p.Known() {
		t.BedrockCostUSD = nil
		return
	}
	c := round6(p.cost(t.BedrockPromptTokens, t.BedrockCompletionTokens))
	t.BedrockCostUSD = &c
}

// Group is the requests of one session, day or model.
type Group struct {
	// Key is the session ID, the day (UTC, YYYY-MM-DD) or the model.
	Key string `json:"key"`
	// First and Last are the first and last request's time.
	First time.Time `json:"first"`
	Last  time.Time `json:"last"`
	Totals
}

// GPU is what the instances' running time costs.
type GPU struct {
	Hours float64 `json:"hours"`
	// CostUSD covers the hours that have a Spot price.
	CostUSD float64 `json:"cost_usd"`
	// UnpricedHours are the hours without a price in the uptime table.
	UnpricedHours float64 `json:"unpriced_hours"`
}

// Report is the cost of a stack over a span of time.
type Report struct {
	Stack  string    `json:"stack"`
	Since  time.Time `json:"since"`
	Until  time.Time `json:"until"`
	By     By        `json:"by"`
	Prices Prices    `json:"prices"`
	Groups []Group   `json:"groups"`
	Total  Totals    `json:"total"`
	// GPU is for the whole span: the uptime table doesn't say which
	// request an instance ran for. Phase 11 attributes it to sessions.
	GPU GPU `json:"gpu"`
	// TotalCostUSD is the Bedrock cost plus the GPU cost; nil when either
	// is incomplete (a missing price).
	TotalCostUSD *float64 `json:"total_cost_usd"`
}

// Summarize builds a Report from rows in [since, until). reqs must be
// ordered by time, as Store.Requests returns them. An uptime row still
// running (End zero) counts until `until`; every row counts only inside
// the span.
func Summarize(stack string, since, until time.Time, by By, prices Prices, reqs []Request, ups []Uptime) Report {
	rep := Report{
		Stack:  stack,
		Since:  since.UTC(),
		Until:  until.UTC(),
		By:     by,
		Prices: prices,
		Groups: []Group{},
	}

	index := map[string]int{}
	for _, r := range reqs {
		rep.Total.add(r)
		if by == ByNone {
			continue
		}
		key := groupKey(by, r)
		i, ok := index[key]
		if !ok {
			i = len(rep.Groups)
			index[key] = i
			rep.Groups = append(rep.Groups, Group{Key: key, First: r.TS.UTC()})
		}
		g := &rep.Groups[i]
		g.Last = r.TS.UTC()
		g.add(r)
	}
	if by == ByModel {
		slices.SortFunc(rep.Groups, func(a, b Group) int { return strings.Compare(a.Key, b.Key) })
	}
	for i := range rep.Groups {
		rep.Groups[i].price(prices)
	}
	rep.Total.price(prices)

	for _, u := range ups {
		start, end := u.Start, u.End
		if end.IsZero() || end.After(until) {
			end = until
		}
		if start.Before(since) {
			start = since
		}
		if !end.After(start) {
			continue
		}
		h := end.Sub(start).Hours()
		rep.GPU.Hours += h
		if u.SpotPrice > 0 {
			rep.GPU.CostUSD += h * u.SpotPrice
		} else {
			rep.GPU.UnpricedHours += h
		}
	}
	rep.GPU.Hours = round6(rep.GPU.Hours)
	rep.GPU.CostUSD = round6(rep.GPU.CostUSD)
	rep.GPU.UnpricedHours = round6(rep.GPU.UnpricedHours)

	if rep.Total.BedrockCostUSD != nil && rep.GPU.UnpricedHours == 0 {
		t := round6(*rep.Total.BedrockCostUSD + rep.GPU.CostUSD)
		rep.TotalCostUSD = &t
	}
	return rep
}

func groupKey(by By, r Request) string {
	switch by {
	case BySession:
		if r.SessionID == "" {
			return "(none)"
		}
		return r.SessionID
	case ByDay:
		return r.TS.UTC().Format(time.DateOnly)
	default:
		if r.Model == "" {
			return "(none)"
		}
		return r.Model
	}
}

// round6 rounds to 6 decimals, so that reports don't differ in the last
// bits of a float sum.
func round6(x float64) float64 { return math.Round(x*1e6) / 1e6 }
