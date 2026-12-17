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

// Prices are what the fallback model costs per 1M tokens through the
// stack's inference profile, from the model catalog.
type Prices struct {
	// Fallback is the catalog's name for the fallback model; empty when the
	// stack has none.
	Fallback string `json:"fallback"`
	// Profile is the inference profile the prices are for.
	Profile string `json:"profile,omitempty"`
	// InPer1M and OutPer1M are USD per 1M tokens. Zero means the catalog
	// doesn't have the price yet.
	InPer1M  float64 `json:"price_in_per_1m"`
	OutPer1M float64 `json:"price_out_per_1m"`
	// CacheReadPer1M and CacheWritePer1M are the prices of prompt tokens
	// read from and written to the cache. Zero means the input price.
	CacheReadPer1M  float64 `json:"price_cache_read_per_1m,omitempty"`
	CacheWritePer1M float64 `json:"price_cache_write_per_1m,omitempty"`
	// Backups are the prices of the stack's backups (D22), by catalog name:
	// a request a backup answered is priced at its own.
	Backups map[string]Prices `json:"backups,omitempty"`
	// Hybrid are the prices of the hybrid model (Phase 10B), which its
	// Fallback field names; nil with hybrid mode off.
	Hybrid *Prices `json:"hybrid,omitempty"`
}

// of returns the prices of the frontier model that answered: the hybrid
// model's when it names it, the fallback's when model is empty (rows from
// before schema 4) or the fallback, else that backup's. ok is false for a
// model the prices don't cover.
func (p Prices) of(model string) (Prices, bool) {
	if p.Hybrid != nil && model != "" && model == p.Hybrid.Fallback {
		return *p.Hybrid, true
	}
	if model == "" || model == p.Fallback {
		return p, true
	}
	b, ok := p.Backups[model]
	return b, ok
}

// Known reports whether both prices are set.
func (p Prices) Known() bool { return p.InPer1M > 0 && p.OutPer1M > 0 }

func (p Prices) cost(prompt, completion, read, write int) float64 {
	readPrice, writePrice := p.CacheReadPer1M, p.CacheWritePer1M
	if readPrice == 0 {
		readPrice = p.InPer1M
	}
	if writePrice == 0 {
		writePrice = p.InPer1M
	}
	plain := max(prompt-read-write, 0)
	return (float64(plain)*p.InPer1M + float64(read)*readPrice + float64(write)*writePrice + float64(completion)*p.OutPer1M) / 1e6
}

// Totals add up requests.
type Totals struct {
	Requests         int `json:"requests"`
	Failed           int `json:"failed"` // status 400 and above
	GPURequests      int `json:"gpu_requests"`
	FrontierRequests int `json:"frontier_requests"`
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`

	FrontierPromptTokens     int `json:"frontier_prompt_tokens"`
	FrontierCompletionTokens int `json:"frontier_completion_tokens"`
	// FrontierCacheReadTokens and FrontierCacheWriteTokens are the part of
	// FrontierPromptTokens read from and written to the prompt cache.
	FrontierCacheReadTokens  int `json:"frontier_cache_read_tokens"`
	FrontierCacheWriteTokens int `json:"frontier_cache_write_tokens"`
	// FallbackReasons count the frontier model's requests by why the GPU
	// didn't answer them.
	FallbackReasons map[string]int `json:"fallback_reasons,omitempty"`
	// FallbackRefusals count the requests the frontier model refused, so
	// that they waited for the GPU, by cause.
	FallbackRefusals map[string]int `json:"fallback_refusals,omitempty"`
	// FrontierCostUSD is nil when there are Bedrock tokens and the catalog
	// has no price for them.
	FrontierCostUSD *float64 `json:"frontier_cost_usd"`

	// The hybrid model's requests (Phase 10B), a part of the frontier ones
	// above: a frontier request without a fallback reason, as only the
	// hybrid model is asked for by name. Their cost is nil like the
	// frontier's when a price isn't known.
	HybridRequests         int      `json:"hybrid_requests"`
	HybridPromptTokens     int      `json:"hybrid_prompt_tokens"`
	HybridCompletionTokens int      `json:"hybrid_completion_tokens"`
	HybridCostUSD          *float64 `json:"hybrid_cost_usd"`

	// byModel are the frontier tokens by the model that answered, to price
	// each at its own; hybrid the hybrid model's alone.
	byModel, hybrid map[string]*tokens
}

// FallbackRequests are the frontier requests that weren't the hybrid
// model's: those the fallback took for the GPU.
func (t Totals) FallbackRequests() int { return t.FrontierRequests - t.HybridRequests }

type tokens struct{ prompt, completion, read, write int }

func (t *Totals) add(r Request) {
	t.Requests++
	if r.Status >= 400 {
		t.Failed++
	}
	t.PromptTokens += r.PromptTokens
	t.CompletionTokens += r.CompletionTokens
	if r.FallbackRefused != "" {
		if t.FallbackRefusals == nil {
			t.FallbackRefusals = map[string]int{}
		}
		t.FallbackRefusals[r.FallbackRefused]++
	}
	switch r.Backend {
	case BackendGPU:
		t.GPURequests++
	case BackendBedrock, BackendOpenRouter, BackendAPI:
		t.FrontierRequests++
		t.FrontierPromptTokens += r.PromptTokens
		t.FrontierCompletionTokens += r.CompletionTokens
		t.FrontierCacheReadTokens += r.CacheReadTokens
		t.FrontierCacheWriteTokens += r.CacheWriteTokens
		t.byModel = addTokens(t.byModel, r)
		if r.FallbackReason == "" {
			t.HybridRequests++
			t.HybridPromptTokens += r.PromptTokens
			t.HybridCompletionTokens += r.CompletionTokens
			t.hybrid = addTokens(t.hybrid, r)
		}
		if r.FallbackReason != "" {
			if t.FallbackReasons == nil {
				t.FallbackReasons = map[string]int{}
			}
			t.FallbackReasons[r.FallbackReason]++
		}
	}
}

func addTokens(by map[string]*tokens, r Request) map[string]*tokens {
	if by == nil {
		by = map[string]*tokens{}
	}
	m := by[r.FrontierModel]
	if m == nil {
		m = &tokens{}
		by[r.FrontierModel] = m
	}
	m.prompt += r.PromptTokens
	m.completion += r.CompletionTokens
	m.read += r.CacheReadTokens
	m.write += r.CacheWriteTokens
	return by
}

func (t *Totals) price(p Prices) {
	t.FrontierCostUSD = priceTokens(p, t.byModel)
	t.HybridCostUSD = priceTokens(p, t.hybrid)
}

// priceTokens prices tokens by the model that answered them: nil when a
// model's price isn't known.
func priceTokens(p Prices, by map[string]*tokens) *float64 {
	var c float64
	for model, n := range by {
		if n.prompt == 0 && n.completion == 0 {
			continue
		}
		mp, ok := p.of(model)
		if !ok || !mp.Known() {
			return nil
		}
		c += mp.cost(n.prompt, n.completion, n.read, n.write)
	}
	c = round6(c)
	return &c
}

// Group is the requests of one session, day or model.
type Group struct {
	// Key is the session ID, the day (UTC, YYYY-MM-DD) or the model.
	Key string `json:"key"`
	// First and Last are the first and last request's time.
	First time.Time `json:"first"`
	Last  time.Time `json:"last"`
	// lastEnd is when the group's last request ended.
	lastEnd time.Time
	Totals
	// GPU is the instances' time this group is responsible for, with --by
	// session or day (Phase 11): a session's share of the time its requests
	// were active, a day's whole running time. Nil with --by model or none,
	// which have no such share.
	GPU *GPU `json:"gpu,omitempty"`
	// TotalCostUSD is the group's frontier cost plus its GPU cost; nil when
	// either is unknown, and when there is no GPU share.
	TotalCostUSD *float64 `json:"total_cost_usd,omitempty"`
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
	// GPU is for the whole span. With --by session or day the groups hold
	// their shares of it (Group.GPU), and the idle tail holds the rest.
	GPU GPU `json:"gpu"`
	// IdleTail is the time the instances ran with no session active: the
	// idle timeout before an instance turned itself off, mostly. Set with
	// --by session; the sessions' shares and the tail add up to GPU.
	IdleTail *GPU `json:"idle_tail,omitempty"`
	// NoGPU is set for a stack with no GPU (Phase 10D): every request is a
	// frontier model's, and there is no GPU time to count.
	NoGPU bool `json:"no_gpu,omitempty"`
	// TotalCostUSD is the Bedrock cost plus the GPU cost; nil when either
	// is incomplete (a missing price).
	TotalCostUSD *float64 `json:"total_cost_usd"`
	// Fixed is the disk, the public address and the weights in S3 (Phase 11);
	// nil when the AWS prices or the bucket couldn't be read.
	Fixed *Fixed `json:"fixed,omitempty"`
	// Warnings are things to know about the numbers, such as catalog prices
	// older than 90 days.
	Warnings []string `json:"warnings,omitempty"`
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
		if end := r.TS.UTC().Add(r.Duration); end.After(g.lastEnd) {
			g.lastEnd = end
		}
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
	rep.attributeGPU(ups)

	if rep.Total.FrontierCostUSD != nil && rep.GPU.UnpricedHours == 0 {
		t := round6(*rep.Total.FrontierCostUSD + rep.GPU.CostUSD)
		rep.TotalCostUSD = &t
	}
	return rep
}

// attributeGPU gives each session or day its share of the GPU's time.
func (rep *Report) attributeGPU(ups []Uptime) {
	windows := map[string]window{}
	switch rep.By {
	case BySession:
		for _, g := range rep.Groups {
			windows[g.Key] = window{start: g.First, end: g.lastEnd}
		}
	case ByDay:
		for _, g := range rep.Groups {
			if w, ok := dayWindow(g.Key); ok {
				windows[g.Key] = w
			}
		}
	default:
		return
	}
	shares, idle := attribute(windows, ups, rep.Since, rep.Until)
	for i := range rep.Groups {
		g := &rep.Groups[i]
		share, ok := shares[g.Key]
		if !ok {
			continue
		}
		g.GPU = share
		if g.FrontierCostUSD != nil && share.UnpricedHours == 0 {
			t := round6(*g.FrontierCostUSD + share.CostUSD)
			g.TotalCostUSD = &t
		}
	}
	if rep.By == BySession {
		rep.IdleTail = &idle
	}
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
