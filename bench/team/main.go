// Command team measures how many coding sessions the team tier's GPU holds at
// once, and how fast it answers them (PLAN.md, Phase 13B, team-capacity).
//
// A session is a conversation that fills its context (512K or 1M tokens) with
// Go source no other session has. The sessions are added one at a time. After
// each, every session asks its next question at the same moment, twice, with
// new text of about 2,000 tokens, as a coding agent does with a tool's result:
// the conversation grows, and the engine has all of it but the end in its
// cache. That is the worst case: people read and type between questions.
//
// N sessions pass when every threshold below holds: the conversations were
// still in the GPU's cache, and nobody waited long or read slowly. The first
// N that fails ends the context's run.
//
// With -scenario everyday it measures ordinary conversations instead
// (everyday.go).
//
// The stack must be up with the model ready (`vramless up --tier team
// --no-code`). It changes nothing in AWS. Run it from the repository's root:
//
//	go run ./bench/team -stack team -price 2.8 -market spot -out bench/results/team-capacity-<model id>-<date>.json
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"math"
	"math/rand/v2"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/momoElbn/vramless/bench/internal/live"
	"github.com/momoElbn/vramless/internal/version"
)

// The thresholds N sessions must hold, set before the first run.
const (
	maxTTFTP95S  = 10.0 // seconds to the first token, 95th percentile
	minDecode    = 30.0 // tokens/s of the slowest session's median
	minCacheHit  = 0.95 // share of the prompt tokens found in the cache
	rounds       = 2
	answerTokens = 512
	headroom     = 8192      // tokens of the context never used
	turnTokens   = 3584      // the most a question adds to its conversation, with its answer
	turnBytes    = 6 << 10   // about 2,000 tokens of new text a question
	unit         = 512 << 10 // one context unit (internal/team)
)

// Thresholds are the limits as the result file records them.
type Thresholds struct {
	MaxTTFTP95S float64 `json:"max_ttft_p95_s"`
	MinDecode   float64 `json:"min_session_decode_tokens_per_s"`
	MinCacheHit float64 `json:"min_prefix_cache_hit_ratio"`
}

// Result is what bench/results/ keeps. Its date, units, model and instance are
// what results.TeamCapacity reads.
type Result struct {
	Setup
	Units    int       `json:"units"`
	Contexts []Context `json:"contexts"`
}

// Setup is what was measured, and how.
type Setup struct {
	Date            string      `json:"date"`
	Model           string      `json:"model"`
	Instance        string      `json:"instance"`
	AZ              string      `json:"az"`
	Region          string      `json:"region"`
	Market          string      `json:"market"`
	PriceUSDPerHour float64     `json:"price_usd_per_hour"`
	Revision        string      `json:"revision"`
	Image           string      `json:"image"`
	Args            []string    `json:"args"`
	VramlessVersion string      `json:"vramless_version"`
	Workload        string      `json:"workload"`
	Thresholds      Thresholds  `json:"thresholds"`
	ShortPrompt     []live.Turn `json:"short_prompt_one_session"`
}

// Context is the run at one context size.
type Context struct {
	Context     int     `json:"context"`
	MaxSessions int     `json:"max_sessions"` // the largest N that passed
	StoppedBy   string  `json:"stopped_by"`
	Points      []Point `json:"points"`
}

// Point is N sessions.
type Point struct {
	Sessions    int         `json:"sessions"`
	Load        live.Turn   `json:"load"` // the added session's first question: its whole context is read
	Turns       []live.Turn `json:"turns"`
	TTFTP50S    float64     `json:"ttft_p50_s"`
	TTFTP95S    float64     `json:"ttft_p95_s"`
	DecodeP50   float64     `json:"decode_p50_tokens_per_s"`
	DecodeWorst float64     `json:"decode_slowest_session_tokens_per_s"`
	TotalPerS   float64     `json:"total_output_tokens_per_s"`
	CacheHit    float64     `json:"prefix_cache_hit_ratio"`
	KVUsagePeak float64     `json:"kv_cache_usage_peak"`
	Preemptions float64     `json:"preemptions"`
	Failed      []string    `json:"failed,omitempty"`
}

func percentile(v []float64, p float64) float64 {
	if len(v) == 0 {
		return 0
	}
	s := slices.Sorted(slices.Values(v))
	return s[max(0, int(math.Ceil(p*float64(len(s))))-1)]
}

// summarize fills p's figures from its turns, bySession[i] being session i's.
func summarize(p *Point, bySession [][]live.Turn) {
	var ttft, decode []float64
	p.DecodeWorst = math.Inf(1)
	for _, turns := range bySession {
		var own []float64
		for _, t := range turns {
			p.Turns = append(p.Turns, t)
			ttft, own = append(ttft, t.TTFTS), append(own, t.DecodeTokensPerS)
		}
		decode = append(decode, own...)
		p.DecodeWorst = min(p.DecodeWorst, percentile(own, 0.5))
	}
	p.TTFTP50S, p.TTFTP95S, p.DecodeP50 = percentile(ttft, 0.5), percentile(ttft, 0.95), percentile(decode, 0.5)
	p.Failed = failures(*p)
}

// failures names the thresholds p misses.
func failures(p Point) []string {
	var f []string
	if p.TTFTP95S > maxTTFTP95S {
		f = append(f, fmt.Sprintf("TTFT p95 %.1f s, over %.0f s", p.TTFTP95S, maxTTFTP95S))
	}
	if p.DecodeWorst < minDecode {
		f = append(f, fmt.Sprintf("the slowest session's %.1f tokens/s, under %.0f", p.DecodeWorst, minDecode))
	}
	if p.CacheHit < minCacheHit {
		f = append(f, fmt.Sprintf("%.0f%% of the prompt in the cache, under %.0f%%", 100*p.CacheHit, 100*minCacheHit))
	}
	if p.Preemptions > 0 {
		f = append(f, fmt.Sprintf("%.0f requests preempted for lack of cache", p.Preemptions))
	}
	return f
}

// units is the budget both contexts allow: a 1M session takes two, so the
// smaller of N at 512K and twice N at 1M. A budget that admits either must
// not promise what the other failed.
func units(contexts []Context) int {
	n := 0
	for i, c := range contexts {
		u := c.MaxSessions * c.Context / unit
		if i == 0 || u < n {
			n = u
		}
	}
	return n
}

// corpus hands out Go source, no byte twice.
type corpus struct {
	text string
	next int
}

func (c *corpus) take(n int) (string, error) {
	if c.next+n > len(c.text) {
		return "", errors.New("no Go source left for another session")
	}
	s := c.text[c.next : c.next+n]
	c.next += n
	return strings.ToValidUTF8(s, ""), nil
}

// table reports whether a file is mostly numbers, such as a table of
// constants: its text takes several times the tokens of code.
func table(data []byte) bool {
	digits := 0
	for _, b := range data {
		if b >= '0' && b <= '9' {
			digits++
		}
	}
	return digits*20 > len(data)
}

// loadCorpus reads the Go files under root, in an order of its own each time:
// every session gets the same kind of text, and none that an earlier run left
// in the engine's cache.
func loadCorpus(root string) (*corpus, error) {
	var files []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		// Tables and test data aren't what a session reads.
		if d.IsDir() && (d.Name() == "testdata" || d.Name() == "vendor") {
			return filepath.SkipDir
		}
		info, err := d.Info()
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || info.Size() > 100<<10 {
			return err
		}
		data, err := os.ReadFile(path) //nolint:gosec // G304: the Go toolchain's sources
		if err == nil && !table(data) {
			files = append(files, fmt.Sprintf("// %s\n%s\n", filepath.ToSlash(path), data))
		}
		return err
	})
	rand.Shuffle(len(files), func(i, j int) { files[i], files[j] = files[j], files[i] })
	return &corpus{text: strings.Join(files, "")}, err
}

// session is one conversation, which every question makes longer.
type session struct{ said []live.Message }

func newSession(text string) *session {
	return &session{said: []live.Message{
		{Role: "system", Content: "You are a coding agent working in the repository below."},
		{Role: "user", Content: text},
		{Role: "assistant", Content: "I have read the files."},
	}}
}

// question is the conversation with the next tool result at its end.
func (s *session) question(news string) []live.Message {
	return append(slices.Clone(s.said), live.Message{Role: "user", Content: "Tool result:\n" + news + "\n\nWrite, in Go, a table-driven test file for the code in this tool result. Answer with the code only."})
}

// answered keeps a question and its answer. An answer cut off while the model
// still reasoned has no text.
func (s *session) answered(question []live.Message, text string) {
	if text == "" {
		text = "Done."
	}
	s.said = append(question, live.Message{Role: "assistant", Content: text})
}

func (s *session) ask(ctx context.Context, st *live.Stack, news string) (live.Turn, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Minute)
	defer cancel()
	q := s.question(news)
	t, err := st.StreamFull(ctx, q, answerTokens)
	if err == nil {
		s.answered(q, t.Text)
	}
	return t, err
}

// room is how many tokens the n-th session of at most most leaves free at
// first, so that its conversation still fits after the last session's turns.
func room(n, most int) int { return headroom + turnTokens*(1+rounds*(most-n+1)) }

// open adds a session whose first question fills size tokens but free. A text
// that turns out too long is cut, as the later questions wouldn't fit; from its
// start, so that the engine finds nothing of it in its cache.
func open(ctx context.Context, st *live.Stack, c *corpus, size, free int, perToken *float64) (*session, live.Turn, error) {
	want := size - free
	text, err := c.take(int(float64(want) * *perToken))
	if err != nil {
		return nil, live.Turn{}, err
	}
	for range 12 {
		news, err := c.take(turnBytes)
		if err != nil {
			return nil, live.Turn{}, err
		}
		s := newSession(text)
		t, err := s.ask(ctx, st, news)
		if err != nil {
			if strings.Contains(err.Error(), "400 ") {
				text = strings.ToValidUTF8(text[len(text)*4/100:], "")
				continue
			}
			return s, t, err
		}
		*perToken = float64(len(text)+turnBytes) / float64(t.PromptTokens)
		if over := t.PromptTokens - want; over > turnTokens {
			text = strings.ToValidUTF8(text[int(float64(over)**perToken):], "")
			continue
		}
		return s, t, nil
	}
	return nil, live.Turn{}, errors.New("the session's text never fit its context")
}

// together asks every session its next question at once, rounds times.
func together(ctx context.Context, st *live.Stack, c *corpus, all []*session, p *Point) error {
	before, err := st.Metrics(ctx)
	if err != nil {
		return err
	}
	watch, stop := context.WithCancel(ctx)
	watched := make(chan float64)
	go func() {
		var peak float64
		for {
			if m, err := st.Metrics(watch); err == nil {
				v, _ := live.Metric(m, "vllm:kv_cache_usage_perc")
				peak = max(peak, v)
			}
			select {
			case <-watch.Done():
				watched <- peak
				return
			case <-time.After(time.Second):
			}
		}
	}()
	turns, errs := make([][]live.Turn, len(all)), make([]error, len(all))
	var output int
	var busy time.Duration
	for range rounds {
		var wg sync.WaitGroup
		start := time.Now()
		for i := range all {
			news, err := c.take(turnBytes)
			if err != nil {
				errs[i] = err
				break
			}
			wg.Go(func() {
				t, err := all[i].ask(ctx, st, news)
				turns[i], errs[i] = append(turns[i], t), errors.Join(errs[i], err)
			})
		}
		wg.Wait()
		busy += time.Since(start)
	}
	stop()
	p.KVUsagePeak = <-watched
	if err := errors.Join(errs...); err != nil {
		return err
	}
	for _, ts := range turns {
		for _, t := range ts {
			output += t.OutputTokens
		}
	}
	p.TotalPerS = float64(output) / busy.Seconds()
	after, err := st.Metrics(ctx)
	if err != nil {
		return err
	}
	delta := func(name string) (float64, bool) {
		a, ok := live.Metric(after, name)
		b, _ := live.Metric(before, name)
		return a - b, ok
	}
	hits, ok1 := delta("vllm:prefix_cache_hits_total")
	asked, ok2 := delta("vllm:prefix_cache_queries_total")
	if !ok1 || !ok2 || asked <= 0 {
		return errors.New("the engine reports no prefix cache counters")
	}
	p.CacheHit = hits / asked
	p.Preemptions, _ = delta("vllm:num_preemptions_total")
	summarize(p, turns)
	return nil
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "team:", err)
		os.Exit(1)
	}
}

func run() error {
	var (
		stack  = flag.String("stack", "dev", "the team stack, as in ~/.vramless/config.yaml")
		out    = flag.String("out", "", "the result file")
		price  = flag.Float64("price", 0, "the instance's price now, USD an hour")
		market = flag.String("market", "spot", "spot or on-demand")
		most   = flag.Int("max", 16, "the most 512K sessions to try; half as many at 1M")
		what   = flag.String("scenario", "capacity", "capacity (full contexts) or everyday (ordinary conversations, and a teammate loading a long one)")
		limit  = flag.Duration("limit", time.Hour, "stop after this long: the GPU is billed meanwhile")
	)
	flag.Parse()
	if *out == "" || *price <= 0 {
		return errors.New("-out and -price are required")
	}
	if *what != "capacity" && *what != "everyday" {
		return fmt.Errorf("-scenario %q: use capacity or everyday", *what)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	ctx, cancel := context.WithTimeout(ctx, *limit)
	defer cancel()

	c, err := loadCorpus(filepath.Join(runtime.GOROOT(), "src")) //nolint:staticcheck // the toolchain that runs this bench
	if err != nil {
		return fmt.Errorf("the Go sources: %w", err)
	}
	st, err := live.Open(ctx, *stack)
	if err != nil {
		return err
	}
	ready, err := live.Wait(ctx, st.Source, time.Minute, live.Ready)
	if err != nil {
		return fmt.Errorf("the GPU isn't ready: %w", err)
	}
	setup := Setup{
		Date: time.Now().UTC().Format(time.DateOnly), Model: st.Model.ID, Region: st.Region,
		Market: *market, PriceUSDPerHour: *price, Revision: st.Model.Revision, Image: st.Model.Image, Args: st.Model.Args,
		VramlessVersion: version.Get().Version,
		Workload:        "each session's context is filled with Go source of its own; then all sessions ask at the same moment, with about 2,000 new tokens at the end of the conversation and 512 out (ignore_eos), streamed, twice; times include the upload from the client",
		Thresholds:      Thresholds{maxTTFTP95S, minDecode, minCacheHit},
	}
	for _, in := range ready.Instances {
		if in.Health != nil {
			setup.Instance, setup.AZ = in.Type, in.AZ
		}
	}
	write := func(v any) error {
		data, err := json.MarshalIndent(v, "", "  ")
		if err != nil {
			return err
		}
		return os.WriteFile(*out, append(data, '\n'), 0o644) //nolint:gosec // G306: a result file for the repository
	}

	// One person, a short prompt: the speed the other tiers' files measure.
	for range 3 {
		news, err := c.take(turnBytes)
		if err != nil {
			return err
		}
		t, err := newSession("No files yet.").ask(ctx, st, news)
		if err != nil {
			return err
		}
		fmt.Printf("short prompt: %.0f tokens/s, first token %.2f s\n", t.DecodeTokensPerS, t.TTFTS)
		setup.ShortPrompt = append(setup.ShortPrompt, t)
	}
	if *what == "everyday" {
		setup.Workload = fmt.Sprintf("conversations of Go source, %d tokens each at first; all ask at the same moment, with about 2,000 new tokens at the end of the conversation and %d out (ignore_eos), streamed, twice; then %d of them keep asking while another session's context is read for the first time; times include the upload from the client", everydayTokens, answerTokens, neighbours)
		e := EverydayResult{Setup: setup}
		save := func() error { return write(e) }
		return errors.Join(runEveryday(ctx, st, c, &e, save), save())
	}
	r := Result{Setup: setup}
	save := func() error {
		r.Units = units(r.Contexts)
		return write(r)
	}

	perToken := 3.0
	if _, _, err := open(ctx, st, c, 128<<10, 0, &perToken); err != nil { // measures it
		return err
	}
	for _, size := range []int{1 << 20, 512 << 10} {
		most := max(1, *most*unit/size)
		r.Contexts = append(r.Contexts, Context{Context: size, StoppedBy: fmt.Sprintf("the most tried, %d", most)})
		cur := &r.Contexts[len(r.Contexts)-1]
		var all []*session
		for n := 1; n <= most; n++ {
			p := Point{Sessions: n}
			s, load, err := open(ctx, st, c, size, room(n, most), &perToken)
			if err == nil {
				p.Load = load
				all = append(all, s)
				err = together(ctx, st, c, all, &p)
			}
			if err != nil {
				cur.StoppedBy = err.Error()
				return errors.Join(err, save())
			}
			cur.Points = append(cur.Points, p)
			fmt.Printf("%dK x %d: load %d tokens in %.0f s | TTFT p50 %.1f p95 %.1f s | %.0f tokens/s each, slowest %.0f, %.0f in all | cache hit %.1f%%, peak use %.0f%% | %s\n",
				size>>10, n, load.PromptTokens, load.TTFTS, p.TTFTP50S, p.TTFTP95S, p.DecodeP50, p.DecodeWorst, p.TotalPerS, 100*p.CacheHit, 100*p.KVUsagePeak, strings.Join(p.Failed, "; "))
			if len(p.Failed) > 0 {
				cur.StoppedBy = strings.Join(p.Failed, "; ")
				break
			}
			cur.MaxSessions = n
			if err := save(); err != nil {
				return err
			}
		}
		if err := save(); err != nil {
			return err
		}
	}
	fmt.Printf("%d context units; written to %s\n", r.Units, *out)
	return nil
}
