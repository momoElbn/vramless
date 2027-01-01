package app

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/momoElbn/vramless/internal/remote"
)

// others is what the window's own server says of a computer it doesn't show.
type others struct {
	State string
	overview
}

func (c *computer) projects(t *testing.T, folders ...string) {
	t.Helper()
	if err := c.s.prefs.set(Prefs{Projects: folders, Access: accessAsk, Effort: defaultEffort}); err != nil {
		t.Fatal(err)
	}
}

// aCopy makes a task's folder as git leaves it, on a branch or on none.
func aCopy(t *testing.T, s *server, project, name, head string) string {
	t.Helper()
	dir, git := filepath.Join(s.copiesOf(project), name), filepath.Join(t.TempDir(), "worktrees", name)
	for _, d := range []string{dir, git} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for file, text := range map[string]string{filepath.Join(dir, ".git"): "gitdir: " + git + "\n", filepath.Join(git, "HEAD"): head + "\n"} {
		if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestTheTasksOfAnotherComputer(t *testing.T) {
	shop := t.TempDir()
	var sessions []map[string]any
	desktop := newComputer(t, func(w http.ResponseWriter, r *http.Request) {
		var data any
		switch r.URL.Path {
		case "/api/session":
			if q := r.URL.Query(); q.Get("archived") != "false" || q.Get("parentID") != "null" {
				t.Errorf("the settled tasks and the subagents aren't wanted: %s", r.URL.RawQuery)
			}
			data = sessions
		case "/api/session/active":
			data = map[string]any{"ses_works": map[string]string{}, "ses_child": map[string]string{}, "ses_question": map[string]string{}}
		case "/api/session/ses_child":
			data = map[string]string{"id": "ses_child", "parentID": "ses_asks"}
		case "/api/permission/request":
			if r.URL.Query().Get("location[directory]") == shop {
				data = []map[string]string{{"id": "per_1", "sessionID": "ses_child"}}
			}
		case "/api/form": // a question
			if r.URL.Query().Get("location[directory]") == shop {
				data = []map[string]string{{"id": "frm_1", "sessionID": "ses_question"}}
			}
		default:
			t.Errorf("opencode was asked for %s", r.URL.Path)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
	})
	laptop := newComputer(t, func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, `{"data":[]}`) })
	task := func(id, dir string, updated int, own map[string]any) {
		sessions = append(sessions, map[string]any{"id": id, "title": "Title of " + id, "location": map[string]string{"directory": dir}, "time": map[string]int{"updated": updated},
			"model": map[string]string{"providerID": "p", "id": "m", "variant": "high"}, "metadata": map[string]any{"vramless": own}})
	}
	task("ses_works", shop, 5, nil)
	task("ses_asks", shop, 4, nil)
	task("ses_question", shop, 1, nil)
	task("ses_idle", aCopy(t, desktop.s, shop, "idle", "0123456789abcdef"), 3, nil)
	task("ses_merged", aCopy(t, desktop.s, shop, "merged", "ref: refs/heads/fix/total"), 9, nil)
	task("ses_again", aCopy(t, desktop.s, shop, "again", "ref: refs/heads/fix/total"), 2, map[string]any{"active": true})
	task("ses_number", shop, 9, map[string]any{"pr": 7})
	task("ses_elsewhere", t.TempDir(), 9, nil)
	desktop.projects(t, shop)
	desktop.s.github.last.Store(&readPulls{at: time.Now(), pulls: []ghPull{{Folder: shop, Number: 6, Branch: "fix/total", State: "merged"}, {Folder: shop, Number: 7, State: "merged"}}})
	mine := t.TempDir()
	laptop.projects(t, mine)
	id := pairUp(t, desktop, laptop)
	laptop.ask(t, http.MethodPost, "/api/app/hosts/use", `{"id":""}`, nil)

	var v others
	laptop.ask(t, http.MethodGet, othersPath+"?id="+id, "", &v)
	if v.State != remote.Connected || v.Home == "" || len(v.Projects) != 1 || v.Projects[0] != shop {
		t.Fatalf("the desktop has %+v", v)
	}
	want := []glimpse{{ID: "ses_works", State: "running", Updated: 5}, {ID: "ses_asks", State: "needs-you", Updated: 4}, {ID: "ses_idle", State: "idle", Updated: 3}, {ID: "ses_again", State: "idle", Updated: 2}, {ID: "ses_question", State: "needs-you", Updated: 1}}
	if len(v.Tasks) != len(want) {
		t.Fatalf("its tasks are %+v", v.Tasks)
	}
	for i, g := range v.Tasks {
		if g.Model == nil || *g.Model != (ModelRef{"p", "m"}) || g.Project != shop || g.Title != "Title of "+g.ID {
			t.Errorf("a task is %+v", g)
		}
		if g.ID != want[i].ID || g.State != want[i].State || g.Updated != want[i].Updated {
			t.Errorf("task %d is %s, %s; want %s, %s", i, g.ID, g.State, want[i].ID, want[i].State)
		}
	}

	// The window shows the desktop: this computer's own are asked for here, not there.
	laptop.ask(t, http.MethodPost, "/api/app/hosts/use", fmt.Sprintf(`{"id":%q}`, id), nil)
	v = others{}
	laptop.ask(t, http.MethodGet, othersPath, "", &v)
	if len(v.Projects) != 1 || v.Projects[0] != mine {
		t.Errorf("this computer has %+v", v)
	}
	// Removed there, and then here.
	st, err := desktop.s.host.State()
	if err != nil || len(st.Paired) != 1 {
		t.Fatalf("%+v %v", st, err)
	}
	desktop.ask(t, http.MethodPut, "/api/app/host", fmt.Sprintf(`{"remove":%q}`, st.Paired[0].ID), nil)
	soon(t, "the desktop refuses", func() bool {
		v = others{}
		laptop.ask(t, http.MethodGet, othersPath+"?id="+id, "", &v)
		return v.State == remote.Unpaired && len(v.Tasks) == 0
	})
	laptop.ask(t, http.MethodDelete, "/api/app/hosts", fmt.Sprintf(`{"id":%q}`, id), nil)
	laptop.ask(t, http.MethodGet, othersPath+"?id="+id, "", &v)
	if v.State != remote.Unpaired {
		t.Errorf("a computer that isn't paired is %s", v.State)
	}
}

// Without opencode there are still the projects.
func TestTheOverviewWithoutOpencode(t *testing.T) {
	c := newComputer(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusInternalServerError) })
	dir := t.TempDir()
	c.projects(t, dir)
	var v overview
	c.ask(t, http.MethodGet, overviewPath, "", &v)
	if len(v.Projects) != 1 || v.Projects[0] != dir || v.Tasks == nil || len(v.Tasks) != 0 {
		t.Errorf("%+v", v)
	}
}
