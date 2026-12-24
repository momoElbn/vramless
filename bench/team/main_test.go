package main

import (
	"slices"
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

// A question holds everything said before it, unchanged: that is what the
// engine finds in its cache.
func TestASessionGrows(t *testing.T) {
	s := newSession("the files")
	var before []live.Message
	for _, answer := range []string{"first", "", "third"} {
		q := s.question("news")
		if len(q) != len(before)+1 && before != nil {
			t.Fatalf("a question of %d messages after a conversation of %d", len(q), len(before))
		}
		if !slices.Equal(q[:len(before)], before) {
			t.Errorf("the conversation changed: %v, was %v", q, before)
		}
		s.answered(q, answer)
		before = slices.Clone(s.said)
		if last := before[len(before)-1]; last.Role != "assistant" || last.Content == "" {
			t.Errorf("the conversation ends in %+v", last)
		}
	}
}

func TestRoomLastsUntilTheLastSession(t *testing.T) {
	const most = 14
	for n := 1; n <= most; n++ {
		questions := 1 + rounds*(most-n+1)
		if left := room(n, most) - questions*turnTokens; left != headroom {
			t.Errorf("session %d: %d tokens left at the end, want %d", n, left, headroom)
		}
	}
}
