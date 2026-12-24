package main

import (
	"fmt"
	"io"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/momoElbn/vramless/internal/pricing"
	"github.com/momoElbn/vramless/internal/ui"
)

// fakePrices are made up; no real price is written in the tests.
var fakePrices = pricing.Prices{SpotLow: 0.10, SpotHigh: 0.20, DiskPerGBMonth: 1.00, IPv4PerHour: 0.01}

func priceDoc(usage, usd string) string {
	return fmt.Sprintf(`{"product":{"attributes":{"usagetype":%q}},"terms":{"OnDemand":{"T1":{"priceDimensions":{"D1":{"pricePerUnit":{"USD":%q}}}}}}}`, usage, usd)
}

// withPrices gives the fake region fakePrices.
func (h *harness) withPrices() {
	h.cloud.Update(func() {
		h.cloud.SpotPrices = map[string]map[string]string{
			"m7i.xlarge": {"ca-central-1a": "0.10"}, "m6i.xlarge": {"ca-central-1b": "0.20"},
		}
		h.cloud.PriceList = map[string][]string{
			"AmazonEC2": {priceDoc("CAN1-EBS:VolumeUsage.gp3", "1.00")},
			"AmazonVPC": {priceDoc("CAN1-PublicIPv4:InUseAddress", "0.01")},
		}
	})
}

func TestEstimateMonth(t *testing.T) {
	e := estimateMonth(usage{daysPerWeek: 3, hoursPerDay: 2}, 15*time.Minute, 40, fakePrices)
	hours := 3 * 52.0 / 12 * 2.25
	extra := hours*0.01 + 40*1.00*hours/730
	near := func(a, b float64) bool { return math.Abs(a-b) < 1e-9 }
	if !near(e.hours, hours) || !near(e.low, hours*0.10+extra) || !near(e.high, hours*0.20+extra) || !e.extras {
		t.Errorf("estimate = %+v", e)
	}
	// Without the price list, the instance alone.
	e = estimateMonth(usage{daysPerWeek: 3, hoursPerDay: 2}, 15*time.Minute, 40, pricing.Prices{SpotLow: 0.10, SpotHigh: 0.20})
	if e.extras || !near(e.high, hours*0.20) {
		t.Errorf("estimate without the price list = %+v", e)
	}
}

func TestDollars(t *testing.T) {
	for v, want := range map[float64]string{0.0783: "$0.078", 0.5: "$0.50", 4.825: "$4.83", 123.4: "$123"} {
		if got := dollars(v); got != want {
			t.Errorf("dollars(%v) = %q, want %q", v, got, want)
		}
	}
	if got := moneyRange(4.821, 4.824); got != "$4.82" {
		t.Errorf("moneyRange of one amount = %q", got)
	}
}

func TestUpFirstSetupShowsTheEstimate(t *testing.T) {
	h := newHarness(t)
	h.withPrices()
	out := h.mustUp("--model", "dev-tiny", "--yes", "--no-code", "--days-per-week", "3", "--hours-per-day", "2")
	e := estimateMonth(usage{3, 2}, 15*time.Minute, 40, fakePrices)
	contains(t, out, "Estimated cost:", "≈ "+moneyRange(e.low, e.high)+" a month",
		"29 h a month: 3 days a week, 2 hours a day, plus 15m idle",
		"Spot m7i.xlarge or m6i.xlarge at $0.10–$0.20 an hour now",
		"with its 40 GiB disk and public IPv4 address",
		"Not in it: the weights in S3 and the logs")
	if strings.Contains(out, "How many days") {
		t.Error("flags and --yes answer the questions, yet they were asked")
	}

	// The setup is there now: the next up says what an hour costs, and asks
	// nothing about usage.
	h.cloud.Update(func() { h.cloud.Groups["vramless-dev-gpu"].Desired = 0 })
	out = h.mustUp("--yes", "--no-code")
	contains(t, out, "Spot m7i.xlarge or m6i.xlarge: $0.10–$0.20 an hour while it runs")
	if strings.Contains(out, "Estimated cost") {
		t.Errorf("a second up showed the monthly estimate:\n%s", out)
	}
}

func TestUpAsksAboutUsageOnATerminal(t *testing.T) {
	h := newHarness(t)
	h.withPrices()
	h.env.terminal = func(io.Reader) bool { return true }
	out, err := h.run(newUpCmd(h.load, h.env), "6\n8\ny\n", "--model", "dev-tiny", "--no-code")
	if err != nil {
		t.Fatalf("up: %v\n%s", err, out)
	}
	contains(t, out, "How many days a week do you code with AI?", "About how many hours on those days?",
		"You code with AI 6 days a week, about 8 hours a day", "6 days a week, 8 hours a day, plus 15m idle",
		"Create this and start the instance? [y/N]")
}

func TestUpWithoutPricesSaysWhatIsBilled(t *testing.T) {
	h := newHarness(t) // the fake region has no Spot price
	out := h.mustUp("--model", "dev-tiny", "--yes", "--no-code")
	contains(t, out, "What AWS bills:", "while it runs: a Spot m7i.xlarge or m6i.xlarge",
		"No estimate: AWS has no current Spot price")
	if strings.Contains(out, "≈") || strings.Contains(out, "$0") {
		t.Errorf("an amount without a price:\n%s", out)
	}
}

func TestUpRefusesImpossibleUsage(t *testing.T) {
	h := newHarness(t)
	for _, args := range [][]string{{"--days-per-week", "8"}, {"--hours-per-day", "25"}} {
		if _, err := h.up(append(args, "--dry-run")...); err == nil || !strings.Contains(err.Error(), args[0]) {
			t.Errorf("up %v: err = %v", args, err)
		}
	}
}

// The compact view: what a person sees on a terminal, once the redraws are
// done.
func TestUpOnATerminal(t *testing.T) {
	h := newHarness(t)
	h.withPrices()
	h.env.screen = func(io.Writer) ui.Env { return ui.Env{Terminal: true, UTF8: true, Width: 100} }
	out := h.mustUp("--model", "dev-tiny", "--yes", "--no-code", "--days-per-week", "3", "--hours-per-day", "2")
	got := seen(t, h, out)
	golden(t, "up_terminal.golden.txt", got)
	if !strings.Contains(got, "██╗") || strings.Contains(got, "vramless  dev  ·") {
		t.Error("the first setup doesn't open with the headline")
	}

	// A later session opens with the headline too (#23), then the cards, and
	// the Spot range sits next to the instance step.
	h.cloud.Update(func() { h.cloud.Groups["vramless-dev-gpu"].Desired = 0 })
	again := seen(t, h, h.mustUp("--yes", "--no-code"))
	if !strings.Contains(again, "██╗") || strings.Contains(again, "vramless  dev  ·") {
		t.Errorf("a later up doesn't open with the headline:\n%s", again)
	}
	for _, want := range []string{"╭─ Model", "dev-tiny", "╭─ Fallback", "Bedrock · US", "Instance started  Spot $0.10–$0.20/h"} {
		if !strings.Contains(again, want) {
			t.Errorf("a later up lacks %q:\n%s", want, again)
		}
	}
	// The notes the plain output keeps stay out of the compact view.
	for _, note := range []string{"Bedrock doesn't use", "Frontier model:", "data retention", "is busy, the next request", "an hour while it runs"} {
		if strings.Contains(again, note) {
			t.Errorf("the compact view shows the note %q:\n%s", note, again)
		}
	}
	for _, detail := range []string{"terraform", "s3://", "203.0.113.7", "Saved ", "launched"} {
		if strings.Contains(got, detail) {
			t.Errorf("the compact view shows %q", detail)
		}
	}
}

// The first plain `up` of a stack on a terminal runs the guided setup (#23):
// the same questions as init, then goes on to create and start.
func TestFirstUpOnATerminalIsGuided(t *testing.T) {
	h := newHarness(t)
	h.withPrices()
	h.env.terminal = func(io.Reader) bool { return true }
	// No frontier model (4), then the usage questions (3 days, 2 hours) and
	// the confirmation.
	out, err := h.run(newUpCmd(h.load, h.env), "\n4\n3\n2\ny\n", "--no-code")
	if err != nil {
		t.Fatalf("up: %v\n%s", err, out)
	}
	contains(t, out, "Should a frontier model help your GPU model?", "Saved ", "Create this and start the instance? [y/N]")
	contains(t, h.configFile(), "model: dev-tiny", `fallback: "off"`)

	// A flag that says what to serve skips it; so does --yes.
	h = newHarness(t)
	h.env.terminal = func(io.Reader) bool { return true }
	if out, err := h.run(newUpCmd(h.load, h.env), "", "--model", "dev-tiny", "--yes", "--no-code"); err != nil || strings.Contains(out, "Should a frontier model help") {
		t.Errorf("a flag still asked: %v\n%s", err, out)
	}
}
