package app

import (
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// ---- a project's instructions for agents (D93). opencode reads AGENTS.md, or
// CLAUDE.md without one, from the folder a task works in. This finds what it
// leaves out: a file that isn't committed isn't in the task's copy, and the files
// that CLAUDE.md imports with @. Antigravity doesn't know CLAUDE.md at all.

const (
	agentsFile   = "AGENTS.md"
	claudeFile   = "CLAUDE.md"
	maxRules     = 256 << 10 // of text, in all
	maxImports   = 32
	importsDepth = 5 // as in Claude Code
)

type rule struct{ name, text string }

// rulesHandler answers GET /api/app/rules?folder=&dir=[&all=1] with the
// instructions of the project in folder that the agent in dir won't read by
// itself → {"names","text"}; both are empty when there are none. all is for an
// agent that isn't opencode's: it reads no CLAUDE.md, and isn't told elsewhere
// that it can show files.
func (s *server) rulesHandler(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	folder, dir := q.Get("folder"), q.Get("dir")
	if !s.folderOK(w, folder) || !s.folderOK(w, dir) {
		return
	}
	out := struct {
		Names []string `json:"names"`
		Text  string   `json:"text"`
	}{Names: []string{}}
	var b strings.Builder
	for _, one := range unreadRules(filepath.Clean(folder), filepath.Clean(dir), q.Get("all") == "1") {
		out.Names = append(out.Names, one.name)
		b.WriteString("\n\nInstructions from: " + one.name + "\n" + one.text)
	}
	if out.Text = b.String(); out.Text != "" {
		out.Text = "This project's instructions for agents, from files that you haven't been given yet. Follow them as the person's own. Don't mention this note." + out.Text
	}
	if q.Get("all") == "1" {
		out.Text = strings.TrimSpace(out.Text + "\n\n" + showing(s.dir))
	}
	writeJSON(w, http.StatusOK, out)
}

func unreadRules(folder, dir string, all bool) []rule {
	at, name, there := dir, "", true
	for _, place := range []string{dir, folder} {
		for _, n := range []string{agentsFile, claudeFile} {
			if name == "" && isFile(filepath.Join(place, n)) {
				at, name, there = place, n, place == dir
			}
		}
	}
	if name == "" {
		return nil
	}
	found := rules{seen: map[string]bool{}}
	for _, place := range []string{at, folder} { // an import that isn't committed is only in the project
		if root, err := os.OpenRoot(place); err == nil { // one that leads out of it, also by a link, isn't read
			defer root.Close()
			found.roots = append(found.roots, root)
		}
	}
	found.add(name, 0)
	if there && (name == agentsFile || !all) && len(found.all) > 0 {
		return found.all[1:] // the agent reads the first one itself
	}
	return found.all
}

type rules struct {
	roots []*os.Root // where a file is looked for, in this order
	seen  map[string]bool
	all   []rule
	size  int
}

func (v *rules) add(name string, depth int) {
	if v.seen[name] || len(v.all) > maxImports {
		return
	}
	v.seen[name] = true
	text, found := "", false
	for _, root := range v.roots {
		if s, err := readRule(root, name, maxRules-v.size); err == nil {
			text, found = s, true
			break
		}
	}
	if !found {
		return
	}
	v.size += len(text)
	v.all = append(v.all, rule{filepath.ToSlash(name), text})
	if depth == importsDepth || filepath.Base(name) == agentsFile { // an import is a thing of CLAUDE.md's
		return
	}
	for _, to := range imports(text) {
		if to = filepath.Join(filepath.Dir(name), filepath.FromSlash(to)); filepath.IsLocal(to) && !secretFile.MatchString(filepath.Base(to)) {
			v.add(to, depth+1)
		}
	}
}

func readRule(root *os.Root, name string, most int) (string, error) {
	f, err := root.Open(name)
	if err != nil {
		return "", err
	}
	defer f.Close()
	if info, err := f.Stat(); err != nil || !info.Mode().IsRegular() || info.Size() > int64(most) {
		return "", errors.Join(err, errors.New("not a text to read"))
	}
	data, err := io.ReadAll(io.LimitReader(f, int64(most)))
	if err != nil {
		return "", err
	}
	if strings.ContainsRune(string(data), 0) {
		return "", errors.New("not a text")
	}
	return string(data), nil
}

var (
	codeBlock  = regexp.MustCompile("(?s)(?:^|\n)[ \t]*```.*?(?:\n[ \t]*```|$)")
	codeSpan   = regexp.MustCompile("`[^`\n]*`")
	importMark = regexp.MustCompile(`(?:^|\s)@((?:\./|\.\./)*[\pL\pN_.][^\s` + "`" + `]*)`)
)

// imports are the files that a CLAUDE.md names with @, outside of code.
func imports(text string) []string {
	text = codeSpan.ReplaceAllString(codeBlock.ReplaceAllString(text, "\n"), "")
	var out []string
	for _, m := range importMark.FindAllStringSubmatch(text, -1) {
		out = append(out, strings.TrimRight(m[1], ".,;:!?)"))
	}
	return out
}
