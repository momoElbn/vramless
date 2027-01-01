package app

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// The GitHub screens run the person's own gh, signed in as them: the app holds
// no token of its own.

type ghRepo struct {
	Folder string `json:"folder"`
	Repo   string `json:"repo"` // owner/name
	Branch string `json:"branch"`
	merge  string // the repository's merge method for this person
}

type ghPull struct {
	Repo      string    `json:"repo"`
	Folder    string    `json:"folder"`
	Number    int       `json:"n"`
	Title     string    `json:"title"`
	Body      string    `json:"body"`
	URL       string    `json:"url"`
	State     string    `json:"state"` // open, merged, closed
	Draft     bool      `json:"draft"`
	Branch    string    `json:"branch"`
	Into      string    `json:"into"`
	Add       int       `json:"add"`
	Del       int       `json:"del"`
	Updated   time.Time `json:"updated"`
	Review    string    `json:"review"`
	Mergeable bool      `json:"mergeable"`
	Checks    []ghCheck `json:"checks"`
}

type ghCheck struct {
	Name  string `json:"name"`
	State string `json:"state"` // pass, fail, pending
}

type ghIssue struct {
	Repo    string    `json:"repo"`
	Folder  string    `json:"folder"`
	Number  int       `json:"n"`
	Title   string    `json:"title"`
	Body    string    `json:"body"`
	URL     string    `json:"url"`
	Labels  []string  `json:"labels"`
	Updated time.Time `json:"updated"`
}

type ghView struct {
	Repos   []ghRepo  `json:"repos"`
	Pulls   []ghPull  `json:"prs"`
	Issues  []ghIssue `json:"issues"`
	Problem string    `json:"problem,omitempty"` // why GitHub can't be read
	SignIn  bool      `json:"sign_in,omitempty"` // because the person isn't signed in
}

const ghCacheTTL = time.Minute

type ghCache struct {
	mu   sync.Mutex
	view ghView
	at   time.Time
	key  string // the projects it was read for

	last    atomic.Pointer[readPulls] // what was read last, for who can't wait for a read
	looking sync.Mutex
}

// readPulls are the pull requests as they were read at one time.
type readPulls struct {
	pulls []ghPull
	at    time.Time
}

// ghPullJSON and ghIssueJSON are what gh prints.
type ghPullJSON struct {
	Number, Additions, Deletions     int
	Title, Body, URL, State          string
	HeadRefName, BaseRefName         string
	ReviewDecision, MergeStateStatus string
	IsDraft                          bool
	UpdatedAt                        time.Time
	StatusCheckRollup                []ghRollup
}

// ghRollup is a check run (name, status, conclusion) or a commit status
// (context, state).
type ghRollup struct {
	Name, Context, Status, Conclusion, State string
	WorkflowName, DetailsURL, TargetURL      string
	StartedAt                                time.Time
}

func (c ghRollup) check() ghCheck {
	out := ghCheck{Name: c.Name, State: "pending"}
	if out.Name == "" {
		out.Name = c.Context
	}
	result := c.Conclusion
	if c.State != "" {
		result = c.State
	}
	switch result {
	case "SUCCESS", "NEUTRAL", "SKIPPED":
		out.State = "pass"
	case "FAILURE", "ERROR", "TIMED_OUT", "CANCELLED", "ACTION_REQUIRED", "STARTUP_FAILURE":
		out.State = "fail"
	}
	return out
}

func (p ghPullJSON) pull(r ghRepo) ghPull {
	out := ghPull{Repo: r.Repo, Folder: r.Folder, Number: p.Number, Title: p.Title, Body: p.Body, URL: p.URL, State: strings.ToLower(p.State), Draft: p.IsDraft,
		Branch: p.HeadRefName, Into: p.BaseRefName, Add: p.Additions, Del: p.Deletions, Updated: p.UpdatedAt, Checks: []ghCheck{}}
	for _, c := range p.StatusCheckRollup {
		if k := c.check(); !slices.Contains(out.Checks, k) {
			out.Checks = append(out.Checks, k)
		}
	}
	switch {
	case out.State != "open":
	case p.IsDraft:
		out.Review = "Draft"
	case p.ReviewDecision == "APPROVED":
		out.Review = "Approved"
	case p.ReviewDecision == "CHANGES_REQUESTED":
		out.Review = "Changes requested"
	case p.ReviewDecision == "REVIEW_REQUIRED":
		out.Review = "Waiting for review"
	case p.MergeStateStatus == "DIRTY":
		out.Review = "Conflicts with " + p.BaseRefName
	}
	out.Mergeable = out.State == "open" && !p.IsDraft && (p.MergeStateStatus == "CLEAN" || p.MergeStateStatus == "HAS_HOOKS" || p.MergeStateStatus == "UNSTABLE")
	return out
}

func (s *server) gh(ctx context.Context, dir string, v any, args ...string) error {
	out, err := s.run(ctx, dir, "gh", args...)
	if err != nil {
		return err
	}
	if v == nil {
		return nil
	}
	if err := json.Unmarshal([]byte(out), v); err != nil {
		return fmt.Errorf("read gh's answer: %w", err)
	}
	return nil
}

func (s *server) ghRepo(ctx context.Context, folder string) (ghRepo, error) {
	var v struct {
		NameWithOwner            string
		DefaultBranchRef         struct{ Name string }
		ViewerDefaultMergeMethod string
	}
	if err := s.gh(ctx, folder, &v, "repo", "view", "--json", "nameWithOwner,defaultBranchRef,viewerDefaultMergeMethod"); err != nil {
		return ghRepo{}, err
	}
	return ghRepo{Folder: folder, Repo: v.NameWithOwner, Branch: v.DefaultBranchRef.Name, merge: strings.ToLower(v.ViewerDefaultMergeMethod)}, nil
}

const (
	ghPullFields  = "number,title,body,url,state,isDraft,headRefName,baseRefName,additions,deletions,updatedAt,reviewDecision,mergeStateStatus,statusCheckRollup"
	ghIssueFields = "number,title,body,url,labels,updatedAt"
)

// readGitHub reads the pull requests and issues of every project that has a
// GitHub repository. A project without one is left out, not an error.
func (s *server) readGitHub(ctx context.Context, folders []string) ghView {
	view := ghView{Repos: []ghRepo{}, Pulls: []ghPull{}, Issues: []ghIssue{}}
	if err := s.gh(ctx, "", nil, "auth", "status"); err != nil {
		view.Problem, view.SignIn = "You aren't signed in to GitHub.", true
		return view
	}
	var mu sync.Mutex
	var wg sync.WaitGroup
	slots := make(chan struct{}, 4)
	for _, folder := range folders {
		wg.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			if _, err := s.git(ctx, folder, "remote", "get-url", "origin"); err != nil {
				return // not on GitHub
			}
			repo, err := s.ghRepo(ctx, folder)
			if err != nil {
				return // another host, or a repository this person can't read
			}
			mu.Lock()
			twice := slices.ContainsFunc(view.Repos, func(r ghRepo) bool { return r.Repo == repo.Repo })
			if !twice {
				view.Repos = append(view.Repos, repo)
			}
			mu.Unlock()
			if twice {
				return
			}
			var pulls []ghPullJSON
			var issues []struct {
				Number           int
				Title, Body, URL string
				Labels           []struct{ Name string }
				UpdatedAt        time.Time
			}
			pullErr := s.gh(ctx, folder, &pulls, "pr", "list", "--state", "all", "--limit", "40", "--json", ghPullFields)
			issueErr := s.gh(ctx, folder, &issues, "issue", "list", "--limit", "40", "--json", ghIssueFields)
			mu.Lock()
			defer mu.Unlock()
			for _, p := range pulls {
				view.Pulls = append(view.Pulls, p.pull(repo))
			}
			for _, i := range issues {
				labels := []string{}
				for _, l := range i.Labels {
					labels = append(labels, l.Name)
				}
				view.Issues = append(view.Issues, ghIssue{Repo: repo.Repo, Folder: folder, Number: i.Number, Title: i.Title, Body: i.Body, URL: i.URL, Labels: labels, Updated: i.UpdatedAt})
			}
			// Issues can be turned off in a repository: that is no problem to show.
			if pullErr != nil && issueErr != nil {
				view.Problem = repo.Repo + ": " + pullErr.Error()
			}
		})
	}
	wg.Wait()
	slices.SortFunc(view.Pulls, func(a, b ghPull) int { return b.Updated.Compare(a.Updated) })
	slices.SortFunc(view.Issues, func(a, b ghIssue) int { return b.Updated.Compare(a.Updated) })
	return view
}

func (s *server) githubHandler(w http.ResponseWriter, r *http.Request) {
	v, err := s.gitHubNow(r.Context(), r.URL.Query().Has("fresh"))
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

// gitHubNow is what GitHub has of the person's projects, not older than a minute.
func (s *server) gitHubNow(ctx context.Context, fresh bool) (ghView, error) {
	p, err := s.prefs.load()
	if err != nil {
		return ghView{}, err
	}
	key := strings.Join(p.Projects, "\n")
	s.github.mu.Lock() // one read at a time: the others wait for its answer
	defer s.github.mu.Unlock()
	if s.github.key != key || time.Since(s.github.at) > ghCacheTTL || fresh {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 45*time.Second)
		defer cancel()
		s.github.view, s.github.key = s.readGitHub(ctx, p.Projects), key
		s.github.at = time.Now()
		s.github.last.Store(&readPulls{s.github.view.Pulls, s.github.at})
	}
	return s.github.view, nil
}

// maxPulls is how many pull requests "#" offers, the newest first.
const maxPulls = "500"

// pullsHandler lists the pull requests of one project, open or not, for "#" in
// a message: without what the GitHub screens show of the latest ones.
func (s *server) pullsHandler(w http.ResponseWriter, r *http.Request) {
	dir := r.URL.Query().Get("dir")
	if !s.folderOK(w, dir) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
	defer cancel()
	var pulls []ghPullJSON
	if err := s.gh(ctx, filepath.Clean(dir), &pulls, "pr", "list", "--state", "all", "--limit", maxPulls, "--json", "number,title,url,state,isDraft,headRefName,baseRefName"); err != nil {
		writeError(w, http.StatusConflict, err)
		return
	}
	type pull struct {
		Number int    `json:"n"`
		Title  string `json:"title"`
		URL    string `json:"url"`
		State  string `json:"state"`
		Draft  bool   `json:"draft"`
		Branch string `json:"branch"`
		Into   string `json:"into"`
	}
	out := make([]pull, 0, len(pulls))
	for _, p := range pulls {
		out = append(out, pull{p.Number, p.Title, p.URL, strings.ToLower(p.State), p.IsDraft, p.HeadRefName, p.BaseRefName})
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *server) dropGitHub() {
	s.github.mu.Lock()
	s.github.at = time.Time{}
	s.github.mu.Unlock()
}

// secretFile matches the names of files that hold secrets.
var secretFile = regexp.MustCompile(`(?i)^(\.env(\..+)?|.*\.(pem|key|pfx|p12)|id_(rsa|ed25519|ecdsa)|credentials(\.json)?|\.npmrc|\.netrc)$`)
var exampleFile = regexp.MustCompile(`(?i)\.(example|sample|template|dist)$`)

// createPull commits what the task changed, pushes its branch and opens the
// pull request. The person pressed the button that says so.
func (s *server) createPull(ctx context.Context, folder, title, body string) (number int, url string, err error) {
	title = strings.TrimSpace(title)
	if title == "" {
		return 0, "", errors.New("the pull request needs a title")
	}
	repo, err := s.ghRepo(ctx, folder)
	if err != nil {
		return 0, "", err
	}
	branch, err := s.git(ctx, folder, "symbolic-ref", "--quiet", "--short", "HEAD")
	if err != nil && !s.isCopy(folder) {
		return 0, "", errors.New("the folder isn't on a branch")
	}
	fresh, err := s.git(ctx, folder, "ls-files", "--others", "--exclude-standard", "-z")
	if err != nil {
		return 0, "", err
	}
	for name := range strings.SplitSeq(fresh, "\x00") {
		if base := path.Base(name); secretFile.MatchString(base) && !exampleFile.MatchString(base) {
			return 0, "", fmt.Errorf("%s may hold a secret, so nothing was sent: add it to .gitignore, or commit it yourself", name)
		}
	}
	if branch == "" || branch == repo.Branch {
		if branch, err = s.newBranch(ctx, folder, title); err != nil {
			return 0, "", err
		}
	}
	dirty, err := s.git(ctx, folder, "status", "--porcelain")
	if err != nil {
		return 0, "", err
	}
	if dirty != "" {
		if _, err := s.git(ctx, folder, "add", "-A"); err != nil {
			return 0, "", err
		}
		if _, err := s.git(ctx, folder, append(s.author(ctx, folder), "commit", "-m", title)...); err != nil {
			return 0, "", err
		}
	}
	// gh's sign-in is asked last, after the person's own credential helpers.
	if _, err := s.git(ctx, folder, "-c", "credential.https://github.com.helper=!gh auth git-credential", "push", "-u", "origin", branch); err != nil {
		return 0, "", fmt.Errorf("push %s: %w", branch, err)
	}
	out, err := s.run(ctx, folder, "gh", "pr", "create", "--title", title, "--body", body, "--head", branch, "--base", repo.Branch)
	if err != nil {
		return 0, "", err
	}
	url = lastLine(out)
	number, err = strconv.Atoi(path.Base(url))
	if err != nil {
		return 0, "", fmt.Errorf("gh didn't say which pull request it opened: %q", url)
	}
	return number, url, nil
}

// author is who commits when git doesn't know the person yet: their GitHub
// name, with the address GitHub gives to keep the real one private.
func (s *server) author(ctx context.Context, folder string) []string {
	if out, err := s.git(ctx, folder, "config", "user.email"); err == nil && out != "" {
		return nil
	}
	var me struct {
		ID          int64
		Login, Name string
	}
	if err := s.gh(ctx, "", &me, "api", "user"); err != nil || me.Login == "" {
		return nil // git's own error says what is missing
	}
	return []string{"-c", "user.name=" + cmp.Or(me.Name, me.Login), "-c", fmt.Sprintf("user.email=%d+%s@users.noreply.github.com", me.ID, me.Login)}
}

func (s *server) pullHandler(w http.ResponseWriter, r *http.Request) {
	var in struct{ Folder, Title, Body string }
	if !readJSON(w, r, &in) || !s.folderOK(w, in.Folder) {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 2*time.Minute)
	defer cancel()
	n, url, err := s.createPull(ctx, filepath.Clean(in.Folder), in.Title, in.Body)
	s.dropGitHub()
	if err != nil {
		writeError(w, http.StatusConflict, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"n": n, "url": url})
}

// mergeHandler merges a pull request the way the repository does by default.
func (s *server) mergeHandler(w http.ResponseWriter, r *http.Request) {
	s.onPull(w, r, func(repo ghRepo) []string { return []string{"merge", mergeFlag(repo)} })
}

func mergeFlag(repo ghRepo) string {
	if repo.merge == "squash" || repo.merge == "rebase" {
		return "--" + repo.merge
	}
	return "--merge"
}

// readyHandler says that a draft is ready for review.
func (s *server) readyHandler(w http.ResponseWriter, r *http.Request) {
	s.onPull(w, r, func(ghRepo) []string { return []string{"ready"} })
}

// onPull runs one command of `gh pr` on {"folder", "n"}.
func (s *server) onPull(w http.ResponseWriter, r *http.Request, command func(ghRepo) []string) {
	var in struct {
		Folder string
		N      int
	}
	if !readJSON(w, r, &in) || !s.folderOK(w, in.Folder) {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), time.Minute)
	defer cancel()
	repo, err := s.ghRepo(ctx, filepath.Clean(in.Folder))
	if err == nil {
		args := append([]string{"pr"}, command(repo)...)
		err = s.gh(ctx, repo.Folder, nil, append(args, strconv.Itoa(in.N), "--repo", repo.Repo)...)
	}
	s.dropGitHub()
	if err != nil {
		writeError(w, http.StatusConflict, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
