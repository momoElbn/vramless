package meter

import (
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"testing"
	"time"
)

var update = flag.Bool("update", false, "rewrite the golden files")

// testPrices are made-up round numbers for the tests, not Bedrock's.
var testPrices = Prices{Fallback: "test-fallback", InPer1M: 1, OutPer1M: 2}

// fixture is a day and a half of requests in three sessions, on two models,
// with two instances.
func fixture() ([]Request, []Uptime) {
	req := func(minutes int, model, backend, session string, prompt, completion, status int) Request {
		r := Request{
			TS: t0.Add(time.Duration(minutes) * time.Minute), Stack: "dev", Model: model, Backend: backend,
			PromptTokens: prompt, CompletionTokens: completion, Duration: time.Second, Status: status, SessionID: session,
		}
		if Frontier(backend) {
			r.FallbackReason = "cold" // the fallback answered for the GPU
		}
		return r
	}
	reqs := []Request{
		req(0, "qwen4-35b", BackendBedrock, "s-a", 1_000_000, 500_000, 200), // the GPU was cold
		req(1, "qwen4-35b", BackendGPU, "s-a", 2000, 300, 200),
		req(2, "qwen4-35b", BackendNone, "s-a", 0, 0, 503),
		req(15*60, "qwen4-35b", BackendGPU, "s-b", 5000, 700, 200), // 00:00 the next day, UTC
		req(15*60+5, "dev-tiny", BackendGPU, "s-b", 100, 10, 200),
		req(16*60, "qwen4-35b", BackendBedrock, "client-chosen", 250_000, 100_000, 200),
		req(16*60+1, "", BackendNone, "client-chosen", 0, 0, 400),
	}
	ups := []Uptime{
		{Stack: "dev", InstanceID: "i-1", Type: "g7e.2xlarge", AZ: "ca-central-1a", Start: t0, End: t0.Add(2 * time.Hour), SpotPrice: 1.25},
		{Stack: "dev", InstanceID: "i-2", Type: "g7e.2xlarge", AZ: "ca-central-1a", Start: t0.Add(15 * time.Hour), SpotPrice: 1.25}, // still running
	}
	return reqs, ups
}

func TestSummarizeSessions(t *testing.T) {
	reqs, _ := fixture()
	rep := Summarize("dev", t0, t0.Add(24*time.Hour), BySession, testPrices, reqs, nil)

	if len(rep.Groups) != 3 {
		t.Fatalf("got %d sessions, want 3: %+v", len(rep.Groups), rep.Groups)
	}
	// In order of first request.
	for i, want := range []string{"s-a", "s-b", "client-chosen"} {
		if rep.Groups[i].Key != want {
			t.Errorf("session %d = %q, want %q", i, rep.Groups[i].Key, want)
		}
	}
	a := rep.Groups[0]
	if a.Requests != 3 || a.Failed != 1 || a.GPURequests != 1 || a.FrontierRequests != 1 {
		t.Errorf("session s-a counts: %+v", a.Totals)
	}
	if !a.First.Equal(t0) || !a.Last.Equal(t0.Add(2*time.Minute)) {
		t.Errorf("session s-a spans %v to %v", a.First, a.Last)
	}
	// Only the Bedrock request is charged: 1M in at 1, 0.5M out at 2.
	if a.FrontierCostUSD == nil || *a.FrontierCostUSD != 2 {
		t.Errorf("session s-a Bedrock cost = %v, want 2", a.FrontierCostUSD)
	}
	if b := rep.Groups[1]; b.FrontierCostUSD == nil || *b.FrontierCostUSD != 0 {
		t.Errorf("a session on the GPU only costs %v on Bedrock, want 0", b.FrontierCostUSD)
	}
}

func TestSummarizeByDayAndModel(t *testing.T) {
	reqs, _ := fixture()
	day := Summarize("dev", t0, t0.Add(48*time.Hour), ByDay, testPrices, reqs, nil)
	if len(day.Groups) != 2 || day.Groups[0].Key != "2026-12-14" || day.Groups[1].Key != "2026-12-15" {
		t.Fatalf("days = %+v", day.Groups)
	}
	if day.Groups[0].Requests != 3 || day.Groups[1].Requests != 4 {
		t.Errorf("requests per day = %d, %d; want 3, 4", day.Groups[0].Requests, day.Groups[1].Requests)
	}

	model := Summarize("dev", t0, t0.Add(48*time.Hour), ByModel, testPrices, reqs, nil)
	if len(model.Groups) != 3 {
		t.Fatalf("models = %+v", model.Groups)
	}
	// Sorted by name; a request with no model is its own group.
	for i, want := range []string{"(none)", "dev-tiny", "qwen4-35b"} {
		if model.Groups[i].Key != want {
			t.Errorf("model %d = %q, want %q", i, model.Groups[i].Key, want)
		}
	}
}

func TestSummarizeTotalsMatchGroups(t *testing.T) {
	reqs, _ := fixture()
	for _, by := range []By{BySession, ByDay, ByModel} {
		rep := Summarize("dev", t0, t0.Add(48*time.Hour), by, testPrices, reqs, nil)
		var n, prompt, completion int
		for _, g := range rep.Groups {
			n += g.Requests
			prompt += g.PromptTokens
			completion += g.CompletionTokens
		}
		if n != rep.Total.Requests || prompt != rep.Total.PromptTokens || completion != rep.Total.CompletionTokens {
			t.Errorf("by %q: groups add up to %d/%d/%d, total is %d/%d/%d", by, n, prompt, completion,
				rep.Total.Requests, rep.Total.PromptTokens, rep.Total.CompletionTokens)
		}
	}
}

func TestSummarizeGPU(t *testing.T) {
	until := t0.Add(24 * time.Hour)
	cases := []struct {
		name                        string
		since                       time.Time
		ups                         []Uptime
		wantHours, wantCost, wantUn float64
	}{
		{"none", t0, nil, 0, 0, 0},
		{"ended", t0, []Uptime{{Start: t0, End: t0.Add(2 * time.Hour), SpotPrice: 1.25}}, 2, 2.5, 0},
		{"running counts until the end of the span", t0, []Uptime{{Start: t0.Add(20 * time.Hour), SpotPrice: 1}}, 4, 4, 0},
		{"clipped at both ends", t0.Add(time.Hour), []Uptime{{Start: t0, End: t0.Add(3 * time.Hour), SpotPrice: 2}}, 2, 4, 0},
		{"no price", t0, []Uptime{{Start: t0, End: t0.Add(time.Hour)}}, 1, 0, 1},
		{"outside the span", t0.Add(10 * time.Hour), []Uptime{{Start: t0, End: t0.Add(time.Hour), SpotPrice: 1}}, 0, 0, 0},
	}
	for _, c := range cases {
		rep := Summarize("dev", c.since, until, ByNone, testPrices, nil, c.ups)
		if rep.GPU.Hours != c.wantHours || rep.GPU.CostUSD != c.wantCost || rep.GPU.UnpricedHours != c.wantUn {
			t.Errorf("%s: GPU = %+v, want hours %v cost %v unpriced %v", c.name, rep.GPU, c.wantHours, c.wantCost, c.wantUn)
		}
	}
}

func TestSummarizeUnknownPrices(t *testing.T) {
	reqs, ups := fixture()
	rep := Summarize("dev", t0, t0.Add(48*time.Hour), ByNone, Prices{Fallback: "sonnet"}, reqs, ups)
	// There are Bedrock tokens and no price: the cost is unknown, not zero.
	if rep.Total.FrontierCostUSD != nil || rep.TotalCostUSD != nil {
		t.Errorf("costs with no price: Bedrock %v, total %v", rep.Total.FrontierCostUSD, rep.TotalCostUSD)
	}
	// With no Bedrock tokens, the missing price doesn't matter.
	onGPU := Summarize("dev", t0, t0.Add(48*time.Hour), ByNone, Prices{}, reqs[1:2], nil)
	if onGPU.Total.FrontierCostUSD == nil || *onGPU.Total.FrontierCostUSD != 0 || onGPU.TotalCostUSD == nil {
		t.Errorf("GPU-only costs: %v, %v", onGPU.Total.FrontierCostUSD, onGPU.TotalCostUSD)
	}
	// Unpriced GPU hours also leave the total unknown.
	unpriced := Summarize("dev", t0, t0.Add(time.Hour), ByNone, testPrices, nil, []Uptime{{Start: t0}})
	if unpriced.TotalCostUSD != nil {
		t.Errorf("total = %v with unpriced GPU hours", *unpriced.TotalCostUSD)
	}
}

// Cached prompt tokens are charged at their own prices; a missing cache
// price charges the input price.
func TestCachedTokensCost(t *testing.T) {
	reqs := []Request{{TS: t0, Backend: BackendBedrock, Status: 200, PromptTokens: 1_000_000, CompletionTokens: 100_000,
		CacheReadTokens: 600_000, CacheWriteTokens: 300_000}}
	p := Prices{Fallback: "kimi-k3.1", InPer1M: 4, OutPer1M: 20, CacheReadPer1M: 0.2, CacheWritePer1M: 5}
	rep := Summarize("dev", t0, t0.Add(time.Hour), ByNone, p, reqs, nil)
	// 0.1M plain at 4, 0.6M read at 0.2, 0.3M written at 5, 0.1M out at 20.
	if c := rep.Total.FrontierCostUSD; c == nil || *c != 0.4+0.12+1.5+2 {
		t.Errorf("cost = %v, want 4.02", c)
	}
	if rep.Total.FrontierCacheReadTokens != 600_000 || rep.Total.FrontierCacheWriteTokens != 300_000 || rep.Total.FallbackReasons != nil {
		t.Errorf("totals = %+v", rep.Total)
	}
	p.CacheWritePer1M = 0
	rep = Summarize("dev", t0, t0.Add(time.Hour), ByNone, p, reqs, nil)
	if c := rep.Total.FrontierCostUSD; c == nil || *c != 0.4+0.12+1.2+2 {
		t.Errorf("cost without a cache write price = %v, want 3.72", c)
	}
}

func TestSummarizeEmptyJSON(t *testing.T) {
	rep := Summarize("dev", t0, t0.Add(time.Hour), BySession, testPrices, nil, nil)
	b, err := json.Marshal(rep)
	if err != nil {
		t.Fatal(err)
	}
	var back map[string]any
	if err := json.Unmarshal(b, &back); err != nil {
		t.Fatal(err)
	}
	if groups, ok := back["groups"].([]any); !ok || len(groups) != 0 {
		t.Errorf("groups = %v: want an empty array, not null", back["groups"])
	}
}

func TestParseBy(t *testing.T) {
	for _, s := range []string{"", "session", "day", "model"} {
		if _, err := ParseBy(s); err != nil {
			t.Errorf("ParseBy(%q): %v", s, err)
		}
	}
	if _, err := ParseBy("hour"); err == nil {
		t.Error(`ParseBy("hour") succeeded`)
	}
}

// The report's JSON is an interface for scripts: golden files catch any
// change to its fields, order or rounding. `go test ./internal/meter -update`
// rewrites them.
func TestReportGolden(t *testing.T) {
	reqs, ups := fixture()
	since, until := t0, t0.Add(40*time.Hour)
	cases := map[string]Report{
		"by_session": Summarize("dev", since, until, BySession, testPrices, reqs, ups),
		"by_day":     Summarize("dev", since, until, ByDay, testPrices, reqs, ups),
		"by_model":   Summarize("dev", since, until, ByModel, testPrices, reqs, ups),
		"total":      Summarize("dev", since, until, ByNone, testPrices, reqs, ups),
		"no_prices":  Summarize("dev", since, until, ByNone, Prices{Fallback: "sonnet"}, reqs, ups),
	}
	for name, rep := range cases {
		got, err := json.MarshalIndent(rep, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, '\n')
		path := filepath.Join("testdata", name+".golden.json")
		if *update {
			if err := os.MkdirAll("testdata", 0o750); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, got, 0o644); err != nil { //nolint:gosec // G306: a test fixture, not a secret
				t.Fatal(err)
			}
			continue
		}
		want, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("%v (run with -update to create it)", err)
		}
		if string(got) != string(want) {
			t.Errorf("%s differs from %s; run with -update if the change is intended.\ngot:\n%s", name, path, got)
		}
	}
}

// A request a backup answered is priced at the backup's prices; one from a
// model the prices don't cover leaves the cost unknown.
func TestBackupsArePricedAtTheirOwn(t *testing.T) {
	p := Prices{Fallback: "kimi-k3.1", InPer1M: 4, OutPer1M: 20,
		Backups: map[string]Prices{"glm-5": {Fallback: "glm-5", InPer1M: 1, OutPer1M: 3}}}
	reqs := []Request{
		{TS: t0, Backend: BackendBedrock, Status: 200, PromptTokens: 1_000_000, CompletionTokens: 100_000, FrontierModel: "kimi-k3.1"},
		{TS: t0, Backend: BackendBedrock, Status: 200, PromptTokens: 1_000_000, CompletionTokens: 100_000, FrontierModel: "glm-5"},
		{TS: t0, Backend: BackendBedrock, Status: 200, PromptTokens: 1_000_000}, // before schema 4: the fallback
	}
	rep := Summarize("dev", t0, t0.Add(time.Hour), ByModel, p, reqs, nil)
	// 4 + 2 for Kimi K3.1, 1 + 0.3 for GLM 5, 4 for the older row.
	if c := rep.Total.FrontierCostUSD; c == nil || *c != 11.3 {
		t.Errorf("cost = %v, want 11.3", c)
	}
	reqs = append(reqs, Request{TS: t0, Backend: BackendBedrock, Status: 200, PromptTokens: 10, FrontierModel: "kimi-k2.5"})
	if c := Summarize("dev", t0, t0.Add(time.Hour), ByNone, p, reqs, nil).Total.FrontierCostUSD; c != nil {
		t.Errorf("cost with an unpriced backup = %v, want unknown", *c)
	}
}

// A hybrid request (Phase 10B) is a frontier request without a fallback
// reason: it is counted and priced apart, at the hybrid model's prices, and
// is still part of the frontier totals.
func TestHybridApartFromTheFallback(t *testing.T) {
	p := Prices{Fallback: "ergo", InPer1M: 1, OutPer1M: 2,
		Hybrid: &Prices{Fallback: "kimi-k3.1", InPer1M: 4, OutPer1M: 20}}
	reqs := []Request{
		{TS: t0, Model: "vramless/qwen4-35b", Backend: BackendBedrock, Status: 200, PromptTokens: 1_000_000, CompletionTokens: 100_000,
			FallbackReason: "cold", FrontierModel: "ergo"},
		{TS: t0, Model: "vramless/kimi-k3.1", Backend: BackendBedrock, Status: 200, PromptTokens: 500_000, CompletionTokens: 50_000,
			FrontierModel: "kimi-k3.1"},
		{TS: t0, Model: "vramless/qwen4-35b", Backend: BackendGPU, Status: 200, PromptTokens: 10, CompletionTokens: 1},
	}
	rep := Summarize("dev", t0, t0.Add(time.Hour), ByModel, p, reqs, nil)
	tot := rep.Total
	if tot.FrontierRequests != 2 || tot.HybridRequests != 1 || tot.FallbackRequests() != 1 ||
		tot.HybridPromptTokens != 500_000 || tot.HybridCompletionTokens != 50_000 || tot.FallbackReasons["cold"] != 1 {
		t.Errorf("totals = %+v", tot)
	}
	// Ergo: 1 + 0.2; Kimi K3.1: 2 + 1.
	if tot.HybridCostUSD == nil || *tot.HybridCostUSD != 3 || tot.FrontierCostUSD == nil || *tot.FrontierCostUSD != 4.2 {
		t.Errorf("hybrid cost %v, frontier cost %v; want 3 and 4.2", tot.HybridCostUSD, tot.FrontierCostUSD)
	}
	// --by model splits them.
	if len(rep.Groups) != 2 || rep.Groups[0].Key != "vramless/kimi-k3.1" || rep.Groups[0].HybridRequests != 1 ||
		rep.Groups[1].HybridRequests != 0 || rep.Groups[1].FallbackRequests() != 1 {
		t.Errorf("groups = %+v", rep.Groups)
	}
	// Without the hybrid model's prices its cost is unknown, never 0.
	p.Hybrid = nil
	if c := Summarize("dev", t0, t0.Add(time.Hour), ByNone, p, reqs, nil).Total.HybridCostUSD; c != nil {
		t.Errorf("hybrid cost without its prices = %v, want unknown", *c)
	}
}
