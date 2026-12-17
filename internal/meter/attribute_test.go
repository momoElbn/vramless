package meter

import (
	"math"
	"testing"
	"time"
)

var d0 = time.Date(2026, 12, 10, 10, 0, 0, 0, time.UTC)

func at(minutes float64) time.Time { return d0.Add(time.Duration(minutes * float64(time.Minute))) }

func sessionReq(session string, minute float64, backend string) Request {
	r := Request{TS: at(minute), Stack: "dev", Model: "qwen4-35b", Backend: backend, Status: 200, SessionID: session, PromptTokens: 100, CompletionTokens: 10}
	if Frontier(backend) {
		r.FallbackReason = "cold"
	}
	return r
}

func near(t *testing.T, name string, got, want float64) {
	t.Helper()
	if math.Abs(got-want) > 1e-5 {
		t.Errorf("%s = %v, want %v", name, got, want)
	}
}

// Two sessions overlap for 15 minutes: they share that time equally, each pays
// for its own, and the idle timeout after the last request is the idle tail.
func TestGPUSharedByOverlappingSessions(t *testing.T) {
	reqs := []Request{
		sessionReq("a", 0, BackendGPU), sessionReq("a", 30, BackendGPU), // a: 10:00 to 10:30
		sessionReq("b", 15, BackendGPU), sessionReq("b", 45, BackendGPU), // b: 10:15 to 10:45
	}
	for i := range reqs {
		reqs[i].Duration = 0
	}
	ups := []Uptime{{Stack: "dev", InstanceID: "i-1", Start: at(0), End: at(60), SpotPrice: 2}}
	rep := Summarize("dev", at(-60), at(120), BySession, testPrices, reqs, ups)

	a, b := rep.Groups[0].GPU, rep.Groups[1].GPU
	near(t, "a hours", a.Hours, 0.375) // 15 min alone, 15 min shared
	near(t, "a cost", a.CostUSD, 0.75)
	near(t, "b hours", b.Hours, 0.375)
	near(t, "b cost", b.CostUSD, 0.75)
	near(t, "idle hours", rep.IdleTail.Hours, 0.25) // 10:45 to 11:00
	near(t, "idle cost", rep.IdleTail.CostUSD, 0.5)
	near(t, "whole", rep.GPU.Hours, 1)
	near(t, "shares and tail add up", a.Hours+b.Hours+rep.IdleTail.Hours, rep.GPU.Hours)
	near(t, "costs add up", a.CostUSD+b.CostUSD+rep.IdleTail.CostUSD, rep.GPU.CostUSD)
}

// A session the fallback answered entirely still pays for the boot it caused:
// its window starts before the instance does.
func TestGPUFallbackOnlySessionPaysForTheBoot(t *testing.T) {
	reqs := []Request{
		sessionReq("cold", -2, BackendBedrock), // the request that woke the GPU, two minutes before it started
		sessionReq("cold", 5, BackendBedrock),
	}
	ups := []Uptime{{Stack: "dev", InstanceID: "i-1", Start: at(0), End: at(20), SpotPrice: 3}}
	rep := Summarize("dev", at(-60), at(60), BySession, testPrices, reqs, ups)

	g := rep.Groups[0]
	if g.GPURequests != 0 || g.FrontierRequests != 2 {
		t.Fatalf("the session isn't fallback-only: %+v", g.Totals)
	}
	near(t, "hours", g.GPU.Hours, 5.0/60) // from the start of the instance to the last request
	near(t, "cost", g.GPU.CostUSD, 0.25)
	near(t, "idle", rep.IdleTail.Hours, 15.0/60)
	if g.TotalCostUSD == nil {
		t.Fatal("no total with a known frontier price")
	}
	near(t, "total", *g.TotalCostUSD, *g.FrontierCostUSD+0.25)
}

// Instance time before the span and after it isn't counted, and a price that
// isn't known leaves the hours unpriced rather than free.
func TestGPUAttributionClipsAndKeepsUnpricedHours(t *testing.T) {
	reqs := []Request{sessionReq("a", 10, BackendGPU)}
	reqs[0].Duration = 5 * time.Minute
	ups := []Uptime{
		{Stack: "dev", InstanceID: "i-1", Start: at(-30), End: at(30), SpotPrice: 0}, // no price recorded
	}
	rep := Summarize("dev", at(0), at(20), BySession, testPrices, reqs, ups)
	near(t, "whole", rep.GPU.Hours, 20.0/60)
	near(t, "unpriced", rep.GPU.UnpricedHours, 20.0/60)
	g := rep.Groups[0]
	if g.TotalCostUSD != nil {
		t.Errorf("a total of %v although the GPU's hours have no price", *g.TotalCostUSD)
	}
	near(t, "session + idle", g.GPU.Hours+rep.IdleTail.Hours, rep.GPU.Hours)
	near(t, "the session's unpriced hours", g.GPU.UnpricedHours, g.GPU.Hours)
}

// --by day gives each UTC day the instances' running time on it, requests or
// not, and --by model has no share to give.
func TestGPUByDayAndByModel(t *testing.T) {
	midnight := time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC)
	reqs := []Request{
		{TS: midnight.Add(-time.Hour), Stack: "dev", Model: "m", Backend: BackendGPU, Status: 200},
		{TS: midnight.Add(time.Hour), Stack: "dev", Model: "m", Backend: BackendGPU, Status: 200},
	}
	ups := []Uptime{{Stack: "dev", InstanceID: "i-1", Start: midnight.Add(-90 * time.Minute), End: midnight.Add(30 * time.Minute), SpotPrice: 1}}
	rep := Summarize("dev", midnight.Add(-24*time.Hour), midnight.Add(24*time.Hour), ByDay, testPrices, reqs, ups)
	if len(rep.Groups) != 2 {
		t.Fatalf("%d days, want 2", len(rep.Groups))
	}
	near(t, "the first day", rep.Groups[0].GPU.Hours, 1.5)
	near(t, "the second day", rep.Groups[1].GPU.Hours, 0.5)
	if rep.IdleTail != nil {
		t.Error("a day has no idle tail")
	}
	rep = Summarize("dev", midnight.Add(-24*time.Hour), midnight.Add(24*time.Hour), ByModel, testPrices, reqs, ups)
	if rep.Groups[0].GPU != nil || rep.IdleTail != nil {
		t.Error("--by model has a GPU share")
	}
}

func TestWithFixed(t *testing.T) {
	ups := []Uptime{{Stack: "dev", InstanceID: "i-1", Start: at(0), End: at(120), SpotPrice: 1}} // 2 h
	rep := Summarize("dev", at(0), at(0).Add(730*time.Hour), ByNone, testPrices, nil, ups)
	rep.WithFixed(250, 50, FixedPrices{DiskPerGBMonth: 0.1, IPv4PerHour: 0.01, StoragePerGBMonth: 0.03})
	f := rep.Fixed
	near(t, "disk", f.DiskUSD, 250*0.1*2/730)
	near(t, "ipv4", f.IPv4USD, 0.02)
	near(t, "storage, a whole month", f.StorageUSD, 1.5)
	near(t, "sum", f.CostUSD, f.DiskUSD+f.IPv4USD+f.StorageUSD)
	if !f.Complete {
		t.Error("all prices known, yet incomplete")
	}
	if f.TotalWithFixedUSD == nil || rep.TotalCostUSD == nil {
		t.Fatal("no totals")
	}
	near(t, "total with fixed", *f.TotalWithFixedUSD, *rep.TotalCostUSD+f.CostUSD)

	rep.WithFixed(250, 50, FixedPrices{DiskPerGBMonth: 0.1})
	if rep.Fixed.Complete {
		t.Error("a missing price left it complete")
	}
}

func TestStalePrices(t *testing.T) {
	now := time.Date(2026, 12, 17, 0, 0, 0, 0, time.UTC)
	got := StalePrices(map[string]string{"a": "2026-09-17", "b": "2026-09-18", "c": "", "d": "garbage"}, now, 90*24*time.Hour)
	if len(got) != 1 || got["a"] != "2026-09-17" {
		t.Errorf("stale = %v, want only a (91 days old)", got)
	}
}
