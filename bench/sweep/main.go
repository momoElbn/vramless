// Command sweep measures what the budget model's context costs in speed. With
// llama.cpp, a longer context leaves fewer experts on the GPU, so answers get
// slower: the context is chosen from this measurement, not just from what
// fits (PLAN.md, Phase 9B).
//
// For each context it brings the budget model up with it (`vramless up
// --tier budget` with VRAMLESS_CONTEXT, which starts a new instance), reads the
// context llama.cpp serves, and times a prefill of a prompt of about 16k
// tokens and an answer of 512 tokens, three times each. llama.cpp's own
// timings and the time this machine waited are both kept. The result goes to
// bench/results/budget-context-<date>.json, saved after each context. The
// group is set to 0 when it ends, Ctrl-C included.
//
// Billed: each context runs the budget profile's Spot instance until its
// measurement ends.
//
//	go run ./bench/sweep -stack dev -vramless bin/vramless
//
// Once a context is chosen, -write puts it in models/catalog.yaml
// (--ctx-size, context and max_output), naming the result file:
//
//	go run ./bench/sweep -write 262144 -from bench/results/budget-context-<date>.json
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/momoElbn/vramless/bench/internal/live"
	"github.com/momoElbn/vramless/internal/awsx"
	"github.com/momoElbn/vramless/internal/version"
)

// budgetModel is the budget tier's model, what `up --tier budget` serves.
const budgetModel = "qwen4-35b-budget"

// Result is what bench/results/ keeps of a sweep.
type Result struct {
	Date            string   `json:"date"`
	Stack           string   `json:"stack"`
	Region          string   `json:"region"`
	Model           string   `json:"model"`
	HFRepo          string   `json:"hf_repo"`
	Revision        string   `json:"revision"`
	Engine          string   `json:"engine"`
	Image           string   `json:"image"`
	Args            []string `json:"args"` // the catalog's, before the context is set
	GPUProfile      string   `json:"gpu_profile"`
	VramlessVersion string   `json:"vramless_version"`
	Prompt          string   `json:"prompt"` // how the prefill prompt is made
	Points          []Point  `json:"contexts"`
}

// Point is one context's measurement.
type Point struct {
	Context      int                `json:"context"`        // asked for
	Served       int                `json:"served_context"` // what llama.cpp reports
	InstanceType string             `json:"instance_type"`
	AZ           string             `json:"az"`
	BootS        map[string]float64 `json:"boot_s"`
	Prefill      []live.Timing      `json:"prefill"`
	Decode       []live.Timing      `json:"decode"`
	// The medians of llama.cpp's own figures.
	PrefillTokensPerS *float64 `json:"prefill_tokens_per_s"`
	DecodeTokensPerS  *float64 `json:"decode_tokens_per_s"`
	Error             string   `json:"error,omitempty"`
}

var defaultContexts = []int{131072, 262144, 524288, 1048576}

const (
	runs          = 3
	decodeTokens  = 512
	promptBytes   = 60 << 10 // about 16k tokens of Go source
	upTimeout     = 90 * time.Minute
	answerTimeout = 15 * time.Minute
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "sweep:", err)
		os.Exit(1)
	}
}

func run() error {
	var (
		stack    = flag.String("stack", "dev", "the stack, as in ~/.vramless/config.yaml")
		vramless = flag.String("vramless", "bin/vramless", "the vramless binary that brings the model up")
		list     = flag.String("contexts", joinInts(defaultContexts), "the contexts to measure, in tokens")
		out      = flag.String("out", "", "the result file (default bench/results/budget-context-<date>.json)")
		write    = flag.Int("write", 0, "put this context in the catalog, from the result file -from, and measure nothing")
		from     = flag.String("from", "", "with -write: the sweep's result file")
		catalog  = flag.String("catalog", "models/catalog.yaml", "with -write: the catalog file")
	)
	flag.Parse()
	if *write > 0 {
		return writeContext(*catalog, *from, *write)
	}
	contexts, err := parseInts(*list)
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	prompt, err := sourcePrompt(".", promptBytes)
	if err != nil {
		return err
	}

	// The stack is read after each `up`: the first may create it, and `up
	// --tier budget` makes the budget model the stack's.
	var s *live.Stack
	defer func() { // however it ends, the GPU is off
		if s == nil {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		if err := awsx.SetDesired(ctx, s.Clients.ASG, awsx.GroupName(s.Name), 0); err != nil {
			fmt.Fprintf(os.Stderr, "sweep: set the group to 0: %v\nrun `vramless down --stack %s`\n", err, s.Name)
		}
	}()

	r := Result{
		Date: time.Now().UTC().Format(time.DateOnly), Stack: *stack, VramlessVersion: version.Get().Version,
		Prompt: fmt.Sprintf("a unique first line, then the first %d bytes of this repository's Go files under internal/, in path order, then a request for a one-sentence summary", promptBytes),
	}
	if *out == "" {
		*out = filepath.Join("bench", "results", "budget-context-"+r.Date+".json")
	}
	for _, n := range contexts {
		fmt.Printf("context %d: bringing the budget model up...\n", n)
		p := Point{Context: n}
		upErr := up(ctx, *vramless, *stack, n)
		if opened, err := live.Open(context.WithoutCancel(ctx), *stack); err == nil {
			s = opened
		} else if upErr == nil {
			upErr = err
		}
		switch {
		case upErr != nil:
			p.Error = upErr.Error()
		case s.Model.ID != budgetModel:
			p.Error = fmt.Sprintf("the stack serves %s, not %s", s.Model.ID, budgetModel)
		default:
			measure(ctx, s, &p, prompt)
		}
		if r.Model == "" && s != nil && s.Model.ID == budgetModel {
			m := s.Model
			r.Region = s.Region
			r.Model, r.HFRepo, r.Revision, r.Engine, r.Image, r.Args, r.GPUProfile = m.ID, m.HFRepo, m.Revision, string(m.EngineName()), m.Image, m.Args, string(m.Tier)
		}
		r.Points = append(r.Points, p)
		if err := save(*out, r); err != nil {
			return err
		}
		report(p)
		if ctx.Err() != nil {
			break
		}
		if upErr != nil { // the next contexts would fail the same way
			fmt.Println("stopping: `vramless up` failed; its output is above")
			break
		}
	}
	if types := ranOn(r.Points); len(types) > 1 {
		fmt.Printf("the contexts ran on different instances (%s): compare only those on the same type, or run the others again\n", strings.Join(types, ", "))
	}
	fmt.Printf("written to %s\nchoose a context, then: go run ./bench/sweep -write <context> -from %s\n", *out, *out)
	return nil
}

// up runs `vramless up --tier budget` with the context, and returns once the
// model answers.
func up(ctx context.Context, bin, stack string, n int) error {
	ctx, cancel := context.WithTimeout(ctx, upTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "up", "--stack", stack, "--tier", "budget", "--no-code", "--yes")
	cmd.Env = append(os.Environ(), "VRAMLESS_CONTEXT="+strconv.Itoa(n))
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("vramless up: %w", err)
	}
	return nil
}

// measure fills p from the ready model.
func measure(ctx context.Context, s *live.Stack, p *Point, prompt string) {
	st, err := live.Wait(ctx, s.Source, time.Minute, live.Ready)
	if err != nil {
		p.Error = "the model isn't ready: " + err.Error()
		return
	}
	for _, in := range st.Instances {
		if in.Health != nil {
			p.InstanceType, p.AZ = in.Type, in.AZ
			p.BootS = bootSeconds(in.Health.Boot.Launch, map[string]*time.Time{
				"agent": in.Health.Boot.Agent, "image": in.Health.Boot.Image, "weights": in.Health.Boot.Weights, "ready": in.Health.Boot.Ready,
			})
		}
	}
	if p.Served, err = s.MaxModelLen(ctx); err != nil {
		p.Error = err.Error()
		return
	}
	for i := range runs {
		ask, cancel := context.WithTimeout(ctx, answerTimeout)
		pre, err := s.Complete(ask, fmt.Sprintf("Run %d at %s.\n\n%s", i, time.Now().Format(time.RFC3339Nano), prompt), 1)
		if err == nil {
			p.Prefill = append(p.Prefill, pre)
			var dec live.Timing
			dec, err = s.Complete(ask, fmt.Sprintf("Run %d at %s. Explain, step by step and at length, how a hash map handles collisions.", i, time.Now().Format(time.RFC3339Nano)), decodeTokens)
			p.Decode = append(p.Decode, dec)
		}
		cancel()
		if err != nil {
			p.Error = err.Error()
			return
		}
	}
	p.PrefillTokensPerS = median(p.Prefill, func(t live.Timing) float64 { return t.PromptPerS })
	p.DecodeTokensPerS = median(p.Decode, func(t live.Timing) float64 { return t.PredictedPerS })
}

// sourcePrompt is the start of the repository's Go files under internal/,
// in path order, ending with a question.
func sourcePrompt(root string, size int) (string, error) {
	var b strings.Builder
	err := filepath.WalkDir(filepath.Join(root, "internal"), func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || b.Len() >= size {
			return err
		}
		data, err := os.ReadFile(path) //nolint:gosec // G304: this repository's files
		if err != nil {
			return err
		}
		fmt.Fprintf(&b, "// %s\n%s\n", filepath.ToSlash(path), data)
		return nil
	})
	if err != nil {
		return "", fmt.Errorf("the prompt: %w (run from the repository's root)", err)
	}
	text := b.String()
	if len(text) < size {
		return "", fmt.Errorf("the prompt: only %d bytes of Go under internal/ (run from the repository's root)", len(text))
	}
	return text[:size] + "\n\nSummarize the code above in one sentence.", nil
}

// ranOn lists the instance types the measured contexts ran on: the budget
// profile's types differ in GPU and CPU, and the group chooses among them.
func ranOn(points []Point) []string {
	var types []string
	for _, p := range points {
		if p.InstanceType != "" && !slices.Contains(types, p.InstanceType) {
			types = append(types, p.InstanceType)
		}
	}
	return types
}

func median(ts []live.Timing, value func(live.Timing) float64) *float64 {
	var vs []float64
	for _, t := range ts {
		if v := value(t); v > 0 {
			vs = append(vs, v)
		}
	}
	if len(vs) == 0 {
		return nil
	}
	slices.Sort(vs)
	m := vs[len(vs)/2]
	if len(vs)%2 == 0 {
		m = (vs[len(vs)/2-1] + vs[len(vs)/2]) / 2
	}
	return &m
}

func bootSeconds(launch *time.Time, steps map[string]*time.Time) map[string]float64 {
	out := map[string]float64{}
	if launch == nil {
		return out
	}
	for name, at := range steps {
		if at != nil {
			out[name] = at.Sub(*launch).Round(100 * time.Millisecond).Seconds()
		}
	}
	return out
}

func report(p Point) {
	if p.Error != "" {
		fmt.Printf("context %d: %s\n", p.Context, p.Error)
		return
	}
	f := func(v *float64) string {
		if v == nil {
			return "?"
		}
		return strconv.FormatFloat(*v, 'f', 1, 64)
	}
	fmt.Printf("context %d (served %d) on %s: prefill %s tokens/s, decode %s tokens/s\n",
		p.Context, p.Served, p.InstanceType, f(p.PrefillTokensPerS), f(p.DecodeTokensPerS))
}

// writeContext puts a measured context in the catalog, after checking that
// the result file has it, served and timed.
func writeContext(catalogPath, from string, n int) error {
	if from == "" {
		return errors.New("-write needs -from, the sweep's result file")
	}
	data, err := os.ReadFile(from)
	if err != nil {
		return err
	}
	var r Result
	if err := json.Unmarshal(data, &r); err != nil {
		return fmt.Errorf("%s: %w", from, err)
	}
	i := slices.IndexFunc(r.Points, func(p Point) bool { return p.Context == n })
	switch {
	case r.Model != budgetModel:
		return fmt.Errorf("%s measured %q, not %s", from, r.Model, budgetModel)
	case i < 0:
		return fmt.Errorf("%s has no measurement at %d tokens", from, n)
	case r.Points[i].Error != "" || r.Points[i].Served != n || r.Points[i].DecodeTokensPerS == nil:
		return fmt.Errorf("%s: the model didn't serve %d tokens, or wasn't timed there", from, n)
	}
	// The catalog's context applies to every type of the profile: a context
	// measured on one GPU says little about another.
	if types := ranOn(r.Points); len(types) > 1 {
		return fmt.Errorf("%s: its contexts ran on %s: run them all on one instance type, or the chosen context would apply to every type", from, strings.Join(types, ", "))
	}
	if err := live.SetContext(catalogPath, budgetModel, n, filepath.ToSlash(from)); err != nil {
		return err
	}
	fmt.Printf("%s: %s serves %d tokens of context, with up to %d per answer; rebuild (make build) and run `vramless up --tier budget`.\n",
		catalogPath, budgetModel, n, live.MaxOutput(n))
	return nil
}

func save(path string, r Result) error {
	data, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(data, '\n'), 0o644) //nolint:gosec // G306: a result file meant to be committed
}

func parseInts(s string) ([]int, error) {
	var out []int
	for f := range strings.SplitSeq(s, ",") {
		n, err := strconv.Atoi(strings.TrimSpace(f))
		if err != nil || n < 4096 {
			return nil, fmt.Errorf("-contexts: %q is not a context of at least 4096 tokens", f)
		}
		out = append(out, n)
	}
	return out, nil
}

func joinInts(ns []int) string {
	var parts []string
	for _, n := range ns {
		parts = append(parts, strconv.Itoa(n))
	}
	return strings.Join(parts, ",")
}
