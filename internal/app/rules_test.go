package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestUnreadRules(t *testing.T) {
	long := strings.Repeat("x", maxRules)
	for name, c := range map[string]struct {
		folder, dir map[string]string
		all         bool
		want        []string
	}{
		"none":                     {nil, nil, false, nil},
		"the agent reads it":       {nil, map[string]string{"CLAUDE.md": "Use tabs."}, false, nil},
		"an agent that doesn't":    {nil, map[string]string{"CLAUDE.md": "Use tabs."}, true, []string{"CLAUDE.md"}},
		"AGENTS.md goes first":     {nil, map[string]string{"CLAUDE.md": "@a.md", "AGENTS.md": "@a.md", "a.md": "x"}, true, nil},
		"not committed":            {map[string]string{"CLAUDE.md": "See @a.md", "a.md": "x"}, nil, false, []string{"CLAUDE.md", "a.md"}},
		"AGENTS.md not committed":  {map[string]string{"AGENTS.md": "x", "CLAUDE.md": "y"}, nil, false, []string{"AGENTS.md"}},
		"the committed one counts": {map[string]string{"AGENTS.md": "mine"}, map[string]string{"CLAUDE.md": "ours"}, false, nil},
		"imports":                  {nil, map[string]string{"CLAUDE.md": "Read @docs/a.md, and\n@./b.md.", "docs/a.md": "@c.md @../b.md", "docs/c.md": "@a.md", "b.md": "b"}, false, []string{"docs/a.md", "docs/c.md", "b.md"}},
		"an import of one's own":   {map[string]string{"mine.md": "x"}, map[string]string{"CLAUDE.md": "@mine.md"}, false, []string{"mine.md"}},
		"code and people":          {nil, map[string]string{"CLAUDE.md": "`@a.md`, me@a.md\n```\n@a.md\n```\n@nobody", "a.md": "x"}, false, nil},
		"out of the project":       {nil, map[string]string{"CLAUDE.md": "@../secret.md @~/secret.md @/etc/hosts @.env @keys/id_rsa", ".env": "K=1", "keys/id_rsa": "k"}, false, nil},
		"too large":                {nil, map[string]string{"CLAUDE.md": "@long.md @a.md", "long.md": long, "a.md": "x"}, false, []string{"a.md"}},
		"not a text":               {nil, map[string]string{"CLAUDE.md": "@a.png @docs", "a.png": "\x89PNG\x00", "docs/a.md": "x"}, false, nil},
	} {
		t.Run(name, func(t *testing.T) {
			base := t.TempDir()
			if err := os.WriteFile(filepath.Join(base, "secret.md"), []byte("secret"), 0o600); err != nil {
				t.Fatal(err)
			}
			place := func(at string, files map[string]string) string {
				at = filepath.Join(base, at)
				if err := os.MkdirAll(at, 0o700); err != nil {
					t.Fatal(err)
				}
				for f, text := range files {
					if err := os.MkdirAll(filepath.Dir(filepath.Join(at, f)), 0o700); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(filepath.Join(at, f), []byte(text), 0o600); err != nil {
						t.Fatal(err)
					}
				}
				return at
			}
			var got []string
			for _, r := range unreadRules(place("project", c.folder), place("copy", c.dir), c.all) {
				got = append(got, r.name)
			}
			if !slices.Equal(got, c.want) {
				t.Errorf("got %q, want %q", got, c.want)
			}
		})
	}
}

// A link in the project that leads out of it isn't followed.
func TestRulesBehindALink(t *testing.T) {
	dir, out := t.TempDir(), filepath.Join(t.TempDir(), "mine.md")
	if err := os.WriteFile(out, []byte("private"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "CLAUDE.md"), []byte("@link.md"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(out, filepath.Join(dir, "link.md")); err != nil {
		t.Skip("no links here:", err)
	}
	if got := unreadRules(dir, dir, false); len(got) != 0 {
		t.Errorf("it read %+v", got)
	}
}

func TestRulesHandler(t *testing.T) {
	project := t.TempDir()
	if err := os.WriteFile(filepath.Join(project, "CLAUDE.md"), []byte("Use tabs."), 0o600); err != nil {
		t.Fatal(err)
	}
	s := testServer(t, serverConfig{Session: "s", PrefsDir: t.TempDir()})
	if err := s.prefs.set(Prefs{Projects: []string{project}, Access: "commands", Effort: "medium"}); err != nil {
		t.Fatal(err)
	}
	ask := func(dir, more string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		s.rulesHandler(w, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/app/rules?folder="+url.QueryEscape(project)+"&dir="+url.QueryEscape(dir)+more, nil))
		return w
	}
	var v struct {
		Names []string
		Text  string
	}
	if w := ask(project, "&all=1"); json.Unmarshal(w.Body.Bytes(), &v) != nil || len(v.Names) != 1 || !strings.Contains(v.Text, "Instructions from: CLAUDE.md\nUse tabs.\n\n# Showing files") {
		t.Errorf("got %d %s", w.Code, w.Body)
	}
	if w := ask(project, ""); json.Unmarshal(w.Body.Bytes(), &v) != nil || len(v.Names) != 0 || v.Text != "" {
		t.Errorf("opencode reads it itself: %s", w.Body)
	}
	if w := ask(t.TempDir(), ""); w.Code != http.StatusBadRequest {
		t.Errorf("a folder that isn't a project: %d", w.Code)
	}
}
