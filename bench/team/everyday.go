package main

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/momoElbn/vramless/bench/internal/live"
)

// The everyday scenario: conversations of an ordinary size, more and more of
// them, and what a teammate who opens a very long one does to the others.
const (
	everydayTokens = 100_000 // a conversation's size when it starts; it grows from there
	neighbours     = 4       // sessions coding while another loads its context
)

// everydaySteps are the numbers of sessions tried, in turn.
var everydaySteps = []int{1, 2, 4, 8, 12, 16, 24, 32}

// EverydayResult is the scenario's file, team-everyday-<date>.json.
type EverydayResult struct {
	Setup
	StartTokens int     `json:"conversation_start_tokens"`
	MaxSessions int     `json:"max_sessions"` // the largest N tried that passed
	StoppedBy   string  `json:"stopped_by"`
	Points      []Point `json:"points"`
	Loads       []Load  `json:"while_a_teammate_loads"`
}

// Load is what the neighbours see while another session's context is read.
type Load struct {
	LoadedTokens int     `json:"loaded_tokens"`
	LoadTTFTS    float64 `json:"load_ttft_s"` // the wait of the teammate who loads
	Neighbours   int     `json:"neighbours"`
	Before       Speed   `json:"neighbours_before"`
	During       Speed   `json:"neighbours_during"`
}

// Speed sums up some turns.
type Speed struct {
	Turns     int     `json:"turns"`
	TTFTP50S  float64 `json:"ttft_p50_s"`
	TTFTP95S  float64 `json:"ttft_p95_s"`
	TTFTMaxS  float64 `json:"ttft_max_s"`
	DecodeP50 float64 `json:"decode_p50_tokens_per_s"`
	DecodeMin float64 `json:"decode_min_tokens_per_s"`
}

func speed(turns []live.Turn) Speed {
	var ttft, decode []float64
	for _, t := range turns {
		ttft, decode = append(ttft, t.TTFTS), append(decode, t.DecodeTokensPerS)
	}
	if len(turns) == 0 {
		return Speed{}
	}
	return Speed{
		Turns: len(turns), TTFTP50S: percentile(ttft, 0.5), TTFTP95S: percentile(ttft, 0.95), TTFTMaxS: slices.Max(ttft),
		DecodeP50: percentile(decode, 0.5), DecodeMin: slices.Min(decode),
	}
}

// asker asks one session its next question.
type asker func(ctx context.Context, i int) (live.Turn, error)

// keepAsking has n sessions ask one question after another until stop closes,
// and returns the turns. Each asks at least once.
func keepAsking(ctx context.Context, n int, ask asker, stop <-chan struct{}) ([]live.Turn, error) {
	var mu sync.Mutex
	var wg sync.WaitGroup
	var turns []live.Turn
	var failed error
	for i := range n {
		wg.Go(func() {
			for {
				t, err := ask(ctx, i)
				mu.Lock()
				if err != nil {
					failed = err
				} else {
					turns = append(turns, t)
				}
				mu.Unlock()
				if err != nil {
					return
				}
				select {
				case <-stop:
					return
				default:
				}
			}
		})
	}
	wg.Wait()
	return turns, failed
}

func runEveryday(ctx context.Context, st *live.Stack, c *corpus, r *EverydayResult, save func() error) error {
	perToken := 3.0
	var all []*session
	r.StartTokens, r.StoppedBy = everydayTokens, fmt.Sprintf("the most tried, %d", everydaySteps[len(everydaySteps)-1])
	for _, n := range everydaySteps {
		p := Point{Sessions: n}
		for len(all) < n {
			s, load, err := open(ctx, st, c, everydayTokens, 0, &perToken)
			if err != nil {
				return err
			}
			p.Load = load
			all = append(all, s)
		}
		if err := together(ctx, st, c, all, &p); err != nil {
			return err
		}
		r.Points = append(r.Points, p)
		fmt.Printf("%d sessions of 100K: TTFT p50 %.1f p95 %.1f s | %.0f tokens/s each, slowest %.0f, %.0f in all | cache hit %.1f%%, peak use %.0f%% | %s\n",
			n, p.TTFTP50S, p.TTFTP95S, p.DecodeP50, p.DecodeWorst, p.TotalPerS, 100*p.CacheHit, 100*p.KVUsagePeak, strings.Join(p.Failed, "; "))
		if len(p.Failed) > 0 {
			r.StoppedBy = strings.Join(p.Failed, "; ")
			break
		}
		r.MaxSessions = n
		if err := save(); err != nil {
			return err
		}
	}

	var news sync.Mutex // the corpus isn't safe for several sessions at once
	near := all[:min(neighbours, len(all))]
	ask := func(ctx context.Context, i int) (live.Turn, error) {
		news.Lock()
		text, err := c.take(turnBytes)
		news.Unlock()
		if err != nil {
			return live.Turn{}, err
		}
		return near[i].ask(ctx, st, text)
	}
	for _, size := range []int{512 << 10, 1 << 20} {
		l := Load{Neighbours: len(near)}
		quiet := make(chan struct{})
		time.AfterFunc(20*time.Second, func() { close(quiet) })
		before, err := keepAsking(ctx, len(near), ask, quiet)
		if err != nil {
			return err
		}
		l.Before = speed(before)

		text, err := c.take(int(float64(size-2*headroom) * perToken * 0.97))
		if err != nil {
			return err
		}
		loaded := make(chan struct{})
		var load live.Turn
		var loadErr error
		go func() {
			defer close(loaded)
			load, loadErr = newSession(text).ask(ctx, st, "package main")
		}()
		during, err := keepAsking(ctx, len(near), ask, loaded)
		<-loaded
		if err != nil {
			return err
		}
		if loadErr != nil {
			return fmt.Errorf("load %dK tokens: %w", size>>10, loadErr)
		}
		l.LoadedTokens, l.LoadTTFTS, l.During = load.PromptTokens, load.TTFTS, speed(during)
		r.Loads = append(r.Loads, l)
		fmt.Printf("while a teammate loads %d tokens (%.0f s): neighbours' TTFT p50 %.1f max %.1f s (before %.1f, %.1f), %.0f tokens/s, slowest %.0f (before %.0f, %.0f)\n",
			l.LoadedTokens, l.LoadTTFTS, l.During.TTFTP50S, l.During.TTFTMaxS, l.Before.TTFTP50S, l.Before.TTFTMaxS,
			l.During.DecodeP50, l.During.DecodeMin, l.Before.DecodeP50, l.Before.DecodeMin)
		if err := save(); err != nil {
			return err
		}
	}
	return nil
}
