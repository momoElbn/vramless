package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/momoElbn/vramless/internal/remote"
)

// ---- the sidebar shows the projects and tasks of every paired computer (D85).
// Each says what it has in one answer, and the window asks its own server for
// those of the computers it doesn't show.

const (
	overviewPath = "/api/app/overview"
	othersPath   = "/api/app/others"
	mostTasks    = 200             // of one computer, the latest
	pullsAge     = 5 * time.Minute // how old the pull requests may be that settle a task here
)

// overview is what one computer has: its projects, and the tasks in them that
// aren't settled.
type overview struct {
	Home     string    `json:"home"` // the person's folder there, which the paths leave out
	Projects []string  `json:"projects"`
	Tasks    []glimpse `json:"tasks"` // the latest first
}

// glimpse is a task as another computer's sidebar shows it.
type glimpse struct {
	ID      string    `json:"id"`
	Title   string    `json:"title"`
	Project string    `json:"project"`
	State   string    `json:"state"` // idle, running or needs-you
	Updated int64     `json:"updated"`
	Model   *ModelRef `json:"model,omitempty"`
}

// ocTask is what the overview reads of an opencode session, or of Antigravity's.
type ocTask struct {
	ID       string    `json:"id"`
	ParentID string    `json:"parentID"`
	Title    string    `json:"title"`
	Model    *ModelRef `json:"model"`
	Location struct {
		Directory string `json:"directory"`
	} `json:"location"`
	Time struct {
		Updated  int64 `json:"updated"`
		Archived int64 `json:"archived"`
	} `json:"time"`
	Agent    string `json:"agent"`
	Metadata struct {
		Vramless struct {
			PR     int    `json:"pr"`
			Branch string `json:"branch"`
			Active bool   `json:"active"` // the person took it up again
		} `json:"vramless"`
	} `json:"metadata"`
}

var errNotThere = errors.New("opencode doesn't have it")

// askOpencode reads one of opencode's lists.
func (s *server) askOpencode(ctx context.Context, path string, query url.Values, out any) error {
	to := s.proxy.target.Load()
	at := url.URL{Scheme: to.base.Scheme, Host: to.base.Host, Path: "/api/" + path, RawQuery: query.Encode()}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, at.String(), nil)
	if err != nil {
		return fmt.Errorf("app: %w", err)
	}
	req.SetBasicAuth("opencode", to.password)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("ask opencode: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return fmt.Errorf("ask opencode for its %s: %s: %w", path, resp.Status, errNotThere)
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("ask opencode for its %s: %s", path, resp.Status)
	}
	v := struct {
		Data any `json:"data"`
	}{out}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 32<<20)).Decode(&v); err != nil {
		return fmt.Errorf("read opencode's %s: %w", path, err)
	}
	return nil
}

func (s *server) overviewHandler(w http.ResponseWriter, r *http.Request) {
	v, err := s.overview(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

// overview reads what this computer has. While opencode starts, or is missing,
// there are only the projects and Antigravity's tasks.
func (s *server) overview(ctx context.Context) (overview, error) {
	p, err := s.prefs.load()
	if err != nil {
		return overview{}, err
	}
	v := overview{Home: homeDir(), Projects: slices.Clone(p.Projects), Tasks: []glimpse{}}
	if v.Projects == nil {
		v.Projects = []string{}
	}
	if len(v.Projects) == 0 {
		return v, nil
	}
	var all []ocTask
	running := map[string]json.RawMessage{}
	latest := url.Values{"parentID": {"null"}, "archived": {"false"}, "order": {"desc"}, "limit": {fmt.Sprint(mostTasks)}}
	if err := errors.Join(s.askOpencode(ctx, "session", latest, &all), s.askOpencode(ctx, "session/active", nil, &running)); err != nil {
		s.log.Debug("the overview is without opencode's tasks", slog.String("error", err.Error()))
	}
	for _, t := range s.agy.List(false) {
		var one ocTask
		if data, err := json.Marshal(t); err == nil && json.Unmarshal(data, &one) == nil {
			all = append(all, one)
		}
	}
	tasks := map[string]*ocTask{}
	for i := range all {
		tasks[all[i].ID] = &all[i]
	}
	// A subagent works, and asks, for the task on top.
	top := func(id string) *ocTask {
		for range 8 {
			if t := tasks[id]; t != nil {
				return t
			}
			var up ocTask
			if !ocID.MatchString(id) || s.askOpencode(ctx, "session/"+id, nil, &up) != nil || up.ParentID == "" {
				return nil
			}
			id = up.ParentID
		}
		return nil
	}
	state := map[string]string{}
	folders := map[string]bool{} // where a task works: only those can ask
	for id := range running {
		if t := top(id); t != nil {
			state[t.ID] = "running"
			folders[t.Location.Directory] = true
		}
	}
	for _, id := range s.agy.Active() {
		state[id] = "running"
	}
	type ask struct {
		SessionID string `json:"sessionID"`
	}
	var asks []ask
	for dir := range folders {
		var here []ask
		for _, list := range []string{"permission/request", "form"} {
			here = nil
			if s.askOpencode(ctx, list, url.Values{"location[directory]": {dir}}, &here) == nil {
				asks = append(asks, here...)
			}
		}
	}
	for _, a := range s.agy.Asks() {
		asks = append(asks, ask{a.SessionID})
	}
	for _, a := range asks {
		if t := top(a.SessionID); t != nil {
			state[t.ID] = "needs-you"
		}
	}
	for _, t := range tasks {
		project := s.projectOf(v.Projects, t.Location.Directory)
		if project == "" || state[t.ID] == "" && s.merged(t, project) {
			continue
		}
		one := glimpse{ID: t.ID, Title: t.Title, Project: project, State: state[t.ID], Updated: t.Time.Updated, Model: t.Model}
		if one.State == "" {
			one.State = "idle"
		}
		v.Tasks = append(v.Tasks, one)
	}
	slices.SortFunc(v.Tasks, func(a, b glimpse) int {
		if a.Updated != b.Updated {
			return int(b.Updated - a.Updated)
		}
		return strings.Compare(a.ID, b.ID)
	})
	return v, nil
}

// projectOf is the project a task's folder belongs to: the folder itself, or the
// one it is a copy of.
func (s *server) projectOf(projects []string, dir string) string {
	if dir == "" {
		return ""
	}
	dir = filepath.Clean(dir)
	for _, p := range projects {
		if sameFolder(filepath.Clean(p), dir) {
			return p
		}
	}
	for _, p := range projects {
		if rel, err := filepath.Rel(s.copiesOf(p), dir); err == nil && rel != "." && filepath.IsLocal(rel) {
			return p
		}
	}
	return ""
}

// merged reports whether a task is settled because its pull request is merged, as
// the sidebar of its own computer has it.
func (s *server) merged(t *ocTask, project string) bool {
	own := t.Metadata.Vramless
	if own.Active {
		return false
	}
	branch := ""
	if !sameFolder(filepath.Clean(project), filepath.Clean(t.Location.Directory)) {
		if branch = branchIn(t.Location.Directory); branch == "" {
			branch = own.Branch
		}
	}
	if own.PR == 0 && branch == "" {
		return false
	}
	for _, p := range s.knownPulls() {
		if sameFolder(filepath.Clean(p.Folder), filepath.Clean(project)) && (p.Number == own.PR || branch != "" && p.Branch == branch) {
			return p.State == "merged"
		}
	}
	return false
}

// branchIn reads a copy's branch from git's own files: the overview is asked for
// every few seconds, and a git for each task would be heard.
func branchIn(dir string) string {
	link, err := os.ReadFile(filepath.Join(dir, ".git"))
	if err != nil {
		return ""
	}
	at, ok := strings.CutPrefix(strings.TrimSpace(string(link)), "gitdir: ")
	if !ok {
		return ""
	}
	if !filepath.IsAbs(at) {
		at = filepath.Join(dir, at)
	}
	head, err := os.ReadFile(filepath.Join(at, "HEAD")) //nolint:gosec // G304: where git keeps it
	if err != nil {
		return ""
	}
	branch, _ := strings.CutPrefix(strings.TrimSpace(string(head)), "ref: refs/heads/")
	if strings.HasPrefix(string(head), "ref: refs/heads/") {
		return branch
	}
	return ""
}

// knownPulls are the pull requests read last. When that is long ago they are read
// again, for the next time.
func (s *server) knownPulls() []ghPull {
	last := s.github.last.Load()
	if (last == nil || time.Since(last.at) > pullsAge) && s.github.looking.TryLock() {
		go func() {
			defer s.github.looking.Unlock()
			if _, err := s.gitHubNow(s.life, false); err != nil {
				s.log.Debug("the pull requests for the overview", slog.String("error", err.Error()))
			}
		}()
	}
	if last == nil {
		return nil
	}
	return last.pulls
}

// othersHandler says what a computer has that the window doesn't show: a paired
// one's, by its ?id, or this one's own without it.
func (s *server) othersHandler(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("id")
	if id == "" {
		s.overviewHandler(w, r)
		return
	}
	if s.guest == nil {
		writeError(w, http.StatusNotImplemented, errors.New("this app can't use another computer"))
		return
	}
	v, why, err := s.overviewOn(r.Context(), id)
	if err != nil {
		s.log.Debug("the overview of another computer", slog.String("error", err.Error()))
		writeJSON(w, http.StatusOK, map[string]string{"state": why})
		return
	}
	writeJSON(w, http.StatusOK, struct {
		State string `json:"state"`
		overview
	}{remote.Connected, v})
}

// older is the state of a computer whose Vramless has no overview yet.
const older = "older"

// overviewOn asks a paired computer. why is the state that an error means.
func (s *server) overviewOn(ctx context.Context, id string) (v overview, why string, err error) {
	ctx, cancel := context.WithTimeout(ctx, lookThere)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://vramless"+overviewPath, nil)
	if err != nil {
		return v, remote.Connecting, fmt.Errorf("app: %w", err)
	}
	resp, err := s.guest.Borrow(id).RoundTrip(req)
	if errors.Is(err, remote.ErrNotPaired) {
		return v, remote.Unpaired, err
	}
	if err != nil {
		return v, remote.Connecting, fmt.Errorf("ask another computer what it has: %w", err)
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusForbidden:
		return v, remote.Unpaired, errors.New("the other computer doesn't let this one in")
	case http.StatusNotFound:
		return v, older, errors.New("the other computer's Vramless is older")
	default:
		return v, remote.Connecting, fmt.Errorf("the other computer answered %s", resp.Status)
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&v); err != nil {
		return v, remote.Connecting, fmt.Errorf("read what another computer has: %w", err)
	}
	return v, "", nil
}
