package meter

import (
	"slices"
	"time"
)

// A window is the span of time a group of requests (a session, a day) was
// active: from its first request to the end of its last one.
type window struct{ start, end time.Time }

// attribute shares the GPU's running time among the groups' windows (Phase 11).
//
// Every instance's time is cut at the edges of the windows. In each piece,
// the windows that cover it share its cost equally; a piece no window covers
// is the idle tail: the time an instance ran while nobody was asking, which
// is mostly the idle timeout before it turned itself off. A session that
// woke the GPU pays for the boot, because its window starts before the
// instance does, and a session answered entirely by the fallback in the
// meantime pays for it too: it was what the GPU was started for.
//
// The windows are keyed by group; the result holds each key's share and the
// idle tail. The shares and the tail add up to the instances' time inside
// [since, until).
func attribute(windows map[string]window, ups []Uptime, since, until time.Time) (map[string]*GPU, GPU) {
	shares := make(map[string]*GPU, len(windows))
	for k := range windows {
		shares[k] = &GPU{}
	}
	var idle GPU
	add := func(g *GPU, hours, price float64) {
		g.Hours += hours
		if price > 0 {
			g.CostUSD += hours * price
		} else {
			g.UnpricedHours += hours
		}
	}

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

		// The edges inside the instance's time, in order.
		edges := []time.Time{start, end}
		for _, w := range windows {
			for _, t := range []time.Time{w.start, w.end} {
				if t.After(start) && t.Before(end) {
					edges = append(edges, t)
				}
			}
		}
		slices.SortFunc(edges, func(a, b time.Time) int { return a.Compare(b) })
		edges = slices.CompactFunc(edges, func(a, b time.Time) bool { return a.Equal(b) })

		for i := 1; i < len(edges); i++ {
			a, b := edges[i-1], edges[i]
			hours := b.Sub(a).Hours()
			var covering []string
			for k, w := range windows {
				if !w.start.After(a) && !w.end.Before(b) {
					covering = append(covering, k)
				}
			}
			if len(covering) == 0 {
				add(&idle, hours, u.SpotPrice)
				continue
			}
			for _, k := range covering {
				add(shares[k], hours/float64(len(covering)), u.SpotPrice)
			}
		}
	}

	round := func(g *GPU) {
		g.Hours, g.CostUSD, g.UnpricedHours = round6(g.Hours), round6(g.CostUSD), round6(g.UnpricedHours)
	}
	for _, g := range shares {
		round(g)
	}
	round(&idle)
	return shares, idle
}

// dayWindows are the UTC days that groups cover, whole: a day's GPU cost is
// what the instances ran that day, requests or not.
func dayWindow(day string) (window, bool) {
	d, err := time.Parse(time.DateOnly, day)
	if err != nil {
		return window{}, false
	}
	return window{start: d, end: d.Add(24 * time.Hour)}, true
}
