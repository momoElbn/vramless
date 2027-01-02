package app

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"
)

// project is a repository with one commit on main and a bare origin beside it.
func project(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git isn't installed")
	}
	root := t.TempDir()
	dir := filepath.Join(root, "shop")
	for _, d := range []string{dir, filepath.Join(root, "origin.git")} {
		if err := os.MkdirAll(d, 0o755); err != nil { //nolint:gosec // G301: a test's folder
			t.Fatal(err)
		}
	}
	gitIn(t, filepath.Join(root, "origin.git"), "init", "-q", "--bare", "-b", "main")
	gitIn(t, dir, "init", "-q", "-b", "main")
	for _, kv := range [][2]string{{"user.name", "Test"}, {"user.email", "test@example.com"}, {"commit.gpgsign", "false"}, {"core.autocrlf", "false"}} {
		gitIn(t, dir, "config", kv[0], kv[1])
	}
	write(t, dir, "a.txt", "one\n")
	gitIn(t, dir, "add", "-A")
	gitIn(t, dir, "commit", "-q", "-m", "first")
	gitIn(t, dir, "remote", "add", "origin", filepath.Join(root, "origin.git"))
	gitIn(t, dir, "push", "-q", "-u", "origin", "main")
	return dir
}

func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := runProgram(t.Context(), dir, "git", args...)
	if err != nil {
		t.Fatalf("git %v: %v", args, err)
	}
	return strings.TrimSpace(out)
}

func write(t *testing.T, dir, name, text string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

// fakeGH answers gh from a map of its first two words, and runs the real git.
type fakeGH struct {
	mu      sync.Mutex
	answers map[string]string
	calls   [][]string
	sent    string // the last file that gh was given
}

func (f *fakeGH) run(ctx context.Context, dir, name string, args ...string) (string, error) {
	if name != "gh" {
		return runProgram(ctx, dir, name, args...)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, args)
	if i := slices.Index(args, "--input"); i >= 0 {
		data, err := os.ReadFile(args[i+1]) //nolint:gosec // G703: the file the server just wrote
		if err != nil {
			return "", err
		}
		f.sent = string(data)
	}
	what := args[0] + " " + args[1]
	if path, _, since := strings.Cut(what, "&since="); since { // the time differs
		what = "api lines"
		if strings.Contains(path, "/issues/") {
			what = "api comments"
		}
	}
	if out, ok := f.answers[what]; ok {
		return out, nil
	}
	return "", errors.New("gh: no answer for " + strings.Join(args, " "))
}

func newGitServer(t *testing.T, folders ...string) (*server, *fakeGH) {
	t.Helper()
	f := &fakeGH{answers: map[string]string{
		"auth status": "",
		"repo view":   `{"nameWithOwner":"acme/shop","defaultBranchRef":{"name":"main"},"viewerDefaultMergeMethod":"SQUASH"}`,
		"pr list": `[{"number":58,"title":"Retry","state":"OPEN","headRefName":"task/retry","baseRefName":"main","additions":3,"deletions":1,"reviewDecision":"REVIEW_REQUIRED","mergeStateStatus":"BLOCKED","updatedAt":"2026-12-28T10:00:00Z",
			"statusCheckRollup":[{"name":"Tests","status":"COMPLETED","conclusion":"SUCCESS"},{"context":"lint","state":"FAILURE"},{"name":"Build","status":"IN_PROGRESS","conclusion":""}]},
			{"number":31,"title":"Cache","state":"MERGED","headRefName":"task/cache","updatedAt":"2026-12-29T10:00:00Z"}]`,
		"issue list": `[{"number":42,"title":"Wrong total","body":"It is wrong.","labels":[{"name":"bug"}],"updatedAt":"2026-12-28T10:00:00Z"}]`,
		"pr create":  "https://github.com/acme/shop/pull/59\n",
		"pr merge":   "",
		"pr ready":   "",
	}}
	s := newServer(serverConfig{HostPort: testHostPort, Key: "k", Session: "s", OcURL: "http://127.0.0.1:1", PrefsDir: t.TempDir(), GPU: noopGPU{}, UI: fstest.MapFS{}, Run: f.run})
	if err := s.prefs.set(Prefs{Projects: folders, Access: accessCommands}); err != nil {
		t.Fatal(err)
	}
	return s, f
}

func ask(t *testing.T, s *server, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequestWithContext(t.Context(), method, "http://"+testHostPort+path, strings.NewReader(body))
	r.AddCookie(&http.Cookie{Name: s.cookieName, Value: "s"}) //nolint:gosec // G124: a cookie of a request
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	return w
}

func body(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestACopyHasItsOwnCount(t *testing.T) {
	t.Parallel()
	dir := project(t)
	s, _ := newGitServer(t, dir)
	var made [2]taskCopy
	for i := range made {
		w := ask(t, s, http.MethodPost, "/api/app/copy", body(t, map[string]string{"folder": dir, "name": "Fix the cart total, please: it's wrong"}))
		if w.Code != http.StatusOK {
			t.Fatalf("%d %s", w.Code, w.Body)
		}
		decodeJSON(t, w.Body.String(), &made[i])
	}
	if filepath.Base(made[0].Directory) != "fix-the-cart-total-please" || made[1].Directory != made[0].Directory+"-2" {
		t.Errorf("copies %q and %q", made[0].Directory, made[1].Directory)
	}
	write(t, made[0].Directory, "a.txt", "one\ntwo\n")
	write(t, made[0].Directory, "b.txt", "new\nfile")
	gitIn(t, made[0].Directory, "add", "a.txt")
	gitIn(t, made[0].Directory, "commit", "-q", "-m", "two")
	w := ask(t, s, http.MethodGet, "/api/app/git?dir="+url.QueryEscape(dir)+"&dir="+url.QueryEscape(made[0].Directory)+"&dir="+url.QueryEscape(t.TempDir()), "")
	var got map[string]folderGit
	decodeJSON(t, w.Body.String(), &got)
	if want := (folderGit{Detached: true, Default: "main", Copy: true, Add: 3}); got[made[0].Directory] != want {
		t.Errorf("the copy: %+v, want %+v", got[made[0].Directory], want)
	}
	if want := (folderGit{Branch: "main", Default: "main", Copies: filepath.Dir(made[0].Directory)}); got[dir] != want {
		t.Errorf("the project was changed: %+v", got[dir])
	}
	if len(got) != 2 {
		t.Errorf("a folder that isn't a project was read: %v", got)
	}
}

func TestGitHubView(t *testing.T) {
	t.Parallel()
	dir := project(t)
	s, f := newGitServer(t, dir, t.TempDir())
	var v ghView
	decodeJSON(t, ask(t, s, http.MethodGet, "/api/app/github", "").Body.String(), &v)
	if v.Problem != "" || len(v.Repos) != 1 || len(v.Pulls) != 2 || len(v.Issues) != 1 {
		t.Fatalf("view = %+v", v)
	}
	p := v.Pulls[1] // the merged one is newer
	if p.Number != 58 || p.State != "open" || p.Review != "Waiting for review" || p.Mergeable || !slices.Equal(p.Checks, []ghCheck{{Name: "Tests", State: "pass"}, {Name: "lint", State: "fail"}, {Name: "Build", State: "pending", How: "running"}}) {
		t.Errorf("pull request = %+v", p)
	}
	calls := len(f.calls)
	ask(t, s, http.MethodGet, "/api/app/github", "")
	if len(f.calls) != calls {
		t.Error("GitHub was asked again within a minute")
	}
	delete(f.answers, "auth status")
	decodeJSON(t, ask(t, s, http.MethodGet, "/api/app/github?fresh=1", "").Body.String(), &v)
	if !v.SignIn || v.Problem == "" {
		t.Errorf("signed out: %q", v.Problem)
	}
}

func TestAPullRequestIsEdited(t *testing.T) {
	t.Parallel()
	dir := project(t)
	s, f := newGitServer(t, dir)
	f.answers["api repos/acme/shop/pulls/58"] = `{"title":"Retry","body":"- [ ] unit\r\n- [ ] \"e2e\"","state":"open"}`
	edit := func(title, body, was string) *httptest.ResponseRecorder {
		f.sent = ""
		in, _ := json.Marshal(map[string]any{"folder": dir, "n": 58, "title": title, "body": body, "was": map[string]string{"title": "Retry", "body": was}})
		return ask(t, s, http.MethodPost, "/api/app/github/edit", string(in))
	}
	const old = "- [ ] unit\r\n- [ ] \"e2e\""
	long := "- [x] unit\r\n- [ ] \"e2e\"\n" + strings.Repeat("More than Windows lets a command be. ", 2000)
	if w := edit(" Retry twice ", long, old); w.Code != http.StatusNoContent {
		t.Fatalf("edit = %d %s", w.Code, w.Body)
	}
	var sent pullText
	decodeJSON(t, f.sent, &sent)
	if sent.Title != "Retry twice" || sent.Body != long {
		t.Errorf("sent %.80q", f.sent)
	}
	last := f.calls[len(f.calls)-1]
	if !slices.Contains(last, "PATCH") {
		t.Errorf("the last call is %q", last)
	}
	if _, err := os.Stat(last[slices.Index(last, "--input")+1]); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the file is still there: %v", err)
	}
	if w := edit("Retry", "mine", "- [ ] unit"); w.Code != http.StatusPreconditionFailed || f.sent != "" {
		t.Errorf("over somebody else's change: %d, sent %q", w.Code, f.sent)
	}
	if w := edit("  ", old, old); w.Code != http.StatusBadRequest || f.sent != "" {
		t.Errorf("without a title: %d, sent %q", w.Code, f.sent)
	}
	if w := ask(t, s, http.MethodPost, "/api/app/github/edit", body(t, map[string]any{"folder": t.TempDir(), "n": 58, "title": "a", "was": map[string]string{}})); w.Code < 400 {
		t.Errorf("another folder: %d", w.Code)
	}
}

func TestOnePullRequestIsReadAgain(t *testing.T) {
	t.Parallel()
	dir := project(t)
	s, f := newGitServer(t, dir)
	ask(t, s, http.MethodGet, "/api/app/github", "")
	f.answers["pr view"] = `{"number":58,"title":"Retry","state":"OPEN","headRefName":"task/retry","statusCheckRollup":[
		{"name":"Build","workflowName":"ci","status":"COMPLETED","conclusion":"FAILURE","startedAt":"2026-12-28T10:00:00Z","completedAt":"2026-12-28T10:01:00Z"},
		{"name":"Build","workflowName":"ci","status":"IN_PROGRESS","conclusion":"","startedAt":"2026-12-28T10:05:00Z","completedAt":"0001-01-01T00:00:00Z","detailsUrl":"https://github.com/acme/shop/actions/runs/1"},
		{"name":"Deploy","workflowName":"ci","status":"QUEUED","conclusion":""},{"name":"Docs","status":"COMPLETED","conclusion":"SKIPPED"},{"name":"Old","status":"COMPLETED","conclusion":"CANCELLED"}]}`
	w := ask(t, s, http.MethodGet, "/api/app/github/pull?n=58&folder="+url.QueryEscape(dir), "")
	var p ghPull
	decodeJSON(t, w.Body.String(), &p)
	got := ""
	for _, c := range p.Checks {
		got += c.Name + " " + c.State + " " + c.How + ", "
	}
	if want := "Build pending running, Deploy pending queued, Docs pass skipped, Old fail cancelled, "; got != want {
		t.Errorf("checks = %q, want %q", got, want)
	}
	if b := p.Checks[0]; b.Workflow != "ci" || b.URL == "" || b.Started.IsZero() || !b.Done.IsZero() || strings.Contains(w.Body.String(), "0001-01-01T00:00:00Z\",\"done") {
		t.Errorf("build = %+v", b)
	}
	var v ghView
	decodeJSON(t, ask(t, s, http.MethodGet, "/api/app/github", "").Body.String(), &v)
	if i := slices.IndexFunc(v.Pulls, func(p ghPull) bool { return p.Number == 58 }); i < 0 || len(v.Pulls[i].Checks) != 4 {
		t.Errorf("the list says what it did before: %+v", v.Pulls)
	}
	if w := ask(t, s, http.MethodGet, "/api/app/github/pull?n=x&folder="+url.QueryEscape(dir), ""); w.Code != http.StatusBadRequest {
		t.Errorf("no number: %d", w.Code)
	}
}

func TestCreatePullCommitsPushesAndOpens(t *testing.T) {
	t.Parallel()
	dir := project(t)
	s, f := newGitServer(t, dir)
	write(t, dir, "a.txt", "one\ntwo\n")
	write(t, dir, ".env", "TOKEN=x\n")
	create := func() *httptest.ResponseRecorder {
		return ask(t, s, http.MethodPost, "/api/app/github/pr", body(t, map[string]string{"folder": dir, "title": "Add two; rm -rf /", "body": "Closes #42."}))
	}
	if w := create(); w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), ".env") {
		t.Fatalf("a secret would have been sent: %d %s", w.Code, w.Body)
	}
	if n := gitIn(t, dir, "rev-list", "--count", "HEAD"); n != "1" {
		t.Errorf("it was committed: %s commits", n)
	}
	write(t, dir, ".gitignore", ".env\n")
	w := create()
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"n":59`) {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	branch := gitIn(t, dir, "symbolic-ref", "--short", "HEAD")
	if branch != "task/add-two-rm-rf" {
		t.Errorf("branch = %s", branch)
	}
	if files := gitIn(t, dir, "ls-tree", "--name-only", "-r", "origin/"+branch); files != ".gitignore\na.txt" {
		t.Errorf("pushed %q", files)
	}
	last := f.calls[len(f.calls)-1]
	if !slices.Contains(last, "Add two; rm -rf /") || !slices.Contains(last, branch) {
		t.Errorf("gh got %q", last)
	}
	if w := ask(t, s, http.MethodPost, "/api/app/github/merge", body(t, map[string]any{"folder": dir, "n": 59})); w.Code != http.StatusNoContent {
		t.Errorf("merge: %d %s", w.Code, w.Body)
	}
	if last := f.calls[len(f.calls)-1]; !slices.Contains(last, "--squash") {
		t.Errorf("merged with %q, want the repository's own way", last)
	}
	if w := ask(t, s, http.MethodPost, "/api/app/github/ready", body(t, map[string]any{"folder": dir, "n": 59})); w.Code != http.StatusNoContent {
		t.Errorf("ready: %d %s", w.Code, w.Body)
	}
	if got := strings.Join(f.calls[len(f.calls)-1], " "); !strings.Contains(got, "pr ready 59 --repo acme/shop") {
		t.Errorf("gh got %q", got)
	}
}

func TestEveryPullRequestIsListed(t *testing.T) {
	t.Parallel()
	dir := project(t)
	s, f := newGitServer(t, dir)
	f.answers["pr list"] = `[{"number":58,"title":"Retry","url":"https://github.com/acme/shop/pull/58","state":"OPEN","isDraft":true,"headRefName":"retry","baseRefName":"main"},{"number":31,"title":"Cache","state":"MERGED"},{"number":30,"title":"No","state":"CLOSED"}]`
	w := ask(t, s, http.MethodGet, "/api/app/github/pulls?dir="+url.QueryEscape(dir), "")
	want := `[{"n":58,"title":"Retry","url":"https://github.com/acme/shop/pull/58","state":"open","draft":true,"branch":"retry","into":"main"},` +
		`{"n":31,"title":"Cache","url":"","state":"merged","draft":false,"branch":"","into":""},{"n":30,"title":"No","url":"","state":"closed","draft":false,"branch":"","into":""}]`
	if got := strings.TrimSpace(w.Body.String()); w.Code != http.StatusOK || got != want {
		t.Errorf("%d %s", w.Code, got)
	}
	calls := len(f.calls)
	if w := ask(t, s, http.MethodGet, "/api/app/github/pulls?dir="+url.QueryEscape(t.TempDir()), ""); w.Code != http.StatusBadRequest || len(f.calls) != calls {
		t.Errorf("another folder: %d", w.Code)
	}
	delete(f.answers, "pr list")
	if w := ask(t, s, http.MethodGet, "/api/app/github/pulls?dir="+url.QueryEscape(dir), ""); w.Code != http.StatusConflict {
		t.Errorf("without gh: %d", w.Code)
	}
}

func TestOnlyKnownFoldersAndPages(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	s, f := newGitServer(t, dir)
	other := t.TempDir()
	for _, folder := range []string{other, "", "shop", filepath.Join(s.copiesDir(), "..", "..", "x"), s.copiesDir(), dir + string(filepath.Separator) + ".."} {
		for _, path := range []string{"/api/app/copy", "/api/app/github/pr", "/api/app/github/merge", "/api/app/github/ready"} {
			if w := ask(t, s, http.MethodPost, path, body(t, map[string]string{"folder": folder})); w.Code != http.StatusBadRequest {
				t.Errorf("%s in %q: %d", path, folder, w.Code)
			}
		}
	}
	if len(f.calls) != 0 {
		t.Errorf("gh ran: %q", f.calls)
	}
	var opened []string
	s.openURL = func(u string) error { opened = append(opened, u); return nil }
	for u, want := range map[string]int{
		"https://github.com/acme/shop/pull/1": 204, "https://us-east-1.console.aws.amazon.com/servicequotas/home": 204,
		"http://localhost:3000/a?b=c": 204, "https://": 400, "javascript:alert(1)": 400, "file:///C:/Windows/System32/calc.exe": 400, "https://x@github.com/": 400, "calc.exe": 400,
	} {
		if w := ask(t, s, http.MethodPost, "/api/app/open", body(t, map[string]string{"url": u})); w.Code != want {
			t.Errorf("open %s: %d, want %d", u, w.Code, want)
		}
	}
	if len(opened) != 3 {
		t.Errorf("opened %q", opened)
	}
	if w := ask(t, s, http.MethodGet, "/api/app/copy", ""); w.Code != http.StatusMethodNotAllowed {
		t.Errorf("GET copy: %d", w.Code)
	}
}

func TestSlug(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{"Fix: the  Cart!": "fix-the-cart", "../../etc": "etc", "日本": "work", "": "work", "one two three four five six": "one-two-three-four-five", "--force": "force"} {
		if got := slug(in); got != want {
			t.Errorf("slug(%q) = %q, want %q", in, got, want)
		}
	}
}

// The project is on a branch with work of its own: that isn't the task's.
func TestATaskCountsOnlyItsOwnChanges(t *testing.T) {
	t.Parallel()
	dir := project(t)
	gitIn(t, dir, "checkout", "-q", "-b", "feature")
	write(t, dir, "feature.txt", "a\nb\nc\n")
	gitIn(t, dir, "add", ".")
	gitIn(t, dir, "commit", "-q", "-m", "feature")
	s, _ := newGitServer(t, dir)
	var made taskCopy
	decodeJSON(t, ask(t, s, http.MethodPost, "/api/app/copy", body(t, map[string]string{"folder": dir, "name": "what model are you"})).Body.String(), &made)
	read := func() (folderGit, []fileChange) {
		t.Helper()
		var g map[string]folderGit
		var c []fileChange
		at := url.QueryEscape(made.Directory)
		decodeJSON(t, ask(t, s, http.MethodGet, "/api/app/git?dir="+at, "").Body.String(), &g)
		decodeJSON(t, ask(t, s, http.MethodGet, "/api/app/changes?dir="+at, "").Body.String(), &c)
		return g[made.Directory], c
	}
	if g, c := read(); g.Add != 0 || g.Del != 0 || c == nil || len(c) != 0 {
		t.Errorf("a task that changed nothing: %+v %+v", g, c)
	}
	write(t, made.Directory, "a.txt", "one\ntwo\n")
	write(t, made.Directory, "new.txt", "x\ny")
	gitIn(t, made.Directory, "commit", "-q", "-a", "-m", "two")
	check := func(when string) {
		t.Helper()
		g, c := read()
		if g.Add != 3 || g.Del != 0 || len(c) != 2 {
			t.Fatalf("%s: %+v %+v", when, g, c)
		}
		if c[0].File != "a.txt" || c[0].Additions != 1 || !strings.Contains(c[0].Patch, "\n+two") {
			t.Errorf("%s: %+v", when, c[0])
		}
		if want := (fileChange{File: "new.txt", Additions: 2, Patch: "@@ -0,0 +1,2 @@\n+x\n+y\n"}); c[1] != want {
			t.Errorf("%s: %+v, want %+v", when, c[1], want)
		}
	}
	check("committed and new")
	gitIn(t, made.Directory, "switch", "-q", "-c", "fix/total")
	if g, _ := read(); g.Branch != "fix/total" || g.Detached {
		t.Errorf("the agent's branch: %+v", g)
	}
	check("on its branch")

	// The feature is merged, and the agent moves the task's branch onto main.
	gitIn(t, dir, "checkout", "-q", "main")
	gitIn(t, dir, "merge", "-q", "--no-ff", "-m", "merge", "feature")
	write(t, dir, "later.txt", "later\n")
	gitIn(t, dir, "add", ".")
	gitIn(t, dir, "commit", "-q", "-m", "later")
	gitIn(t, made.Directory, "rebase", "-q", "main")
	check("rebased")
}

func TestOnlyACallThatTookLongIsLogged(t *testing.T) {
	t.Parallel()
	for path, want := range map[string]bool{"/api/app/copy": true, "/api/oc/session": true, "/api/app/folder": false, "/api/oc/event": false} {
		r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil)
		if tooLong(r, noticeable) != want || tooLong(r, noticeable-1) {
			t.Errorf("%s: want %v, and never a fast one", path, want)
		}
	}
}

// Someone else pushed, and the project's folder is on a branch of its own.
func TestATaskStartsFromTheLatestOrigin(t *testing.T) {
	t.Parallel()
	dir := project(t)
	other := filepath.Join(t.TempDir(), "other")
	gitIn(t, dir, "clone", "-q", filepath.Join(filepath.Dir(dir), "origin.git"), other)
	push := func(name string) string {
		t.Helper()
		write(t, other, name, "x\n")
		gitIn(t, other, "add", ".")
		gitIn(t, other, "-c", "user.name=O", "-c", "user.email=o@example.com", "commit", "-q", "-m", name)
		gitIn(t, other, "push", "-q", "origin", "main")
		return gitIn(t, other, "rev-parse", "HEAD")
	}
	latest := push("theirs.txt")
	gitIn(t, dir, "checkout", "-q", "-b", "feature")
	write(t, dir, "mine.txt", "mine\n")
	gitIn(t, dir, "add", ".")
	gitIn(t, dir, "commit", "-q", "-m", "mine")
	was := gitIn(t, dir, "rev-parse", "HEAD", "main")
	s, _ := newGitServer(t, dir)
	start := func() (taskCopy, string) {
		t.Helper()
		var made taskCopy
		decodeJSON(t, ask(t, s, http.MethodPost, "/api/app/copy", body(t, map[string]string{"folder": dir, "name": "a task"})).Body.String(), &made)
		return made, gitIn(t, made.Directory, "rev-parse", "HEAD")
	}
	if made, at := start(); at != latest || made.From != "origin/main" || made.Stale != "" {
		t.Errorf("starts at %s, want %s: %+v", at, latest, made)
	}
	if now := gitIn(t, dir, "rev-parse", "HEAD", "main"); now != was || gitIn(t, dir, "symbolic-ref", "--short", "HEAD") != "feature" {
		t.Error("the project's own branches moved")
	}

	// Opening the new task fetches; sending then doesn't wait for another one.
	s.fetches.of[dir].at = time.Now().Add(-time.Hour)
	latest = push("more.txt")
	if w := ask(t, s, http.MethodPost, "/api/app/fetch", body(t, map[string]string{"folder": dir})); w.Code != http.StatusNoContent {
		t.Fatalf("fetch: %d %s", w.Code, w.Body)
	}
	began := s.fetches.of[dir]
	if _, at := start(); at != latest || s.fetches.of[dir] != began {
		t.Errorf("after a fetch: at %s, want %s", at, latest)
	}

	// Offline it starts from what is known, and says so.
	gitIn(t, dir, "remote", "set-url", "origin", filepath.Join(t.TempDir(), "gone"))
	s.fetches.of[dir].at = time.Now().Add(-time.Hour)
	if made, at := start(); at != latest || made.Stale == "" {
		t.Errorf("offline: at %s, want %s: %+v", at, latest, made)
	}

	// Without an origin, from the project's own main.
	gitIn(t, dir, "remote", "remove", "origin")
	if made, at := start(); at != gitIn(t, dir, "rev-parse", "main") || made.From != "main" || made.Stale != "" {
		t.Errorf("without an origin: at %s, %+v", at, made)
	}
}

func TestOnlyAPlainBranchIsMadeWithoutAsking(t *testing.T) {
	t.Parallel()
	dir := project(t)
	s, _ := newGitServer(t, dir)
	var made taskCopy
	decodeJSON(t, ask(t, s, http.MethodPost, "/api/app/copy", body(t, map[string]string{"folder": dir, "name": "a task"})).Body.String(), &made)
	may := func(folder, command string) bool {
		t.Helper()
		var out struct{ OK bool }
		decodeJSON(t, ask(t, s, http.MethodPost, "/api/app/branch", body(t, map[string]string{"folder": folder, "command": command})).Body.String(), &out)
		return out.OK
	}
	for command, want := range map[string]bool{
		"git switch -c fix/cart-total": true, "git checkout -b phase-12-x": true, "git switch -c fix/a origin/main": true,
		"git switch -C main": false, "git switch -c fix/a > ../x": false, "git switch -c fix/a && rm -rf .": false, "git switch -c fix/a\nrm x": false,
		"git switch -c $(x)": false, "git switch -c --orphan": false, "git switch -c fix/a --discard-changes": false, "git switch -c fix/a feature": false,
		"git switch main": false, "GIT_DIR=x git switch -c a": false, "git -c core.hooksPath=x switch -c a": false, "git switch -c 'a'": false,
	} {
		if may(made.Directory, command) != want {
			t.Errorf("%q: want %v", command, want)
		}
	}
	const plain = "git switch -c fix/a"
	if may(dir, plain) {
		t.Error("in the project's own folder it is asked")
	}
	// A file the agent wrote may be a hook that git would run, also an ignored one.
	exclude := gitIn(t, made.Directory, "rev-parse", "--path-format=absolute", "--git-path", "info/exclude")
	write(t, filepath.Dir(exclude), filepath.Base(exclude), "hook\n")
	write(t, made.Directory, "hook", "x")
	if may(made.Directory, plain) {
		t.Error("after a change it is asked")
	}
	if err := os.Remove(filepath.Join(made.Directory, "hook")); err != nil {
		t.Fatal(err)
	}
	if !may(made.Directory, plain) {
		t.Error("untouched again")
	}

	// An agent that forgot: its changes get a branch with the task's title, once.
	write(t, made.Directory, "a.txt", "two\n")
	name := func() (out struct{ Branch string }) {
		t.Helper()
		decodeJSON(t, ask(t, s, http.MethodPost, "/api/app/branch", body(t, map[string]string{"folder": made.Directory, "name": "Fix the total"})).Body.String(), &out)
		return out
	}
	first, again := name(), name()
	if first.Branch != "task/fix-the-total" || again != first || gitIn(t, made.Directory, "symbolic-ref", "--short", "HEAD") != "task/fix-the-total" {
		t.Error("the changes have no branch of their own")
	}
	if may(made.Directory, "git switch -c another") {
		t.Error("a second branch is asked")
	}
}

func TestAPullRequestOfACopyWithoutABranch(t *testing.T) {
	t.Parallel()
	dir := project(t)
	s, _ := newGitServer(t, dir)
	var made taskCopy
	decodeJSON(t, ask(t, s, http.MethodPost, "/api/app/copy", body(t, map[string]string{"folder": dir, "name": "a task"})).Body.String(), &made)
	write(t, made.Directory, "a.txt", "two\n")
	if w := ask(t, s, http.MethodPost, "/api/app/github/pr", body(t, map[string]string{"folder": made.Directory, "title": "Two"})); w.Code != http.StatusOK {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	if got := gitIn(t, dir, "log", "-1", "--format=%s", "origin/task/two"); got != "Two" {
		t.Errorf("pushed %q", got)
	}
}
