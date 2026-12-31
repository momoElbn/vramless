package coding

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/momoElbn/vramless/evals/internal/chat"
)

// offered are the tools a model gets, with opencode's own definitions
// (conformance/opencode/tools.json).
var offered = []string{"read", "write", "edit", "glob", "grep", "shell"}

// tools loads the definitions of the offered tools.
func tools(fsys fs.FS) ([]json.RawMessage, error) {
	data, err := fs.ReadFile(fsys, "conformance/opencode/tools.json")
	if err != nil {
		return nil, fmt.Errorf("coding: %w", err)
	}
	var all, out []json.RawMessage
	if err := json.Unmarshal(data, &all); err != nil {
		return nil, fmt.Errorf("coding: tools.json: %w", err)
	}
	for _, raw := range all {
		var t struct {
			Function struct {
				Name string `json:"name"`
			} `json:"function"`
		}
		if err := json.Unmarshal(raw, &t); err != nil {
			return nil, fmt.Errorf("coding: tools.json: %w", err)
		}
		if slices.Contains(offered, t.Function.Name) {
			out = append(out, raw)
		}
	}
	if len(out) != len(offered) {
		return nil, fmt.Errorf("coding: tools.json has %d of the %d tools", len(out), len(offered))
	}
	return out, nil
}

// errCall is a tool call that can't be run. Its text goes back to the model.
var errCall = errors.New("invalid tool call")

const (
	maxResult    = 40_000 // characters of a result that the model gets
	maxLine      = 2_000
	readLines    = 2_000
	grepLines    = 100
	shellTimeout = 2 * time.Minute
	shellMax     = 10 * time.Minute
	fileTimeout  = 30 * time.Second
)

// runTool runs one call. Its error is errCall, or a box that doesn't work.
func runTool(ctx context.Context, b box, f chat.Function) (string, error) {
	run, ok := map[string]func(context.Context, box, string) (string, error){
		"read": readFile, "write": writeFile, "edit": editFile, "glob": globFiles, "grep": grepFiles, "shell": shell,
	}[f.Name]
	if !ok {
		return "", fmt.Errorf("%w: there is no tool %q", errCall, f.Name)
	}
	out, err := run(ctx, b, f.Arguments)
	if r := []rune(out); len(r) > maxResult {
		out = string(r[:maxResult]) + "\n[The rest is cut off.]"
	}
	return out, err
}

// arguments reads a call's arguments, and refuses one without a required key.
func arguments(raw string, into any, required ...string) error {
	var keys map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &keys); err != nil {
		return fmt.Errorf("%w: the arguments aren't a JSON object: %w", errCall, err)
	}
	for _, k := range required {
		if _, ok := keys[k]; !ok {
			return fmt.Errorf("%w: %q is missing", errCall, k)
		}
	}
	if err := json.Unmarshal([]byte(raw), into); err != nil {
		return fmt.Errorf("%w: %w", errCall, err)
	}
	return nil
}

func bash(script string, args ...string) command {
	return command{argv: append([]string{"bash", "-c", script, "bash"}, args...), timeout: fileTimeout}
}

func readFile(ctx context.Context, b box, raw string) (string, error) {
	var a struct {
		Path   string `json:"path"`
		Offset int    `json:"offset"`
		Limit  int    `json:"limit"`
	}
	if err := arguments(raw, &a, "path"); err != nil {
		return "", err
	}
	out, code, err := b.exec(ctx, bash(`if [ -d "$1" ]; then ls -1Ap -- "$1"; else cat -- "$1"; fi`, a.Path))
	if err != nil || code != 0 {
		return failed(out, code), err
	}
	lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	from := max(a.Offset, 1)
	if from > len(lines) {
		return fmt.Sprintf("Error: it has %d lines, and the offset is %d", len(lines), from), nil
	}
	to := len(lines)
	if n := min(max(a.Limit, 0), readLines); n > 0 {
		to = min(to, from-1+n)
	} else {
		to = min(to, from-1+readLines)
	}
	var s strings.Builder
	for i, l := range lines[from-1 : to] {
		if r := []rune(l); len(r) > maxLine {
			l = string(r[:maxLine]) + "…"
		}
		fmt.Fprintf(&s, "%d: %s\n", from+i, l)
	}
	if to < len(lines) {
		fmt.Fprintf(&s, "[Lines %d to %d of %d. Use offset to read on.]\n", from, to, len(lines))
	}
	return s.String(), nil
}

// failed is the result of a command that didn't work. The model reads it; it
// isn't a failed tool call.
func failed(out string, code int) string {
	if code == 0 {
		return out
	}
	return fmt.Sprintf("Error (exit code %d): %s", code, strings.TrimSpace(out))
}

func save(ctx context.Context, b box, name, content string) (string, error) {
	c := bash(`mkdir -p -- "$(dirname -- "$1")" && cat >"$1"`, name)
	c.stdin = []byte(content)
	out, code, err := b.exec(ctx, c)
	if err != nil || code != 0 {
		return failed(out, code), err
	}
	return "", nil
}

func writeFile(ctx context.Context, b box, raw string) (string, error) {
	var a struct {
		Path    string `json:"path"`
		Content string `json:"content"`
	}
	if err := arguments(raw, &a, "path", "content"); err != nil {
		return "", err
	}
	if out, err := save(ctx, b, a.Path, a.Content); out != "" || err != nil {
		return out, err
	}
	return "Wrote " + a.Path, nil
}

func editFile(ctx context.Context, b box, raw string) (string, error) {
	var a struct {
		Path       string `json:"path"`
		Old        string `json:"oldString"`
		New        string `json:"newString"`
		ReplaceAll bool   `json:"replaceAll"`
	}
	if err := arguments(raw, &a, "path", "oldString", "newString"); err != nil {
		return "", err
	}
	text, code, err := b.exec(ctx, bash(`cat -- "$1"`, a.Path))
	if err != nil || code != 0 {
		return failed(text, code), err
	}
	switch {
	case a.Old == "":
		return "Error: oldString is empty", nil
	case a.Old == a.New:
		return "Error: oldString and newString are the same", nil
	case len(text) >= maxOutput:
		return "Error: the file is too large to edit", nil
	}
	edited, n, problem := replace(text, a.Old, a.New, a.ReplaceAll)
	if problem != "" {
		return "Error: " + problem + " in " + a.Path, nil
	}
	if out, err := save(ctx, b, a.Path, edited); out != "" || err != nil {
		return out, err
	}
	return fmt.Sprintf("Edited %s: %d replaced", a.Path, n), nil
}

func globFiles(ctx context.Context, b box, raw string) (string, error) {
	var a struct {
		Pattern string `json:"pattern"`
		Path    string `json:"path"`
		Hidden  bool   `json:"hidden"`
		Limit   int    `json:"limit"`
	}
	if err := arguments(raw, &a, "pattern"); err != nil {
		return "", err
	}
	root := a.Path
	if root == "" {
		root = "."
	}
	// A pattern may be absolute, as the system prompt names the project's path.
	pattern := strings.TrimPrefix(a.Pattern, "./")
	if path.IsAbs(pattern) {
		root, pattern = "/home/dev", strings.TrimPrefix(pattern, "/home/dev/")
	}
	re, err := globRE(pattern)
	if err != nil {
		return "Error: " + err.Error(), nil
	}
	out, code, err := b.exec(ctx, bash(`cd -- "$1" && find . -type f | sort`, root))
	if err != nil || code != 0 {
		return failed(out, code), err
	}
	var found []string
	for f := range strings.Lines(out) {
		f = strings.TrimPrefix(strings.TrimSpace(f), "./")
		if !a.Hidden && (strings.HasPrefix(f, ".") || strings.Contains(f, "/.")) {
			continue
		}
		if re.MatchString(f) {
			found = append(found, path.Join(root, f))
		}
	}
	return list(found, a.Limit), nil
}

func list(lines []string, limit int) string {
	if len(lines) == 0 {
		return "Nothing found"
	}
	if limit <= 0 {
		limit = grepLines
	}
	if len(lines) > limit {
		return strings.Join(lines[:limit], "\n") + fmt.Sprintf("\n[%d more. Use limit to see them.]", len(lines)-limit)
	}
	return strings.Join(lines, "\n")
}

// globRE turns a glob pattern into a regular expression: *, **, ?, [a-z] and
// {a,b}.
func globRE(glob string) (*regexp.Regexp, error) {
	var s strings.Builder
	s.WriteString("^")
	depth := 0
	for i := 0; i < len(glob); i++ {
		switch c := glob[i]; {
		case strings.HasPrefix(glob[i:], "**/"):
			s.WriteString("(?:.*/)?")
			i += 2
		case strings.HasPrefix(glob[i:], "**"):
			s.WriteString(".*")
			i++
		case c == '*':
			s.WriteString("[^/]*")
		case c == '?':
			s.WriteString("[^/]")
		case c == '{':
			s.WriteString("(?:")
			depth++
		case c == '}' && depth > 0:
			s.WriteString(")")
			depth--
		case c == ',' && depth > 0:
			s.WriteString("|")
		case c == '[' || c == ']':
			s.WriteByte(c)
		default:
			s.WriteString(regexp.QuoteMeta(string(c)))
		}
	}
	s.WriteString("$")
	re, err := regexp.Compile(s.String())
	if err != nil {
		return nil, fmt.Errorf("the pattern %q isn't valid", glob)
	}
	return re, nil
}

func grepFiles(ctx context.Context, b box, raw string) (string, error) {
	var a struct {
		Pattern string `json:"pattern"`
		Path    string `json:"path"`
		Include string `json:"include"`
		Literal bool   `json:"literal"`
		Case    *bool  `json:"caseSensitive"`
		Limit   int    `json:"limit"`
	}
	if err := arguments(raw, &a, "pattern"); err != nil {
		return "", err
	}
	argv := []string{"grep", "-rnIH", "--exclude-dir=.git"}
	if a.Literal {
		argv = append(argv, "-F")
	} else {
		argv = append(argv, "-P") // closest to ripgrep's expressions
	}
	if a.Case != nil && !*a.Case {
		argv = append(argv, "-i")
	}
	if a.Path == "" {
		a.Path = "."
	}
	include := func(string) bool { return true }
	if a.Include != "" {
		re, err := globRE(strings.TrimPrefix(a.Include, "./"))
		if err != nil {
			return "Error: " + err.Error(), nil
		}
		include = func(f string) bool { return re.MatchString(f) || re.MatchString(path.Base(f)) }
	}
	out, code, err := b.exec(ctx, command{argv: append(argv, "-e", a.Pattern, "--", a.Path), timeout: fileTimeout})
	if err != nil || code > 1 { // 1: no match
		return failed(out, code), err
	}
	var found []string
	for l := range strings.Lines(out) {
		l = strings.TrimPrefix(strings.TrimSuffix(l, "\n"), "./")
		if file, _, _ := strings.Cut(l, ":"); include(file) {
			if r := []rune(l); len(r) > maxLine {
				l = string(r[:maxLine]) + "…"
			}
			found = append(found, l)
		}
	}
	return list(found, a.Limit), nil
}

func shell(ctx context.Context, b box, raw string) (string, error) {
	var a struct {
		Command    string `json:"command"`
		Workdir    string `json:"workdir"`
		Timeout    int    `json:"timeout"` // ms
		Background bool   `json:"background"`
		Persistent bool   `json:"persistent"`
	}
	if err := arguments(raw, &a, "command"); err != nil {
		return "", err
	}
	if a.Background || a.Persistent {
		return "Error: this session has no background processes", nil
	}
	timeout := shellTimeout
	if a.Timeout > 0 {
		timeout = min(max(time.Duration(a.Timeout)*time.Millisecond, time.Second), shellMax)
	}
	out, code, err := b.exec(ctx, command{argv: []string{"bash", "-c", a.Command}, dir: a.Workdir, timeout: timeout})
	switch {
	case err != nil:
		return "", err
	case code == timedOut:
		out += "\nThe command was stopped after " + timeout.String()
	case code != 0:
		out += "\nCommand exited with code " + strconv.Itoa(code)
	case out == "":
		out = "(no output)"
	}
	return out, nil
}

// replace replaces old with new in text, as opencode's edit tool describes it:
// an exact match, or else one that ignores typographic quote, dash and space
// variants, or else one that also ignores white space at the end of each line.
// What is replaced is the file's own text. It returns the new text and the
// number of places, or a problem for the model.
func replace(text, old, new string, all bool) (string, int, string) {
	for _, trim := range []bool{false, true} {
		var spans [][2]int
		if !trim && strings.Contains(text, old) {
			for at := 0; ; {
				i := strings.Index(text[at:], old)
				if i < 0 {
					break
				}
				spans = append(spans, [2]int{at + i, at + i + len(old)})
				at += i + len(old)
			}
		} else {
			spans = loose(text, old, trim)
		}
		switch {
		case len(spans) == 0:
			continue
		case len(spans) > 1 && !all:
			return "", 0, fmt.Sprintf("oldString occurs %d times: add surrounding text to make it unique, or set replaceAll", len(spans))
		}
		for i := len(spans) - 1; i >= 0; i-- {
			text = text[:spans[i][0]] + new + text[spans[i][1]:]
		}
		return text, len(spans), ""
	}
	return "", 0, "oldString was not found"
}

// loose finds old in text once both are normalized (typographic variants, and
// with trim the white space at the ends of lines), and returns where each match
// is in text.
func loose(text, old string, trim bool) [][2]int {
	norm, from, to := normalize(text, trim)
	want, _, _ := normalize(old, trim)
	if want == "" {
		return nil
	}
	var spans [][2]int
	for at := 0; ; {
		i := strings.Index(norm[at:], want)
		if i < 0 {
			return spans
		}
		start, end := at+i, at+i+len(want)
		spans = append(spans, [2]int{from[start], to[end-1]})
		at = end
	}
}

// normalize returns s with typographic quotes, dashes and spaces made plain,
// and with trim the spaces and tabs at the ends of lines left out. For each byte
// of the result, from and to are where the rune it belongs to starts and ends
// in s.
func normalize(s string, trim bool) (norm string, from, to []int) {
	var b strings.Builder
	keep := func(r rune, start, end int) {
		n := b.Len()
		b.WriteRune(r)
		for range b.Len() - n {
			from, to = append(from, start), append(to, end)
		}
	}
	lineEnd := 0 // where the line's white space at the end starts
	for i, r := range s {
		if trim && i >= lineEnd {
			lineEnd = len(s)
			if nl := strings.IndexByte(s[i:], '\n'); nl >= 0 {
				lineEnd = i + nl
			}
			lineEnd = i + len(strings.TrimRight(s[i:lineEnd], " \t"))
		}
		end := i + utf8.RuneLen(r)
		if trim && i >= lineEnd && r != '\n' {
			continue
		}
		keep(plain(r), i, end)
	}
	return b.String(), from, to
}

// plain is the ASCII form of a typographic quote, dash or space.
func plain(r rune) rune {
	switch r {
	case '‘', '’', '‚', '‛', '′':
		return '\''
	case '“', '”', '„', '‟', '″':
		return '"'
	case '‐', '‑', '‒', '–', '—', '―', '−':
		return '-'
	case '\u00a0', '\u2007', '\u202f', '\u205f', '\u3000':
		return ' '
	}
	if r >= '\u2000' && r <= '\u200a' {
		return ' '
	}
	return r
}
