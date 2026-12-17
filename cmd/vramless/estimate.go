package main

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/momoElbn/vramless/internal/awsx"
	"github.com/momoElbn/vramless/internal/config"
	"github.com/momoElbn/vramless/internal/pricing"
	"github.com/momoElbn/vramless/internal/ui"
)

const (
	// weeksPerMonth is the calendar's average.
	weeksPerMonth = 52.0 / 12
	// hoursPerMonth is the month AWS bills a GB-month price over.
	hoursPerMonth = 730
	// The answers --yes takes.
	defaultDaysPerWeek = 5
	defaultHoursPerDay = 4
)

// usage is how much the person codes with AI, which the estimate needs.
type usage struct{ daysPerWeek, hoursPerDay int }

// estimate is what a month of that usage costs at the prices AWS gives now.
type estimate struct {
	hours     float64 // instance hours a month
	low, high float64 // USD a month, over the Spot prices now
	extras    bool    // the disk and the public address are in it
}

// estimateMonth assumes the instance runs for the coding hours of each day,
// then for the idle timeout before it turns itself off.
func estimateMonth(u usage, idle time.Duration, rootGB int, p pricing.Prices) estimate {
	hours := float64(u.daysPerWeek) * weeksPerMonth * (float64(u.hoursPerDay) + idle.Hours())
	e := estimate{hours: hours, low: hours * p.SpotLow, high: hours * p.SpotHigh}
	if p.DiskPerGBMonth > 0 && p.IPv4PerHour > 0 {
		extra := hours*p.IPv4PerHour + float64(rootGB)*p.DiskPerGBMonth*hours/hoursPerMonth
		e.low, e.high, e.extras = e.low+extra, e.high+extra, true
	}
	return e
}

// askUsage asks how much the person codes with AI, unless the flags say or
// there is no one to ask: then the flags or the defaults answer.
func askUsage(ctx context.Context, u *ui.UI, p ui.Prompter, o upOptions, interactive bool) (usage, error) {
	use := usage{daysPerWeek: o.daysPerWeek, hoursPerDay: o.hoursPerDay}
	if use.daysPerWeek == 0 {
		use.daysPerWeek = defaultDaysPerWeek
		if interactive {
			v, err := p.Pick(ctx, "How many days a week do you code with AI?", numberOptions(1, 7, "day"), strconv.Itoa(defaultDaysPerWeek))
			if err != nil {
				return use, err
			}
			use.daysPerWeek, _ = strconv.Atoi(v)
		}
	}
	if use.hoursPerDay == 0 {
		use.hoursPerDay = defaultHoursPerDay
		if interactive {
			v, err := p.Pick(ctx, "About how many hours on those days?", numberOptions(1, 12, "hour"), strconv.Itoa(defaultHoursPerDay))
			if err != nil {
				return use, err
			}
			use.hoursPerDay, _ = strconv.Atoi(v)
		}
	}
	if interactive {
		if !u.Pretty() {
			u.Linef("") // after the plan in --verbose
		}
		u.Donef("You code with AI %s a week, about %s a day", plural(use.daysPerWeek, "day"), plural(use.hoursPerDay, "hour"))
	}
	return use, nil
}

func validUsage(o upOptions) error {
	if o.daysPerWeek < 0 || o.daysPerWeek > 7 {
		return fmt.Errorf("--days-per-week %d: from 1 to 7", o.daysPerWeek)
	}
	if o.hoursPerDay < 0 || o.hoursPerDay > 24 {
		return fmt.Errorf("--hours-per-day %d: from 1 to 24", o.hoursPerDay)
	}
	return nil
}

func numberOptions(from, to int, unit string) []ui.Option {
	out := make([]ui.Option, 0, to-from+1)
	for n := from; n <= to; n++ {
		out = append(out, ui.Option{Label: plural(n, unit), Value: strconv.Itoa(n)})
	}
	return out
}

func plural(n int, unit string) string {
	if n == 1 {
		return "1 " + unit
	}
	return strconv.Itoa(n) + " " + unit + "s"
}

// showCost frames what the setup costs: the estimate for the person's usage
// at today's prices when AWS gives them, and what is billed in any case.
func showCost(u *ui.UI, d deployment, mirrored bool, use *usage, prices pricing.Prices, priceErr error) {
	types := strings.Join(d.profile.InstanceTypes, " or ")
	var lines []string
	title := "What AWS bills"
	if use != nil && priceErr == nil {
		title = "Estimated cost"
		e := estimateMonth(*use, d.stack.IdleTimeout.Std(), d.profile.RootGB, prices)
		lines = append(lines,
			u.Accent(u.Bold("≈ "+moneyRange(e.low, e.high)+" a month")),
			"",
			fmt.Sprintf("%.0f h a month: %s a week, %s a day, plus %s idle", e.hours,
				plural(use.daysPerWeek, "day"), plural(use.hoursPerDay, "hour"), d.stack.IdleTimeout),
			fmt.Sprintf("Spot %s at %s an hour now", types, moneyRange(prices.SpotLow, prices.SpotHigh)),
		)
		if e.extras {
			lines = append(lines, fmt.Sprintf("with its %d GiB disk and public IPv4 address", d.profile.RootGB))
		} else {
			lines = append(lines, fmt.Sprintf("without its %d GiB disk and public IPv4 address: the AWS price list couldn't be read", d.profile.RootGB))
		}
		lines = append(lines, u.Dim("Not in it: the weights in S3 and the logs. Spot prices change."))
	} else {
		lines = append(lines,
			fmt.Sprintf("while it runs: a Spot %s, its %d GiB disk and public IPv4 address", types, d.profile.RootGB),
			"while it's off: the weights in S3 and the logs",
		)
		if priceErr != nil && !errors.Is(priceErr, errNoUsage) {
			lines = append(lines, u.Dim("No estimate: "+priceErr.Error()))
		}
	}
	if u.Pretty() {
		// The cards above say what the frontier models cost and where they
		// run, so the box keeps to what the GPU bills.
		lines = append(lines, "",
			fmt.Sprintf("Turns itself off after %s without a request (%s at most).", d.stack.IdleTimeout, d.stack.MaxUptime))
		if !mirrored {
			lines = append(lines, "The first start copies the model into your bucket.")
		}
		u.Box(title, lines...)
		return
	}
	lines = append(lines, "",
		fmt.Sprintf("It turns itself off after %s without a request, and after %s at the latest.", d.stack.IdleTimeout, d.stack.MaxUptime))
	if !mirrored {
		what := d.model.HFRepo
		if len(d.model.Files) > 0 {
			what = strings.Join(d.model.Files, ", ") + " of " + what
		}
		lines = append(lines, fmt.Sprintf("The first start copies %s from Hugging Face into your bucket.", what))
	}
	if d.model.LocalFiles() {
		lines = append(lines, "Each start copies the model from the bucket to the instance's disk, where "+d.model.EngineTitle()+" reads it.")
	}
	if d.stack.Fallback != config.FallbackOff {
		when := "While the GPU is off or busy"
		if d.stack.ColdPolicy != config.ColdFallback {
			when = "When the GPU is busy or fails (cold_policy: " + string(d.stack.ColdPolicy) + ")"
		}
		line := fmt.Sprintf("%s, %s answers through %s, per token", when, d.frontier.Name, d.via)
		if d.via == "OpenRouter" {
			line += " (`vramless models` shows its cost level; `vramless status` what the key spent)"
		}
		if p := d.route.Prices; d.via == "Bedrock" && p.Known() {
			line += fmt.Sprintf(": $%s in, $%s out per 1M (catalog, %s)", perMillion(p.In), perMillion(p.Out), d.frontier.PriceDate)
		}
		lines = append(lines, line+".")
	}
	if h := d.hybrid; h != nil {
		lines = append(lines, hybridCostLine(*h))
	}
	u.Box(title, lines...)
}

// hybridCostLine says what the plan agent's requests cost: the catalog's
// prices per 1M tokens, never a monthly figure, as no committed measurement
// says yet how many tokens a session's planning takes.
func hybridCostLine(h frontierUse) string {
	name := h.fb.Name
	if h.api != nil {
		name = h.api.Model
	}
	line := fmt.Sprintf("opencode's plan agent: %s through %s, per token", name, h.via)
	switch p := h.route.Prices; {
	case h.via == "Bedrock" && p.Known():
		line += fmt.Sprintf(": $%s in, $%s out per 1M (catalog, %s)", perMillion(p.In), perMillion(p.Out), h.fb.PriceDate)
	case h.via == "OpenRouter":
		line += " (`vramless models` shows its cost level)"
	case h.api != nil:
		line += " at your provider's prices"
	}
	return line + ", not in the estimate."
}

// errNoUsage is a cost shown without asking about usage.
var errNoUsage = errors.New("no usage")

// hourlyNote says what starting the instance costs an hour, for an up that
// only starts it, and returns the Spot range for the compact view, which
// shows it next to the instance step instead of a sentence. It says nothing
// when AWS gives no price.
func hourlyNote(ctx context.Context, u *ui.UI, clients *awsx.Clients, d deployment) string {
	p, err := pricing.Now(ctx, clients, d.profile.InstanceTypes)
	if err != nil {
		return ""
	}
	u.Detailf("Spot %s: %s an hour while it runs; it turns itself off after %s without a request.",
		strings.Join(d.profile.InstanceTypes, " or "), moneyRange(p.SpotLow, p.SpotHigh), d.stack.IdleTimeout)
	return spotRange(p)
}

// spotRange is the Spot price range of the instance types, per hour:
// "Spot $0.37–$2.20/h".
func spotRange(p pricing.Prices) string {
	return "Spot " + moneyRange(p.SpotLow, p.SpotHigh) + "/h"
}

// moneyRange writes "$0.08–$0.09", or one amount when both round the same.
func moneyRange(low, high float64) string {
	a, b := dollars(low), dollars(high)
	if a == b {
		return a
	}
	return a + "–" + b
}

// dollars writes cents under $10, whole dollars above, and a third decimal
// under 10 cents, where an hour's price lives.
func dollars(v float64) string {
	switch {
	case v < 0.1:
		return fmt.Sprintf("$%.3f", v)
	case v < 10:
		return fmt.Sprintf("$%.2f", v)
	}
	return fmt.Sprintf("$%.0f", v)
}

// perMillion writes a price per 1M tokens without trailing zeros: 4.4, 0.011, 22.
func perMillion(v float64) string {
	return strconv.FormatFloat(v, 'f', -1, 64)
}
