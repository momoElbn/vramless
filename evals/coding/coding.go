// Package coding scores a model on small repository tasks: the model works on a
// Go project with opencode's tools, in a container without a network, and tests
// it never sees decide whether it is done (PLAN.md, Phase 16).
//
// The loop is our own and not opencode, so that a score moves with the model and
// not with opencode's releases.
package coding

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/momoElbn/vramless/evals"
	"github.com/momoElbn/vramless/evals/internal/chat"
)

const root = "coding/testdata/tasks"

// Task is a folder of coding/testdata/tasks: task.json, repo/ (what the model
// gets), hidden/ (what the check adds to it), and for the tests only solution/
// (a reference) and right/ and wrong/ (scripts that change the repository as a
// model might, which the check has to pass and fail). go.mod is written from
// Module: a folder with a go.mod can't be part of the suite's embedded files.
type Task struct {
	ID          string `json:"-"`
	Module      string `json:"module"`
	Instruction string `json:"instruction"`
	// Check is a bash command that succeeds when the task is done.
	Check string `json:"check"`
	// KeepTests says that the model's test files are the work, so the check
	// keeps them. Otherwise only the task's own tests decide.
	KeepTests bool `json:"keep_tests,omitempty"`

	files fs.FS
}

// Load reads the tasks of the suite.
func Load(fsys fs.FS) ([]Task, error) {
	dirs, err := fs.ReadDir(fsys, root)
	if err != nil {
		return nil, fmt.Errorf("coding: %w", err)
	}
	var out []Task
	for _, d := range dirs {
		sub, err := fs.Sub(fsys, path.Join(root, d.Name()))
		if err != nil {
			return nil, fmt.Errorf("coding: %w", err)
		}
		data, err := fs.ReadFile(sub, "task.json")
		if err != nil {
			return nil, fmt.Errorf("coding: %s: %w", d.Name(), err)
		}
		t := Task{ID: d.Name(), files: sub}
		if err := json.Unmarshal(data, &t); err != nil {
			return nil, fmt.Errorf("coding: %s: %w", d.Name(), err)
		}
		if t.Module == "" || t.Instruction == "" || t.Check == "" {
			return nil, fmt.Errorf("coding: %s: task.json lacks a field", d.Name())
		}
		out = append(out, t)
	}
	return out, nil
}

// overlay returns the files of one of the task's folders, by path.
func (t Task) overlay(dir string) (map[string][]byte, error) {
	out := map[string][]byte{}
	err := fs.WalkDir(t.files, dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := fs.ReadFile(t.files, p)
		out[strings.TrimPrefix(p, dir+"/")] = data
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("coding: %s: %w", t.ID, err)
	}
	return out, nil
}

// put writes files into the box.
func put(ctx context.Context, b box, files map[string][]byte) error {
	for name, data := range files {
		out, err := save(ctx, b, name, string(data))
		if err == nil && out != "" {
			err = errors.New(out)
		}
		if err != nil {
			return fmt.Errorf("coding: write %s: %w", name, err)
		}
	}
	return nil
}

func (t Task) goMod() []byte { return []byte("module " + t.Module + "\n\ngo 1.27\n") }

func (t Task) setUp(ctx context.Context, b box) error {
	files, err := t.overlay("repo")
	if err != nil {
		return err
	}
	files["go.mod"] = t.goMod()
	return put(ctx, b, files)
}

const checkTimeout = 5 * time.Minute

// check judges the code the model left. It writes go.mod again and adds the
// hidden files; unless the model's tests are the work, it also puts the
// repository's test files back and takes out the test files the model added,
// so that only the task's own tests decide. Then it runs the task's check.
func (t Task) check(ctx context.Context, b box) (passed bool, output string, err error) {
	hidden, err := t.overlay("hidden")
	if err != nil {
		return false, "", err
	}
	files := map[string][]byte{"go.mod": t.goMod()}
	if !t.KeepTests {
		repo, err := t.overlay("repo")
		if err != nil {
			return false, "", err
		}
		for name, data := range repo {
			if strings.HasSuffix(name, "_test.go") {
				files[name] = data
			}
		}
		ours := func(name string) bool {
			_, inRepo := repo[name]
			_, inHidden := hidden[name]
			return inRepo || inHidden
		}
		if err := removeTests(ctx, b, ours); err != nil {
			return false, "", err
		}
	}
	maps.Copy(files, hidden)
	if err := put(ctx, b, files); err != nil {
		return false, "", err
	}
	out, code, err := b.exec(ctx, command{argv: []string{"bash", "-c", t.Check}, timeout: checkTimeout})
	return code == 0 && err == nil, out, err
}

// removeTests deletes the project's test files that keep doesn't name.
func removeTests(ctx context.Context, b box, keep func(name string) bool) error {
	out, code, err := b.exec(ctx, bash(`find . -type f -name '*_test.go' -print0`))
	if err == nil && code != 0 {
		err = errors.New(strings.TrimSpace(out))
	}
	if err != nil {
		return fmt.Errorf("coding: find the test files: %w", err)
	}
	var extra []string
	for _, name := range strings.Split(out, "\x00") {
		if name = strings.TrimPrefix(name, "./"); name != "" && !keep(name) {
			extra = append(extra, name)
		}
	}
	if len(extra) == 0 {
		return nil
	}
	out, code, err = b.exec(ctx, command{argv: append([]string{"rm", "-f", "--"}, extra...), timeout: fileTimeout})
	if err == nil && code != 0 {
		err = errors.New(strings.TrimSpace(out))
	}
	if err != nil {
		return fmt.Errorf("coding: take out the model's test files: %w", err)
	}
	return nil
}

// Runner runs tasks on one model.
type Runner struct {
	Client         *chat.Client
	Image          string
	Suite          evals.CodingSuite
	MaxTokens      int // of one answer
	RequestTimeout time.Duration

	system string
	tools  []json.RawMessage
}

// NewRunner reads what every task shares from the suite.
func NewRunner(fsys fs.FS, r Runner) (*Runner, error) {
	system, err := fs.ReadFile(fsys, "coding/system.txt")
	if err != nil {
		return nil, fmt.Errorf("coding: %w", err)
	}
	r.system = string(system)
	r.tools, err = tools(fsys)
	return &r, err
}

// Attempt lets the model work on the task in a new container, and checks the
// result. The error is a server or a Docker that doesn't work, which says
// nothing about the model.
func (r *Runner) Attempt(ctx context.Context, t Task, round int) (a evals.Attempt, err error) {
	limit := time.Duration(r.Suite.MaxMinutes) * time.Minute
	c, err := start(ctx, r.Image, limit+shellMax+checkTimeout+time.Minute)
	if err != nil {
		return a, err
	}
	defer func() { err = errors.Join(err, c.remove()) }()
	return r.attempt(ctx, c, t, round, limit)
}

func (r *Runner) attempt(ctx context.Context, b box, t Task, round int, limit time.Duration) (evals.Attempt, error) {
	a := evals.Attempt{Task: t.ID, Round: round}
	if err := t.setUp(ctx, b); err != nil {
		return a, err
	}
	began := time.Now()
	err := r.loop(ctx, b, t, &a, limit)
	a.Seconds = float64(time.Since(began).Round(100*time.Millisecond)) / float64(time.Second)
	if err != nil {
		return a, err
	}
	// Checked however the model stopped: work that is done counts.
	passed, out, err := t.check(ctx, b)
	if err != nil {
		return a, err
	}
	if a.Passed = passed; !passed {
		if r := []rune(strings.TrimSpace(out)); len(r) > 280 {
			out = "…" + string(r[len(r)-280:])
		}
		a.Detail = evals.Redact(strings.TrimSpace(out))
	}
	return a, nil
}

// Why a model stopped.
const (
	endedAnswer  = "answered"
	endedTurns   = "turn limit"
	endedTime    = "time limit"
	endedCutOff  = "cut off"          // an answer at the output limit
	endedBroken  = "malformed answer" // the server's
	endedRefused = "refused"          // a 4xx, as when the context is full
)

// loop sends the conversation to the model, runs the tools it calls and sends
// the results back, until it answers without a call.
func (r *Runner) loop(ctx context.Context, b box, t Task, a *evals.Attempt, limit time.Duration) error {
	timed, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	messages := []chat.Message{{Role: "system", Content: r.system}, {Role: "user", Content: t.Instruction}}
	for a.Turns < r.Suite.MaxTurns {
		one, done := context.WithTimeout(timed, r.RequestTimeout)
		answer, err := r.Client.Complete(one, chat.Request{Messages: messages, Tools: r.tools, MaxTokens: r.MaxTokens, Stream: true})
		late := one.Err() != nil && ctx.Err() == nil
		done()
		a.Turns++
		a.InputTokens += answer.PromptTokens
		a.OutputTokens += answer.OutputTokens
		var status *chat.StatusError
		switch {
		case err == nil:
		case late:
			a.Ended = endedTime
			return nil
		case chat.Retryable(err): // the server's trouble: the attempt isn't scored
			return fmt.Errorf("coding: %s: %w", t.ID, err)
		case errors.As(err, &status):
			a.Ended = endedRefused + ": " + evals.Redact(status.Error())
			return nil
		case errors.Is(err, chat.ErrMalformed):
			a.Ended = endedBroken + ": " + evals.Redact(err.Error())
			return nil
		default:
			return fmt.Errorf("coding: %s: %w", t.ID, err)
		}
		if len(answer.Calls) == 0 {
			a.Ended = endedAnswer
			if answer.Finish == "length" {
				a.Ended = endedCutOff
			}
			return nil
		}

		results := make([]chat.Message, len(answer.Calls))
		calls := slices.Clone(answer.Calls)
		for i, c := range answer.Calls {
			a.ToolCalls++
			out, err := runTool(timed, b, c.Function)
			if timed.Err() != nil && ctx.Err() == nil {
				a.Ended = endedTime
				return nil
			}
			if errors.Is(err, errCall) {
				a.FailedToolCalls++
				out = "Error: " + err.Error()
				if !json.Valid([]byte(c.Function.Arguments)) {
					calls[i].Function.Arguments = "{}" // chat templates parse it again
				}
			} else if err != nil {
				return fmt.Errorf("coding: %s: %w", t.ID, err)
			}
			results[i] = chat.Message{Role: "tool", ToolCallID: c.ID, Content: strings.ToValidUTF8(out, "?")}
		}
		messages = append(messages, chat.Message{Role: "assistant", Content: answer.Text, ToolCalls: calls})
		messages = append(messages, results...)
	}
	a.Ended = endedTurns
	return nil
}
