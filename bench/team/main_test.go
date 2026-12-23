package main

import (
	"strings"
	"testing"

	"github.com/momoElbn/vramless/bench/internal/live"
)

func good() Point {
	return Point{TTFTP95S: maxTTFTP95S, DecodeWorst: minDecode, CacheHit: minCacheHit}
}

func TestFailures(t *testing.T) {
	if f := failures(good()); len(f) != 0 {
		t.Errorf("at every limit: %v, want a pass", f)
	}
	for want, change := range map[string]func(*Point){
		"TTFT":      func(p *Point) { p.TTFTP95S += 0.1 },
		"slowest":   func(p *Point) { p.DecodeWorst -= 0.1 },
		"cache,":    func(p *Point) { p.CacheHit -= 0.01 },
		"preempted": func(p *Point) { p.Preemptions = 1 },
	} {
		p := good()
		change(&p)
		if f := failures(p); len(f) != 1 || !strings.Contains(f[0], want) {
			t.Errorf("%s: %v", want, f)
		}
	}
}

func TestSummarizeUsesTheSlowestSession(t *testing.T) {
	p := Point{CacheHit: 1}
	summarize(&p, [][]live.Turn{
		{{TTFTS: 1, DecodeTokensPerS: 100}, {TTFTS: 2, DecodeTokensPerS: 100}},
		{{TTFTS: 3, DecodeTokensPerS: 20}, {TTFTS: 4, DecodeTokensPerS: 20}},
	})
	if p.DecodeWorst != 20 || p.TTFTP95S != 4 || p.TTFTP50S != 2 || len(p.Turns) != 4 {
		t.Errorf("%+v", p)
	}
	if len(p.Failed) != 1 {
		t.Errorf("failed: %v, want only the slowest session", p.Failed)
	}
}

func TestUnitsHoldAtBothContexts(t *testing.T) {
	for _, c := range []struct{ at1M, at512K, want int }{{3, 7, 6}, {4, 7, 7}, {0, 3, 0}} {
		got := units([]Context{{Context: 1 << 20, MaxSessions: c.at1M}, {Context: 512 << 10, MaxSessions: c.at512K}})
		if got != c.want {
			t.Errorf("%d at 1M, %d at 512K: %d units, want %d", c.at1M, c.at512K, got, c.want)
		}
	}
}
