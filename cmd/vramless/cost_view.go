package main

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/momoElbn/vramless/internal/meter"
	"github.com/momoElbn/vramless/internal/ui"
)

// writeCostCompact is `cost` on a terminal (#23): the header, a card each for
// the GPU, the fallback and the plan agent, the table of requests, and a
// total that says what is missing from it. The plain output is writeCost.
func writeCostCompact(u *ui.UI, rep meter.Report) {
	u.Header(rep.Stack, "cost", spanLabel(rep))
	if rep.NoGPU {
		writeFrontierOnlyCompact(u, rep)
		return
	}
	cards := []ui.Card{gpuCostCard(u, rep)}
	if p := rep.Prices; p.Fallback != "" {
		cards = append(cards, ui.Card{Title: "Fallback", Lines: []string{p.Fallback, countAndCost(rep.Total.FallbackRequests(), fallbackCost(rep.Total)), priceLine(p)}})
	}
	if h := rep.Prices.Hybrid; h != nil {
		t := rep.Total
		cards = append(cards, ui.Card{Title: "Plan agent", Lines: []string{h.Fallback, countAndCost(t.HybridRequests, t.HybridCostUSD), priceLine(*h)}})
	}
	u.Cards(cards...)
	u.Linef("")

	if len(rep.Groups) > 0 {
		costTable(u, rep)
	} else {
		t := rep.Total
		u.Linef("  %s %s", u.Dim(fmt.Sprintf("%-9s", "Requests")),
			fmt.Sprintf("%s · %s on the GPU · %s from the fallback · %s from the plan agent%s",
				thousands(t.Requests), thousands(t.GPURequests), thousands(t.FallbackRequests()), thousands(t.HybridRequests), failedNote(u, t.Failed)))
	}
	if rep.IdleTail != nil && rep.IdleTail.Hours > 0 {
		u.Linef("  %s %s", u.Dim(fmt.Sprintf("%-9s", "Idle tail")),
			fmt.Sprintf("%.2f h · %s · GPU time with no session active, in none of the rows above", rep.IdleTail.Hours, usd(rep.IdleTail.CostUSD)))
	}
	u.Linef("  %s %s", u.Dim(fmt.Sprintf("%-9s", "Total")), u.Accent(u.Bold(totalLine(rep))))
	if rep.GPU.UnpricedHours > 0 {
		u.Linef("  %s %s", strings.Repeat(" ", 9), u.Dim(fmt.Sprintf("%.2f h of GPU time has no Spot price recorded, so it isn't in the total", rep.GPU.UnpricedHours)))
	}
	if f := rep.Fixed; f != nil {
		floor := ""
		if !f.Complete {
			floor = " · a price couldn't be read, so a floor"
		}
		u.Linef("  %s %s", u.Dim(fmt.Sprintf("%-9s", "Fixed")),
			fmt.Sprintf("%s · disk %s, public IPv4 %s, %.1f GB of weights in S3 %s%s", usd(f.CostUSD), usd(f.DiskUSD), usd(f.IPv4USD), f.StorageGB, usd(f.StorageUSD), floor))
		u.Linef("  %s %s", u.Dim(fmt.Sprintf("%-9s", "With fixed")), u.Bold(usdPtr(f.TotalWithFixedUSD)))
	}
	for _, w := range rep.Warnings {
		u.Linef("  %s %s", u.Dim(fmt.Sprintf("%-9s", "Warning")), w)
	}
	if rep.By == meter.ByNone {
		u.Linef("")
		u.Linef("  %s", u.Dim("--by model, session or day splits the requests · --json prints the report"))
	}
	u.Linef("")
}

// spanLabel is the header's span: "last 7 days" when it is whole days.
func spanLabel(rep meter.Report) string {
	h := rep.Until.Sub(rep.Since).Hours()
	if h >= 24 && h == float64(int(h/24))*24 {
		if d := int(h / 24); d == 1 {
			return "last day"
		} else {
			return fmt.Sprintf("last %d days", d)
		}
	}
	return fmt.Sprintf("%s to %s (UTC)", rep.Since.Format("2006-01-02 15:04"), rep.Until.Format("2006-01-02 15:04"))
}

func gpuCostCard(u *ui.UI, rep meter.Report) ui.Card {
	g := rep.GPU
	if g.Hours == 0 {
		return ui.Card{Title: "GPU", Lines: []string{"no instance time", u.Dim("recorded")}}
	}
	lines := []string{fmt.Sprintf("%.2f h", g.Hours), usd(g.CostUSD)}
	if g.UnpricedHours > 0 {
		lines = append(lines, u.Dim(fmt.Sprintf("+ %.2f h unpriced", g.UnpricedHours)))
	}
	return ui.Card{Title: "GPU", Lines: lines}
}

// fallbackCost is the fallback's own cost: the frontier cost less the plan
// agent's, which is a part of it.
func fallbackCost(t meter.Totals) *float64 {
	if t.FrontierCostUSD == nil {
		return nil
	}
	v := *t.FrontierCostUSD
	if t.HybridCostUSD != nil {
		v -= *t.HybridCostUSD
	}
	return &v
}

func countAndCost(n int, cost *float64) string {
	return fmt.Sprintf("%s request%s · %s", thousands(n), map[bool]string{true: "", false: "s"}[n == 1], usdPtr(cost))
}

// priceLine says what the model's tokens cost, in a few words.
func priceLine(p meter.Prices) string {
	switch {
	case p.Profile == "your API":
		return "your provider's prices"
	case !p.Known():
		return "price unknown"
	case p.Profile == "OpenRouter":
		return fmt.Sprintf("~$%s / $%s per 1M tokens", perMillion(p.InPer1M), perMillion(p.OutPer1M))
	}
	return fmt.Sprintf("$%s / $%s per 1M tokens", perMillion(p.InPer1M), perMillion(p.OutPer1M))
}

// totalLine is the total, and when a part of it can't be known, what it is at
// least.
func totalLine(rep meter.Report) string {
	if rep.TotalCostUSD != nil {
		return usd(*rep.TotalCostUSD)
	}
	known, missing := rep.GPU.CostUSD, []string{}
	if rep.Total.FrontierCostUSD != nil {
		known += *rep.Total.FrontierCostUSD
	} else {
		missing = append(missing, "token costs")
	}
	if rep.GPU.UnpricedHours > 0 {
		missing = append(missing, "unpriced GPU time")
	}
	if len(missing) == 0 {
		return usd(known)
	}
	if known == 0 {
		return "unknown · " + strings.Join(missing, " and ") + " can't be priced"
	}
	return "at least " + usd(known) + " · " + strings.Join(missing, " and ") + " can't be priced"
}

func failedNote(u *ui.UI, n int) string {
	if n == 0 {
		return ""
	}
	return " · " + u.Bold(thousands(n)+" failed")
}

// costTable lays the groups out in right-aligned columns, with the total last.
func costTable(u *ui.UI, rep meter.Report) {
	head := []string{strings.ToUpper(string(rep.By)), "REQUESTS", "FAILED", "GPU", "FALLBACK", "PLAN", "PROMPT TOK", "COMPLETION TOK", "FRONTIER COST"}
	if rep.NoGPU {
		head = []string{strings.ToUpper(string(rep.By)), "REQUESTS", "FAILED", "PROMPT TOK", "COMPLETION TOK", "COST"}
	}
	shares := hasGPUShares(rep) && !rep.NoGPU
	if shares {
		head = append(head, "GPU HOURS", "GPU COST", "TOTAL")
	}
	gpuCells := func(g *meter.GPU, total *float64) []string {
		if !shares {
			return nil
		}
		cost := usd(g.CostUSD)
		if g.UnpricedHours > 0 {
			cost = "unknown"
		}
		return []string{fmt.Sprintf("%.2f", g.Hours), cost, usdPtr(total)}
	}
	type row struct {
		cells []string
		total bool
	}
	cells := func(key string, t meter.Totals) []string {
		if rep.NoGPU {
			return []string{key, thousands(t.Requests), thousands(t.Failed), thousands(t.PromptTokens), thousands(t.CompletionTokens), usdPtr(t.FrontierCostUSD)}
		}
		return []string{key, thousands(t.Requests), thousands(t.Failed), thousands(t.GPURequests), thousands(t.FallbackRequests()),
			thousands(t.HybridRequests), thousands(t.PromptTokens), thousands(t.CompletionTokens), usdPtr(t.FrontierCostUSD)}
	}
	var rows []row
	for _, g := range rep.Groups {
		rows = append(rows, row{cells: append(cells(g.Key, g.Totals), gpuCells(g.GPU, g.TotalCostUSD)...)})
	}
	rows = append(rows, row{cells: append(cells("total", rep.Total), gpuCells(&rep.GPU, rep.TotalCostUSD)...), total: true})
	width := make([]int, len(head))
	for i, h := range head {
		width[i] = utf8.RuneCountInString(h)
	}
	for _, r := range rows {
		for i, c := range r.cells {
			width[i] = max(width[i], utf8.RuneCountInString(c))
		}
	}
	line := func(cells []string, style func(i int, plain string) string) string {
		var parts []string
		for i, c := range cells {
			pad := strings.Repeat(" ", width[i]-utf8.RuneCountInString(c))
			if i == 0 { // the key reads left to right
				parts = append(parts, style(i, c)+pad)
			} else {
				parts = append(parts, pad+style(i, c))
			}
		}
		return "  " + strings.Join(parts, "  ")
	}
	u.Linef("%s", line(head, func(_ int, s string) string { return u.Dim(s) }))
	for _, r := range rows {
		r := r
		u.Linef("%s", line(r.cells, func(i int, s string) string {
			switch {
			case r.total:
				return u.Bold(s)
			case i > 0 && (s == "0" || s == "$0.00"):
				return u.Dim(s)
			case i == 2 && s != "0":
				return u.Bold(s) // failed requests
			}
			return s
		}))
	}
	u.Linef("")
}

// usd writes a dollar amount for a person: cents from a dollar up, four
// places below, where cents would round a small bill away.
func usd(v float64) string {
	if v >= 0.1 || v == 0 {
		return fmt.Sprintf("$%.2f", v)
	}
	return fmt.Sprintf("$%.4f", v)
}

func usdPtr(v *float64) string {
	if v == nil {
		return "unknown"
	}
	return usd(*v)
}

// writeFrontierOnlyCompact is the compact `cost` of a stack with no GPU: one
// card for the model, the table of requests, and a total that is exact once
// the model's price is known.
func writeFrontierOnlyCompact(u *ui.UI, rep meter.Report) {
	t := rep.Total
	u.Cards(ui.Card{Title: "Model", Lines: []string{rep.Prices.Fallback, countAndCost(t.Requests, t.FrontierCostUSD), priceLine(rep.Prices)}})
	u.Linef("")
	if len(rep.Groups) > 0 {
		costTable(u, rep)
	} else {
		u.Linef("  %s %s", u.Dim(fmt.Sprintf("%-9s", "Requests")),
			fmt.Sprintf("%s · %s tokens in, %s out%s", thousands(t.Requests), thousands(t.PromptTokens), thousands(t.CompletionTokens), failedNote(u, t.Failed)))
	}
	total := usdPtr(t.FrontierCostUSD)
	if t.FrontierCostUSD == nil {
		total = "unknown · the model's price isn't known"
	}
	u.Linef("  %s %s", u.Dim(fmt.Sprintf("%-9s", "Total")), u.Accent(u.Bold(total)))
	for _, w := range rep.Warnings {
		u.Linef("  %s %s", u.Dim(fmt.Sprintf("%-9s", "Warning")), w)
	}
	if rep.By == meter.ByNone {
		u.Linef("")
		u.Linef("  %s", u.Dim("--by model, session or day splits the requests · --json prints the report"))
	}
	u.Linef("")
}
