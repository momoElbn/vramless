package main

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// repo is the made-up project an agent session works on: a small Go module
// whose test fails until calc.Average divides by the right count. Its tools
// answer like opencode's, from memory: nothing runs and nothing is read from
// disk.
type repo struct {
	files map[string]string
}

const buggy = "return sum / float64(len(xs)-1)"

func newRepo() *repo {
	return &repo{files: map[string]string{
		"go.mod": "module example.com/calc\n\ngo 1.26\n",
		"README.md": "# calc\n\nSmall statistics helpers: Average, Median and Spread over float64 slices.\n" +
			"Run `go test ./...` before sending a change.\n",
		"main.go": `package main

import (
	"fmt"

	"example.com/calc/calc"
)

func main() {
	xs := []float64{2, 4, 6, 8}
	fmt.Printf("average %.2f, median %.2f, spread %.2f\n", calc.Average(xs), calc.Median(xs), calc.Spread(xs))
}
`,
		"calc/calc.go": `// Package calc has small statistics helpers.
package calc

import "slices"

// Average is the arithmetic mean of xs, 0 for none.
func Average(xs []float64) float64 {
	if len(xs) == 0 {
		return 0
	}
	var sum float64
	for _, x := range xs {
		sum += x
	}
	` + buggy + `
}

// Median is the middle value of xs, or the mean of the two middle values.
func Median(xs []float64) float64 {
	if len(xs) == 0 {
		return 0
	}
	s := slices.Clone(xs)
	slices.Sort(s)
	n := len(s)
	if n%2 == 1 {
		return s[n/2]
	}
	return (s[n/2-1] + s[n/2]) / 2
}

// Spread is the largest value minus the smallest.
func Spread(xs []float64) float64 {
	if len(xs) == 0 {
		return 0
	}
	return slices.Max(xs) - slices.Min(xs)
}
`,
		"calc/calc_test.go": `package calc

import "testing"

func TestAverage(t *testing.T) {
	for _, c := range []struct {
		xs   []float64
		want float64
	}{
		{nil, 0},
		{[]float64{5}, 5},
		{[]float64{2, 4, 6, 8}, 5},
	} {
		if got := Average(c.xs); got != c.want {
			t.Errorf("Average(%v) = %v, want %v", c.xs, got, c.want)
		}
	}
}

func TestMedian(t *testing.T) {
	if got := Median([]float64{3, 1, 2}); got != 2 {
		t.Errorf("Median = %v, want 2", got)
	}
}
`,
	}}
}

// fixed reports whether Average now divides by len(xs).
func (r *repo) fixed() bool {
	src := r.files["calc/calc.go"]
	return !strings.Contains(src, buggy) && strings.Contains(src, "float64(len(xs))")
}

// tools are the tool definitions sent with every request, in the OpenAI
// format, shaped like opencode's.
var tools = json.RawMessage(`[
{"type":"function","function":{"name":"list","description":"List the files and directories under a path of the project.","parameters":{"type":"object","properties":{"path":{"type":"string","description":"Directory, relative to the project root. Empty for the root."}},"required":[]}}},
{"type":"function","function":{"name":"read","description":"Read a file of the project.","parameters":{"type":"object","properties":{"path":{"type":"string","description":"File path, relative to the project root."}},"required":["path"]}}},
{"type":"function","function":{"name":"grep","description":"Search the project's files for a literal string. Returns matching lines as path:line:text.","parameters":{"type":"object","properties":{"pattern":{"type":"string"}},"required":["pattern"]}}},
{"type":"function","function":{"name":"edit","description":"Replace one exact occurrence of old_string with new_string in a file.","parameters":{"type":"object","properties":{"path":{"type":"string"},"old_string":{"type":"string"},"new_string":{"type":"string"}},"required":["path","old_string","new_string"]}}},
{"type":"function","function":{"name":"bash","description":"Run a shell command in the project root and return its output.","parameters":{"type":"object","properties":{"command":{"type":"string"}},"required":["command"]}}}
]`)

// run answers one tool call.
func (r *repo) run(name, arguments string) string {
	var a struct {
		Path, Pattern, Command string
		Old                    string `json:"old_string"`
		New                    string `json:"new_string"`
	}
	if err := json.Unmarshal([]byte(arguments), &a); err != nil {
		return fmt.Sprintf("error: the arguments aren't JSON: %v", err)
	}
	path := strings.TrimPrefix(strings.TrimPrefix(a.Path, "./"), "/")
	switch name {
	case "list":
		return r.list(strings.TrimSuffix(path, "/"))
	case "read":
		src, ok := r.files[path]
		if !ok {
			return "error: no such file: " + a.Path
		}
		return src
	case "grep":
		return r.grep(a.Pattern)
	case "edit":
		src, ok := r.files[path]
		if !ok {
			return "error: no such file: " + a.Path
		}
		if n := strings.Count(src, a.Old); n != 1 || a.Old == "" {
			return fmt.Sprintf("error: old_string occurs %d times in %s; it must occur once", n, a.Path)
		}
		r.files[path] = strings.Replace(src, a.Old, a.New, 1)
		return "edited " + a.Path
	case "bash":
		return r.bash(a.Command)
	}
	return "error: no tool named " + name
}

func (r *repo) list(dir string) string {
	seen := map[string]bool{}
	for p := range r.files {
		rest, ok := p, dir == "" || dir == "."
		if !ok {
			rest, ok = strings.CutPrefix(p, dir+"/")
		}
		if !ok {
			continue
		}
		if i := strings.Index(rest, "/"); i >= 0 {
			rest = rest[:i+1]
		}
		seen[rest] = true
	}
	if len(seen) == 0 {
		return "error: no such directory: " + dir
	}
	names := make([]string, 0, len(seen))
	for n := range seen {
		names = append(names, n)
	}
	slices.Sort(names)
	return strings.Join(names, "\n")
}

func (r *repo) grep(pattern string) string {
	if pattern == "" {
		return "error: empty pattern"
	}
	var out []string
	paths := make([]string, 0, len(r.files))
	for p := range r.files {
		paths = append(paths, p)
	}
	slices.Sort(paths)
	for _, p := range paths {
		for i, line := range strings.Split(r.files[p], "\n") {
			if strings.Contains(line, pattern) {
				out = append(out, fmt.Sprintf("%s:%d:%s", p, i+1, line))
			}
		}
	}
	if len(out) == 0 {
		return "no matches"
	}
	return strings.Join(out, "\n")
}

func (r *repo) bash(cmd string) string {
	switch {
	case strings.Contains(cmd, "go test"), strings.Contains(cmd, "go vet"), strings.Contains(cmd, "go build"):
		if strings.Contains(cmd, "go test") && !r.fixed() {
			return "--- FAIL: TestAverage (0.00s)\n    calc_test.go:15: Average([2 4 6 8]) = 6.666666666666667, want 5\n" +
				"    calc_test.go:15: Average([5]) = +Inf, want 5\nFAIL\nFAIL\texample.com/calc/calc\t0.003s\nok  \texample.com/calc\t0.002s [no test files]\nFAIL"
		}
		return "ok  \texample.com/calc/calc\t0.002s\nok  \texample.com/calc\t0.002s [no test files]"
	case strings.HasPrefix(strings.TrimSpace(cmd), "ls"):
		return r.list("")
	case strings.HasPrefix(strings.TrimSpace(cmd), "cat "):
		if src, ok := r.files[strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(cmd), "cat "))]; ok {
			return src
		}
	case strings.HasPrefix(strings.TrimSpace(cmd), "git "):
		return ""
	}
	return "(no output)"
}

// systemPrompt is close in kind to a coding agent's: rules for working in a
// repository, then project notes padded to about pad tokens (four characters
// a token), since a real session's prompt and tool definitions run to many
// thousand tokens before the first message.
func systemPrompt(pad int) string {
	var b strings.Builder
	b.WriteString(`You are a coding agent working in the user's repository through tools.

Rules:
- Read the code before you change it. Prefer small, targeted edits.
- Use the tools to inspect files, search the code, edit files and run commands. Never guess a file's contents.
- After a change, run the tests with the bash tool (go test ./...) and read the output.
- When the task is done and the tests pass, reply with a short summary of what you changed and stop calling tools.
- Keep answers short. Don't explain what you're about to do at length; do it.

Project notes:
`)
	note := "- The calc package is used by several internal reports; keep its exported names and documentation comments stable, and keep functions free of allocations where they are today.\n"
	for b.Len() < pad*4 {
		b.WriteString(note)
	}
	return b.String()
}

const task = "The tests of package calc fail. Find out why and fix it, then run the tests to check."
