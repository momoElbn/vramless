// Command run scores a model with the suite in evals/ (PLAN.md, Phase 16).
//
//	go run ./evals/run -base-url http://127.0.0.1:8000/v1 -model dev-tiny
//	go run ./evals/run -stack eval-qwen
//
// With -base-url it touches no AWS, and sends VRAMLESS_API_KEY when that is
// set. With -stack it reads the stack's gateway and API key, and changes
// nothing in AWS. It exits with 1 when the model misses a limit of the suite.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"net/http"
	"os"
	"os/signal"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/momoElbn/vramless/evals"
	"github.com/momoElbn/vramless/evals/coding"
	"github.com/momoElbn/vramless/evals/conformance"
	"github.com/momoElbn/vramless/evals/internal/chat"
	"github.com/momoElbn/vramless/evals/speed"
	"github.com/momoElbn/vramless/internal/catalog"
	"github.com/momoElbn/vramless/models"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	err := run(ctx, os.Args[1:], os.Getenv("VRAMLESS_API_KEY"), os.Stdout, os.Stderr)
	stop()
	switch {
	case err == nil, errors.Is(err, flag.ErrHelp):
	case errors.Is(err, errMissed):
		os.Exit(1)
	default:
		fmt.Fprintln(os.Stderr, "Error:", err)
		os.Exit(2)
	}
}

// errMissed is a run that worked, of a model that misses a limit.
var errMissed = errors.New("the model misses a limit")

func run(ctx context.Context, args []string, key string, out, progress io.Writer) error {
	fs := flag.NewFlagSet("run", flag.ContinueOnError)
	fs.SetOutput(progress)
	baseURL := fs.String("base-url", "", "the server, ending in /v1")
	model := fs.String("model", "", "the model's name on that server")
	stack := fs.String("stack", "", "a stack that is up: its gateway, its model and its API key")
	suites := fs.String("suites", "conformance,coding,speed", "which sets to run: conformance, coding, speed")
	cases := fs.String("cases", "", "only the tool-call cases whose name matches this regular expression; not with -out")
	smoke := fs.Bool("smoke", false, "the CI cases, with a tool call required and temperature 0; not with -cases or -out")
	parallel := fs.Int("parallel", 1, "requests at a time")
	maxTokens := fs.Int("max-tokens", 0, "the most tokens of one answer; 0: the catalog's max_output for -model")
	path := fs.String("out", "", "write the result to this file")
	resume := fs.String("resume", "", "go on from this result file, and write it after every task")
	limit := fs.Duration("time-limit", 0, "stop the run after this long; 0: no limit of the runner's own")
	if err := fs.Parse(args); err != nil {
		return err
	}
	want, err := parseSuites(*suites)
	if err != nil {
		return err
	}
	switch {
	case *stack != "" && (*baseURL != "" || *model != ""):
		return errors.New("-stack finds the server and the model: leave out -base-url and -model")
	case *stack == "" && (*baseURL == "" || *model == ""):
		return errors.New("-base-url and -model are needed, or -stack")
	case *cases != "" && *path != "":
		return errors.New("-out needs every case: leave out -cases")
	case *cases != "" && !want.onlyConformance():
		return errors.New("-cases is for the tool-call cases: use -suites conformance")
	case *smoke && (*cases != "" || *path != "" || *resume != ""):
		return errors.New("-smoke runs the CI cases: leave out -cases, -out and -resume")
	case *smoke && !want.onlyConformance():
		return errors.New("-smoke is for the tool-call cases: use -suites conformance")
	case *resume != "" && *cases != "":
		return errors.New("-resume needs every case: leave out -cases")
	case fs.NArg() > 0:
		return fmt.Errorf("unexpected argument %q", fs.Arg(0))
	}
	if *resume != "" {
		if *path == "" {
			*path = *resume
		} else if *path != *resume {
			return errors.New("-out and -resume have to name the same file")
		}
	}
	if *limit > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, *limit)
		defer cancel()
	}

	suite, err := evals.LoadSuite(evals.Files)
	if err != nil {
		return err
	}
	version, err := evals.Version(evals.Files)
	if err != nil {
		return err
	}
	var build catalog.Model
	if *stack != "" {
		opened, err := openStack(ctx, *stack)
		if err != nil {
			return err
		}
		*baseURL, *model, key = opened.baseURL, opened.model, opened.key
		build = opened.build
		if *maxTokens == 0 {
			*maxTokens = opened.maxOutput
		}
		defer opened.wipe()
	}
	tokens, err := outputLimit(*model, *maxTokens)
	if err != nil {
		return err
	}

	name := resultName(*stack != "", *model, build)
	result := evals.Result{Date: time.Now().Format(time.DateOnly), Model: name, SuiteVersion: version, Limits: suite.Limits, MaxOutputTokens: tokens}
	if *stack != "" {
		fillBuild(&result, build)
	}
	if *resume != "" {
		scored, err := evals.Read(*resume)
		if err != nil {
			return err
		}
		if err := sameRun(scored, result); err != nil {
			return fmt.Errorf("-resume %s: %w", *resume, err)
		}
		scored.Limits = suite.Limits
		result = scored
	}

	client := &chat.Client{BaseURL: strings.TrimSuffix(*baseURL, "/"), Key: key, Model: *model, HTTP: &http.Client{}}
	timeout := time.Duration(suite.RequestTimeoutS) * time.Second
	if *stack == "" { // openStack asked the GPU already
		if err := ready(ctx, client); err != nil {
			return fmt.Errorf("evals: %s didn't answer: %w", client.BaseURL, err)
		}
	}
	patience := chat.Patience{Waits: serverWaits, Waiting: func(err error, wait time.Duration) {
		fmt.Fprintf(progress, "the server is in trouble (%s): trying again in %s\n", evals.Redact(err.Error()), wait)
	}}

	if want.conformance && result.Conformance == nil {
		var set *conformance.Set
		var err error
		if *smoke {
			set, err = conformance.LoadSmoke(evals.Smoke)
		} else {
			set, err = conformance.Load(evals.Files)
		}
		if err != nil {
			return err
		}
		if *cases != "" {
			re, err := regexp.Compile(*cases)
			if err != nil {
				return fmt.Errorf("-cases: %w", err)
			}
			set.Cases = slices.DeleteFunc(set.Cases, func(c conformance.Case) bool { return !re.MatchString(c.ID) })
			if len(set.Cases) == 0 {
				return fmt.Errorf("-cases: no case matches %q", *cases)
			}
		}
		total, n := 2*len(set.Cases), 0
		opt := conformance.Options{
			Parallel: *parallel, MaxTokens: tokens, Timeout: timeout, Patience: patience,
			Done: func(id, mode, reason string) {
				n++
				if reason == "" {
					reason = "ok"
				}
				fmt.Fprintf(progress, "%3d/%d  %-28s %-8s  %s\n", n, total, id, mode, reason)
			},
		}
		if *smoke {
			zero := 0.0
			opt.Temperature = &zero
		}
		c, err := set.Run(ctx, client, opt)
		if err != nil {
			return err
		}
		result.Conformance = &c
		if err := save(*path, result); err != nil {
			return err
		}
	}

	if want.coding {
		if err := runCoding(ctx, client, suite, tokens, timeout, patience, &result, *path, progress); err != nil {
			return err
		}
	}

	if want.speed && result.Speed == nil {
		s, err := speed.Run(ctx, client, suite.Speed, timeout, patience)
		if err != nil {
			return err
		}
		result.Speed = &s
		if err := save(*path, result); err != nil {
			return err
		}
	}

	result.Judge()
	printResult(out, result, version)
	if *path != "" {
		if err := result.Write(*path); err != nil {
			return err
		}
		fmt.Fprintf(out, "Wrote %s\n", *path)
	}
	if *cases != "" || *smoke {
		if c := result.Conformance; c != nil && c.Passed < c.Cases {
			return errMissed
		}
		return nil
	}
	if missed := missing(result, want); len(missed) > 0 {
		for _, m := range missed {
			fmt.Fprintln(out, "Missed:", m)
		}
		return errMissed
	}
	return nil
}

// serverWaits are the waits for a server in trouble (chat.Retryable), about
// twenty minutes in all. A server still in trouble after them stops the run,
// and -resume goes on from the result file later.
var serverWaits = []time.Duration{15 * time.Second, 30 * time.Second, time.Minute, 2 * time.Minute, 4 * time.Minute, 4 * time.Minute, 4 * time.Minute, 4 * time.Minute}

type suiteSet struct{ conformance, coding, speed bool }

func (s suiteSet) onlyConformance() bool { return s.conformance && !s.coding && !s.speed }

func parseSuites(s string) (suiteSet, error) {
	var out suiteSet
	for _, name := range strings.Split(s, ",") {
		switch strings.TrimSpace(name) {
		case "conformance":
			out.conformance = true
		case "coding":
			out.coding = true
		case "speed":
			out.speed = true
		case "":
		default:
			return suiteSet{}, fmt.Errorf("-suites: %q isn't conformance, coding or speed", name)
		}
	}
	if !out.conformance && !out.coding && !out.speed {
		return suiteSet{}, errors.New("-suites: name at least one of conformance, coding, speed")
	}
	return out, nil
}

func outputLimit(model string, given int) (int, error) {
	if given > 0 {
		return given, nil
	}
	if given < 0 {
		return 0, errors.New("-max-tokens can't be negative")
	}
	cat, err := models.Load()
	if err != nil {
		return 0, err
	}
	if m, ok := cat.Find(model); ok && m.MaxOutput > 0 {
		return m.MaxOutput, nil
	}
	return 0, fmt.Errorf("-max-tokens is needed: the catalog has no max_output for %s", model)
}

func runCoding(ctx context.Context, client *chat.Client, suite evals.Suite, tokens int, timeout time.Duration, patience chat.Patience, result *evals.Result, path string, progress io.Writer) error {
	tasks, err := coding.Load(evals.Files)
	if err != nil {
		return err
	}
	if result.Coding == nil {
		result.Coding = &evals.Coding{Tasks: len(tasks), Repeats: suite.Coding.Repeats}
	}
	image, err := coding.BuildImage(ctx, evals.Files, progress)
	if err != nil {
		return err
	}
	runner, err := coding.NewRunner(evals.Files, coding.Runner{
		Client: client, Image: image, Suite: suite.Coding, MaxTokens: tokens, RequestTimeout: timeout,
	})
	if err != nil {
		return err
	}
	n, total := 0, len(tasks)*suite.Coding.Repeats
	for round := 1; round <= suite.Coding.Repeats; round++ {
		for _, task := range tasks {
			n++
			if result.Coding.Done(task.ID, round) {
				fmt.Fprintf(progress, "%3d/%d  %-28s round %d  already done\n", n, total, task.ID, round)
				continue
			}
			// A server in trouble isn't the model's doing: the attempt starts
			// over in a new container once the server answers again.
			var a evals.Attempt
			err := patience.Do(ctx, func() error {
				var err error
				a, err = runner.Attempt(ctx, task, round)
				return err
			})
			if err != nil {
				return err
			}
			result.Coding.Add(a)
			status := "failed"
			if a.Passed {
				status = "passed"
			}
			fmt.Fprintf(progress, "%3d/%d  %-28s round %d  %s  %s\n", n, total, task.ID, round, status, a.Ended)
			if err := save(path, *result); err != nil {
				return err
			}
		}
	}
	return nil
}

func save(path string, result evals.Result) error {
	if path == "" {
		return nil
	}
	result.Judge()
	return result.Write(path)
}

func printResult(out io.Writer, r evals.Result, version string) {
	fmt.Fprintf(out, "\n%s, suite %s\n", r.Model, version)
	if c := r.Conformance; c != nil {
		for _, g := range slices.Sorted(maps.Keys(c.Groups)) {
			fmt.Fprintf(out, "  %-12s %2d of %2d\n", g, c.Groups[g].Passed, c.Groups[g].Cases)
		}
		fmt.Fprintf(out, "  %-12s %2d of %2d (%.0f %%)\n", "all", c.Passed, c.Cases, 100*c.Share)
	}
	if c := r.Coding; c != nil {
		fmt.Fprintf(out, "  %-12s %.1f  (rounds %.1f to %.1f, %d of %d attempts)\n", "coding", c.Score, c.Lowest, c.Highest, passedAttempts(c), len(c.Attempts))
	}
	if s := r.Speed; s != nil {
		fmt.Fprintf(out, "  %-12s first token %.2f s at p95, %.1f tokens a second\n", "speed", s.TTFTP95S, s.TokensPerSP50)
	}
}

func passedAttempts(c *evals.Coding) int {
	n := 0
	for _, a := range c.Attempts {
		if a.Passed {
			n++
		}
	}
	return n
}

func missing(r evals.Result, want suiteSet) []string {
	var out []string
	if want.conformance {
		out = append(out, r.Conformance.Problems(r.Limits)...)
	}
	if want.coding {
		out = append(out, r.Coding.Problems()...)
	}
	if want.speed {
		out = append(out, r.Speed.Problems(r.Limits)...)
	}
	return out
}
