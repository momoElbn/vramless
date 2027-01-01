package app

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func fileAt(t *testing.T, path, text string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// outsideTemp is a folder that isn't in the temporary one, where files are shown.
func outsideTemp(t *testing.T) string {
	t.Helper()
	base, other := t.TempDir(), t.TempDir()
	for _, name := range []string{"TMP", "TEMP", "TMPDIR"} {
		t.Setenv(name, other)
	}
	if runtime.GOOS != "windows" && strings.HasPrefix(base, "/tmp/") {
		t.Skip("everything in /tmp is shown")
	}
	return base
}

func TestAnAnswerShowsFiles(t *testing.T) {
	base := outsideTemp(t)
	project, vr := filepath.Join(base, "my shop"), filepath.Join(base, "vr")
	fileAt(t, filepath.Join(project, "docs", "chart (1).SVG"), "<svg/>")
	fileAt(t, filepath.Join(project, "notes.txt"), "x")
	film := fileAt(t, filepath.Join(shownDir(vr), "lamp", "film.mp4"), "0123456789")
	page := fileAt(t, filepath.Join(os.TempDir(), "page.html"), "<h1>hi</h1>")
	private := fileAt(t, filepath.Join(base, "private.png"), "x")
	s := testServer(t, serverConfig{PrefsDir: vr})
	if err := s.prefs.set(Prefs{Projects: []string{project}, Access: "full", Effort: "medium"}); err != nil {
		t.Fatal(err)
	}
	show := func(dir, path string) (code int, kind, url, problem string) {
		t.Helper()
		body, _ := json.Marshal(map[string]string{"dir": dir, "path": path})
		w := doReq(t, s, http.MethodPost, "/api/app/show", "", map[string]string{"Cookie": "vramless_app_" + strings.Split(testHostPort, ":")[1] + "=testsess"}, strings.NewReader(string(body)))
		var v struct{ Kind, URL, Error string }
		if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil {
			t.Fatalf("%s: %s", path, w.Body)
		}
		return w.Code, v.Kind, v.URL, v.Error
	}
	slashed := filepath.ToSlash(film)
	for path, c := range map[string]struct{ kind, holds, mime string }{
		"docs/chart (1).SVG":     {"image", "<svg/>", "image/svg+xml"},
		"./docs/chart%20(1).SVG": {"image", "<svg/>", "image/svg+xml"},
		film:                     {"video", "0123456789", "video/mp4"},
		"file:///" + strings.TrimPrefix(slashed, "/"): {"video", "0123456789", "video/mp4"},
		page: {"page", "<h1>hi</h1>", "text/html; charset=utf-8"},
	} {
		code, kind, url, problem := show(project, path)
		if code != http.StatusOK || kind != c.kind {
			t.Errorf("%s: %d %s %s", path, code, kind, problem)
			continue
		}
		w := doReq(t, s, http.MethodGet, url, "", nil, nil) // without the cookie, as a video's player may ask
		h := w.Header()
		if w.Code != http.StatusOK || w.Body.String() != c.holds || h.Get("Content-Type") != c.mime || h.Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("%s: %d %q %v", path, w.Code, w.Body, h)
		}
		if p := h.Values("Content-Security-Policy"); len(p) != 1 || !strings.HasPrefix(p[0], "sandbox allow-scripts; default-src 'none'") || strings.Contains(p[0], "allow-same-origin") {
			t.Errorf("%s may do %v", path, p)
		}
	}
	for path, want := range map[string]string{
		"gone.png":                   "isn't there",
		"notes.txt":                  "only pictures",
		"../private.png":             "outside the project",
		private:                      "outside the project",
		"//evil.example/share/a.png": "another computer",
		`\\evil.example\share\a.png`: "", // a strange name elsewhere than on Windows
		"docs":                       "only pictures",
		"":                           "only pictures",
	} {
		if code, _, _, problem := show(project, path); code != http.StatusNotFound || !strings.Contains(problem, want) {
			t.Errorf("%q: %d %s", path, code, problem)
		}
	}
	if code, _, _, _ := show(base, "private.png"); code != http.StatusBadRequest {
		t.Errorf("a folder that isn't a project's: %d", code)
	}

	// An address is only good as it was given out.
	_, _, url, _ := show(project, film)
	_, _, other, _ := show(project, page)
	sign := strings.Split(url, "/")
	sign[4] = strings.Split(other, "/")[4]
	for _, bad := range []string{strings.Join(sign, "/"), "/api/app/shown/", "/api/app/shown/x/y", "/api/app/shown/../info"} {
		if w := doReq(t, s, http.MethodGet, bad, "", nil, nil); w.Code != http.StatusNotFound {
			t.Errorf("%s: %d", bad, w.Code)
		}
	}
	if w := doReq(t, s, http.MethodGet, url, "", map[string]string{"Sec-Fetch-Site": "cross-site"}, nil); w.Code != http.StatusNotFound {
		t.Errorf("another site's page: %d", w.Code)
	}
	if w := doReq(t, s, http.MethodGet, url, "", map[string]string{"Range": "bytes=2-4"}, nil); w.Code != http.StatusPartialContent || w.Body.String() != "234" {
		t.Errorf("a part of a video: %d %q", w.Code, w.Body)
	}

	// A link out of the project leads nowhere.
	if os.Symlink(private, filepath.Join(project, "link.png")) == nil {
		if code, _, _, problem := show(project, "link.png"); code != http.StatusNotFound || !strings.Contains(problem, "outside") {
			t.Errorf("a link: %d %s", code, problem)
		}
	}
}

func TestAgentsAreToldThatFilesAreShown(t *testing.T) {
	dir := t.TempDir()
	if err := writeShowing(dir); err != nil {
		t.Fatal(err)
	}
	text, err := os.ReadFile(showingFile(dir))
	if err != nil || !strings.Contains(string(text), shownDir(dir)) || !there(shownDir(dir)) {
		t.Fatalf("%v: %s", err, text)
	}
	for was, want := range map[string][]string{
		"":                               {"/vr/showing.md"},
		`{"instructions":["mine.md"]}`:   {"mine.md", "/vr/showing.md"},
		`{"instructions":"strange"}`:     nil,
		`{"model":"a/b", /* comment */}`: nil,
	} {
		env := []string{"PATH=/bin"}
		if was != "" {
			env = append(env, configVar+"="+was)
		}
		got := withInstructions(env, "/vr/showing.md")
		if want == nil {
			if !slices.Equal(got, env) {
				t.Errorf("%s became %q", was, got)
			}
			continue
		}
		var v struct{ Instructions []string }
		if err := json.Unmarshal([]byte(strings.TrimPrefix(got[len(got)-1], configVar+"=")), &v); err != nil || !slices.Equal(v.Instructions, want) {
			t.Errorf("%s became %q", was, got)
		}
	}
}

func there(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// What the other computer's agents show comes over the line, and keeps to this
// window's policy.
func TestAnotherComputersFilesAreShown(t *testing.T) {
	t.Parallel()
	none := func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) }
	desktop, laptop := newComputer(t, none), newComputer(t, none)
	page := fileAt(t, filepath.Join(shownDir(desktop.dir), "work", "page.html"), "<h1>hi</h1>")
	project := t.TempDir()
	if err := desktop.s.prefs.set(Prefs{Projects: []string{project}, Access: "full", Effort: "medium"}); err != nil {
		t.Fatal(err)
	}
	pairUp(t, desktop, laptop)
	var v struct{ Kind, URL string }
	body, _ := json.Marshal(map[string]string{"dir": project, "path": page})
	laptop.ask(t, http.MethodPost, "/api/app/show", string(body), &v)
	w := doReq(t, laptop.s, http.MethodGet, v.URL, testHostPort, nil, nil)
	if h := w.Header(); w.Code != http.StatusOK || w.Body.String() != "<h1>hi</h1>" || h.Get("Content-Type") != "text/html; charset=utf-8" || !slices.Equal(h.Values("Content-Security-Policy"), []string{shownPolicy}) {
		t.Errorf("%d %q %v", w.Code, w.Body, h)
	}
	if code, _ := laptop.window(t, http.MethodPost, "/api/app/show", strings.Replace(string(body), "{", `{"reveal":true,`, 1)); code != http.StatusConflict {
		t.Errorf("the other computer's file manager opened: %d", code)
	}
}
