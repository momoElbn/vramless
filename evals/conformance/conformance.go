// Package conformance checks a model's tool calls: about fifty requests like
// opencode's, each with an expectation a program can check (PLAN.md, Phase 16).
//
// It checks the build as it is served, so also the engine's parser, which turns
// what the model writes into tool calls. With the wrong parser, a model that
// knows how to call a tool still fails here.
package conformance

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/momoElbn/vramless/evals"
	"github.com/momoElbn/vramless/evals/internal/chat"
)

// The groups of cases.
const (
	ValidJSON = "valid-json" // the arguments parse, and have the right keys and types
	RightTool = "right-tool" // the tool that fits is called, with the right argument
	Parallel  = "parallel"   // several calls in one answer
	NoCall    = "no-call"    // a plain answer, when no tool is needed
)

// Case is one request and what its answer has to be.
type Case struct {
	ID    string `json:"-"` // the file's name
	Group string `json:"group"`
	// Messages follow opencode's system prompt.
	Messages []chat.Message `json:"messages"`
	// ToolChoice is sent when it is set. opencode sets none.
	ToolChoice string `json:"tool_choice,omitempty"`
	// Expect holds one entry for each call that has to be there: the calls that
	// would do for it. Further calls are allowed. NoCall has none.
	Expect [][]Want `json:"expect,omitempty"`
}

// Want is a call that would do.
type Want struct {
	Tool string `json:"tool"`
	// Match are regular expressions, by argument.
	Match map[string]string `json:"match,omitempty"`
	// Contains are texts that have to be in an argument as they are.
	Contains map[string][]string `json:"contains,omitempty"`
}

// Set is the cases and the tools they are sent with.
type Set struct {
	Cases   []Case
	system  string
	tools   []json.RawMessage
	schemas map[string]schema
	written *regexp.Regexp // a tool call in the text
}

// Load reads the cases and opencode's tools from the suite.
func Load(fsys fs.FS) (*Set, error) {
	return loadCases(fsys, "conformance/cases/*.json")
}

// LoadSmoke reads the CI cases: the same tools, and the files in
// conformance/smoke.
func LoadSmoke(fsys fs.FS) (*Set, error) {
	return loadCases(fsys, "conformance/smoke/*.json")
}

func loadCases(fsys fs.FS, pattern string) (*Set, error) {
	s := &Set{schemas: map[string]schema{}}
	system, err := fs.ReadFile(fsys, "conformance/opencode/system.txt")
	if err != nil {
		return nil, fmt.Errorf("conformance: %w", err)
	}
	s.system = string(system)
	if err := readJSON(fsys, "conformance/opencode/tools.json", &s.tools); err != nil {
		return nil, err
	}
	var names []string
	for _, raw := range s.tools {
		var tool struct {
			Function struct {
				Name       string `json:"name"`
				Parameters schema `json:"parameters"`
			} `json:"function"`
		}
		if err := json.Unmarshal(raw, &tool); err != nil {
			return nil, fmt.Errorf("conformance: tools.json: %w", err)
		}
		s.schemas[tool.Function.Name] = tool.Function.Parameters
		names = append(names, regexp.QuoteMeta(tool.Function.Name))
	}
	// The marks of the usual formats, and a bare {"name": "read", "arguments": …}.
	s.written, err = regexp.Compile(`<tool_call>|</?function[=_]|<\|(?:python_tag|tool)|\[TOOL_CALLS\]|"name"\s*:\s*"(?:` + strings.Join(names, "|") + `)"\s*,\s*"(?:arguments|parameters|input)"`)
	if err != nil {
		return nil, fmt.Errorf("conformance: %w", err)
	}

	files, err := fs.Glob(fsys, pattern)
	if err != nil {
		return nil, fmt.Errorf("conformance: %w", err)
	}
	for _, f := range files {
		c := Case{ID: strings.TrimSuffix(path.Base(f), ".json")}
		if err := readJSON(fsys, f, &c); err != nil {
			return nil, err
		}
		if err := s.validate(c); err != nil {
			return nil, fmt.Errorf("conformance: %s: %w", f, err)
		}
		s.Cases = append(s.Cases, c)
	}
	if len(s.Cases) == 0 {
		return nil, errors.New("conformance: no cases")
	}
	return s, nil
}

func readJSON(fsys fs.FS, name string, into any) error {
	data, err := fs.ReadFile(fsys, name)
	if err != nil {
		return fmt.Errorf("conformance: %w", err)
	}
	dec := json.NewDecoder(strings.NewReader(string(data)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(into); err != nil {
		return fmt.Errorf("conformance: %s: %w", name, err)
	}
	return nil
}

func (s *Set) validate(c Case) error {
	switch {
	case !slices.Contains([]string{ValidJSON, RightTool, Parallel, NoCall}, c.Group):
		return fmt.Errorf("group %q", c.Group)
	case len(c.Messages) == 0:
		return errors.New("no messages")
	case (c.Group == NoCall) != (len(c.Expect) == 0):
		return errors.New("every group but no-call expects a call")
	case c.Group == Parallel && len(c.Expect) < 2:
		return errors.New("a parallel case expects two calls or more")
	}
	for _, slot := range c.Expect {
		if len(slot) == 0 {
			return errors.New("an empty expectation")
		}
		for _, w := range slot {
			sch, ok := s.schemas[w.Tool]
			if !ok {
				return fmt.Errorf("opencode has no tool %q", w.Tool)
			}
			for arg, re := range w.Match {
				if _, err := regexp.Compile(re); err != nil {
					return fmt.Errorf("%s.%s: %w", w.Tool, arg, err)
				}
				if _, ok := sch.Properties[arg]; !ok {
					return fmt.Errorf("%s has no argument %q", w.Tool, arg)
				}
			}
			for arg := range w.Contains {
				if _, ok := sch.Properties[arg]; !ok {
					return fmt.Errorf("%s has no argument %q", w.Tool, arg)
				}
			}
		}
	}
	return nil
}

// Why a case fails.
const (
	reasonArguments  = "arguments"            // not JSON, or not the tool's keys and types
	reasonWrongTool  = "wrong tool"           // calls, but not the expected ones
	reasonNoCall     = "no call"              // text where a call was expected
	reasonWritten    = "call written as text" // the parser didn't take it, or the model doesn't know the format
	reasonUnexpected = "unexpected call"
	reasonEmpty      = "empty answer"
	reasonCutOff     = "cut off" // at the output limit
	reasonMalformed  = "malformed answer"
	reasonRefused    = "refused" // a 4xx
	reasonTimeout    = "timeout"
)

// check returns why the answer fails the case, and a detail; an empty reason
// when it passes.
func (s *Set) check(c Case, a chat.Answer) (reason, detail string) {
	calls := make([]call, len(a.Calls))
	for i, tc := range a.Calls {
		calls[i].tool = tc.Function.Name
		sch, ok := s.schemas[calls[i].tool]
		if !ok {
			return reasonWrongTool, fmt.Sprintf("there is no tool %q", calls[i].tool)
		}
		var args any
		if err := json.Unmarshal([]byte(tc.Function.Arguments), &args); err != nil {
			if a.Finish == "length" {
				return reasonCutOff, fmt.Sprintf("%s: %d tokens", calls[i].tool, a.OutputTokens)
			}
			return reasonArguments, fmt.Sprintf("%s: %v: %s", calls[i].tool, err, tc.Function.Arguments)
		}
		if err := sch.check("", args); err != nil {
			return reasonArguments, fmt.Sprintf("%s: %v", calls[i].tool, err)
		}
		calls[i].args, _ = args.(map[string]any) // every tool's schema is an object
	}

	written := s.written.MatchString(a.Text)
	if c.Group == NoCall {
		switch {
		case len(calls) > 0:
			return reasonUnexpected, describe(calls)
		case written:
			return reasonWritten, a.Text
		case strings.TrimSpace(a.Text) == "":
			if a.Finish == "length" {
				return reasonCutOff, fmt.Sprintf("%d tokens", a.OutputTokens)
			}
			return reasonEmpty, ""
		}
		return "", ""
	}
	if len(calls) == 0 {
		switch {
		case written:
			return reasonWritten, a.Text
		case a.Finish == "length":
			return reasonCutOff, fmt.Sprintf("%d tokens", a.OutputTokens)
		}
		return reasonNoCall, a.Text
	}
	if !assign(c.Expect, calls, make([]bool, len(calls))) {
		return reasonWrongTool, describe(calls)
	}
	return "", ""
}

type call struct {
	tool string
	args map[string]any
}

func describe(calls []call) string {
	out := make([]string, len(calls))
	for i, c := range calls {
		args, _ := json.Marshal(c.args) // it came from JSON
		out[i] = c.tool + " " + string(args)
	}
	return strings.Join(out, "; ")
}

// assign finds a call of its own for every expectation.
func assign(expect [][]Want, calls []call, used []bool) bool {
	if len(expect) == 0 {
		return true
	}
	for i, c := range calls {
		if used[i] || !slices.ContainsFunc(expect[0], func(w Want) bool { return w.fits(c) }) {
			continue
		}
		used[i] = true
		if assign(expect[1:], calls, used) {
			return true
		}
		used[i] = false
	}
	return false
}

func (w Want) fits(c call) bool {
	if c.tool != w.Tool {
		return false
	}
	text := func(arg string) (string, bool) {
		v, ok := c.args[arg]
		if s, isText := v.(string); isText {
			return s, true
		}
		b, _ := json.Marshal(v) // it came from JSON
		return string(b), ok
	}
	for arg, re := range w.Match {
		if v, ok := text(arg); !ok || !regexp.MustCompile(re).MatchString(v) { // validate compiled it
			return false
		}
	}
	for arg, parts := range w.Contains {
		v, ok := text(arg)
		if !ok || slices.ContainsFunc(parts, func(p string) bool { return !strings.Contains(v, p) }) {
			return false
		}
	}
	return true
}

// Options are how the cases are sent.
type Options struct {
	Parallel    int // requests at a time
	MaxTokens   int
	Timeout     time.Duration // of one request
	Temperature *float64      // nil: the server's default
	// Patience is how long a server in trouble is waited for. Its trouble is
	// never a result: the request is sent again, or the run stops.
	Patience chat.Patience
	// Done is told each request's end; nil for nobody.
	Done func(id, mode, reason string)
}

// Run sends every case twice, streamed and whole, as an engine parses the two
// with different code. A case passes when both answers do. The error is a
// server that can't be reached, which says nothing about the model.
func (s *Set) Run(ctx context.Context, client *chat.Client, o Options) (evals.Conformance, error) {
	ctx, stop := context.WithCancelCause(ctx)
	defer stop(nil)
	type job struct {
		c      Case
		stream bool
	}
	jobs := make(chan job)
	var (
		mu       sync.Mutex
		failures []evals.Failure
		wg       sync.WaitGroup
	)
	for range max(1, o.Parallel) {
		wg.Go(func() {
			for j := range jobs {
				mode := "whole"
				if j.stream {
					mode = "streamed"
				}
				reason, detail, err := s.try(ctx, client, j.c, j.stream, o)
				if err != nil {
					stop(fmt.Errorf("conformance: %s: %w", j.c.ID, err))
					continue
				}
				mu.Lock()
				if reason != "" {
					failures = append(failures, evals.Failure{Case: j.c.ID, Mode: mode, Reason: reason, Detail: evals.Redact(detail)})
				}
				if o.Done != nil {
					o.Done(j.c.ID, mode, reason)
				}
				mu.Unlock()
			}
		})
	}
	for _, c := range s.Cases {
		for _, stream := range []bool{true, false} {
			select {
			case jobs <- job{c, stream}:
			case <-ctx.Done():
			}
		}
	}
	close(jobs)
	wg.Wait()
	if err := context.Cause(ctx); err != nil {
		return evals.Conformance{}, err
	}

	slices.SortFunc(failures, func(a, b evals.Failure) int {
		return strings.Compare(a.Case+" "+a.Mode, b.Case+" "+b.Mode)
	})
	out := evals.Conformance{Groups: map[string]evals.Count{}, Failures: failures}
	for _, c := range s.Cases {
		n := out.Groups[c.Group]
		n.Cases++
		out.Cases++
		if !slices.ContainsFunc(failures, func(f evals.Failure) bool { return f.Case == c.ID }) {
			n.Passed++
			out.Passed++
		}
		out.Groups[c.Group] = n
	}
	out.Share = float64(out.Passed) / float64(out.Cases)
	return out, nil
}

// try sends one request. What the server answers, also an error, counts for or
// against the model; err is no answer, or a server that stayed in trouble
// (chat.Retryable), which says nothing about the model.
func (s *Set) try(ctx context.Context, client *chat.Client, c Case, stream bool, o Options) (reason, detail string, err error) {
	var a chat.Answer
	timedOut := false
	err = o.Patience.Do(ctx, func() error {
		one, cancel := context.WithTimeout(ctx, o.Timeout)
		defer cancel()
		var err error
		a, err = client.Complete(one, chat.Request{
			Messages: append([]chat.Message{{Role: "system", Content: s.system}}, c.Messages...),
			Tools:    s.tools, ToolChoice: c.ToolChoice, Temperature: o.Temperature, MaxTokens: o.MaxTokens, Stream: stream,
		})
		timedOut = errors.Is(one.Err(), context.DeadlineExceeded) && ctx.Err() == nil
		return err
	})
	var status *chat.StatusError
	switch {
	case err == nil:
		reason, detail = s.check(c, a)
		return reason, detail, nil
	case chat.Retryable(err):
		return "", "", err
	case errors.As(err, &status):
		return reasonRefused, status.Error(), nil
	case errors.Is(err, chat.ErrMalformed):
		return reasonMalformed, err.Error(), nil
	case timedOut:
		return reasonTimeout, o.Timeout.String(), nil
	}
	return "", "", err
}
