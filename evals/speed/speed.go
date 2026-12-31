// Package speed times a model's answer to one person: the wait for the first
// token and the writing speed (PLAN.md, Phase 16).
package speed

import (
	"context"
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/momoElbn/vramless/evals"
	"github.com/momoElbn/vramless/evals/internal/chat"
)

// Run asks for the suite's answer several times, one after the other, after
// one answer that isn't timed: the first token after a quiet time can carry a
// start, which isn't what the limit is about. Nothing else should use the
// server meanwhile. A server in trouble is waited for with patience, and a run
// it broke is asked again.
func Run(ctx context.Context, client *chat.Client, s evals.SpeedSuite, timeout time.Duration, patience chat.Patience) (evals.Speed, error) {
	ask := func(n, tokens int) (chat.Answer, error) {
		var a chat.Answer
		err := patience.Do(ctx, func() error {
			one, cancel := context.WithTimeout(ctx, timeout)
			defer cancel()
			var err error
			a, err = client.Complete(one, chat.Request{
				// The number keeps the server from finding the prompt in its cache.
				Messages:  []chat.Message{{Role: "user", Content: fmt.Sprintf("(%d) %s", n, s.Prompt)}},
				MaxTokens: tokens, Stream: true, CountPieces: true,
			})
			return err
		})
		return a, err
	}
	if _, err := ask(0, 16); err != nil {
		return evals.Speed{}, fmt.Errorf("speed: the first answer, which isn't timed: %w", err)
	}
	var out evals.Speed
	var ttft, rate []float64
	for i := range s.Repeats {
		a, err := ask(i+1, s.Tokens)
		if err != nil {
			return evals.Speed{}, fmt.Errorf("speed: %w", err)
		}
		// A short answer can arrive in one piece, which has no speed.
		if a.OutputTokens < s.Tokens/2 || a.TokensPerS == 0 {
			return evals.Speed{}, fmt.Errorf("speed: an answer of %d tokens is too short to time", a.OutputTokens)
		}
		r := evals.SpeedRun{TTFTS: round(a.TTFT.Seconds()), TokensPerS: round(a.TokensPerS), OutputTokens: a.OutputTokens}
		out.Runs = append(out.Runs, r)
		ttft, rate = append(ttft, r.TTFTS), append(rate, r.TokensPerS)
	}
	out.TTFTP95S, out.TokensPerSP50 = percentile(ttft, 0.95), percentile(rate, 0.5)
	return out, nil
}

func round(f float64) float64 { return math.Round(f*100) / 100 }

// percentile is the nearest rank, as in bench/team.
func percentile(v []float64, p float64) float64 {
	s := slices.Sorted(slices.Values(v))
	return s[max(0, int(math.Ceil(p*float64(len(s))))-1)]
}
