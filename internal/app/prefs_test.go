package app

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/momoElbn/vramless/internal/private"
)

func prefsReq(t *testing.T, s *server, method, body string) *httptest.ResponseRecorder {
	t.Helper()
	return doReq(t, s, method, "http://"+testHostPort+"/api/app/prefs", "",
		map[string]string{"Cookie": cookieFor("8080")}, strings.NewReader(body))
}

func TestPrefsDefault(t *testing.T) {
	s := testServer(t, serverConfig{})
	w := prefsReq(t, s, "GET", "")
	if w.Code != http.StatusOK {
		t.Fatalf("GET answered %d", w.Code)
	}
	var p Prefs
	decodeJSON(t, w.Body.String(), &p)
	if len(p.Projects) != 0 {
		t.Errorf("projects = %v, want none", p.Projects)
	}
	if p.Model != nil {
		t.Errorf("model = %v, want null", p.Model)
	}
	if p.Access != "commands" {
		t.Errorf("access = %q, want commands", p.Access)
	}
	// The raw JSON must show model: null.
	if !strings.Contains(w.Body.String(), `"model":null`) {
		t.Errorf("body = %s", w.Body.String())
	}
}

func TestPrefsRoundTrip(t *testing.T) {
	dirA := t.TempDir()
	dirB := t.TempDir()
	s := testServer(t, serverConfig{})

	body := fmt.Sprintf(`{"projects":[%q,%q],"model":{"providerID":"anthropic","id":"claude"},"plan":{"providerID":"vramless","id":"vramless/ergo"},"plan_at":"ergo","access":"ask","quiet":true,"limit":5,"limit_stop":true,"suggest":"never","panel":560}`, dirA, dirB)
	w := prefsReq(t, s, "PUT", body)
	if w.Code != http.StatusOK {
		t.Fatalf("PUT answered %d: %s", w.Code, w.Body.String())
	}
	// PUT answers the saved preferences.
	var saved Prefs
	decodeJSON(t, w.Body.String(), &saved)
	if saved.Access != "ask" || saved.Model == nil || saved.Model.ProviderID != "anthropic" || saved.Model.ID != "claude" || saved.Plan == nil || saved.Plan.ID != "vramless/ergo" || saved.PlanAt != "ergo" {
		t.Errorf("saved = %v", saved)
	}

	// GET reads them back.
	w = prefsReq(t, s, "GET", "")
	var got Prefs
	decodeJSON(t, w.Body.String(), &got)
	if len(got.Projects) != 2 || got.Projects[0] != dirA || got.Projects[1] != dirB {
		t.Errorf("projects = %v, want [%q %q]", got.Projects, dirA, dirB)
	}
	if got.Model == nil || got.Model.ID != "claude" || got.Access != "ask" || !got.Quiet || got.Limit != 5 || !got.LimitStop || got.Suggest != "never" || got.Panel != 560 {
		t.Errorf("got = %v", got)
	}

	// The file is there, readable by its owner alone.
	path := filepath.Join(s.prefs.dir, "app.json")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("app.json: %v", err)
	}
	var file Prefs
	decodeJSON(t, string(data), &file)
	if len(file.Projects) != 2 || file.Projects[0] != dirA || file.Projects[1] != dirB {
		t.Errorf("app.json projects = %v, want [%q %q]", file.Projects, dirA, dirB)
	}
	if err := private.Check(path); err != nil {
		t.Errorf("app.json is not owner only: %v", err)
	}
}

func TestPrefsRefusals(t *testing.T) {
	dir := t.TempDir()
	missing := filepath.Join(dir, "not-there")
	aFile := filepath.Join(dir, "a-file")
	if err := os.WriteFile(aFile, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		name string
		body string
	}{
		{"relative project", `{"projects":["relative/dir"],"access":"commands"}`},
		{"missing directory", fmt.Sprintf(`{"projects":[%q],"access":"commands"}`, missing)},
		{"a file, not a directory", fmt.Sprintf(`{"projects":[%q],"access":"commands"}`, aFile)},
		{"duplicate", fmt.Sprintf(`{"projects":[%q,%q],"access":"commands"}`, dir, dir)},
		{"unknown access", `{"projects":[],"access":"whatever"}`},
		{"empty access", `{"projects":[]}`},
		{"plan without id", `{"projects":[],"plan":{"providerID":"x"},"access":"commands"}`},
		{"model without id", `{"projects":[],"model":{"providerID":"x"},"access":"commands"}`},
		{"a limit below zero", `{"projects":[],"access":"commands","limit":-1}`},
		{"a limit too high", `{"projects":[],"access":"commands","limit":1e9}`},
		{"bad json", `{oops`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := testServer(t, serverConfig{})
			w := prefsReq(t, s, "PUT", tc.body)
			if w.Code != http.StatusBadRequest {
				t.Fatalf("PUT answered %d, want 400: %s", w.Code, w.Body.String())
			}
			var body map[string]string
			decodeJSON(t, w.Body.String(), &body)
			if body["error"] == "" {
				t.Error("the 400 has no error")
			}
			// Nothing was saved.
			w = prefsReq(t, s, "GET", "")
			var p Prefs
			decodeJSON(t, w.Body.String(), &p)
			if p.Access != "commands" || len(p.Projects) != 0 {
				t.Errorf("a refused PUT changed the preferences: %v", p)
			}
		})
	}

	// Duplicates are case-insensitive on Windows.
	if runtime.GOOS == "windows" {
		s := testServer(t, serverConfig{})
		upper := strings.ToUpper(dir)
		w := prefsReq(t, s, "PUT", fmt.Sprintf(`{"projects":[%q,%q],"access":"commands"}`, dir, upper))
		if w.Code != http.StatusBadRequest {
			t.Errorf("a case variant of the same folder answered %d, want 400", w.Code)
		}
	}

	// At most 100 projects.
	base := t.TempDir()
	projects := make([]string, 0, maxProjects+1)
	for i := 0; i <= maxProjects; i++ {
		d := filepath.Join(base, fmt.Sprintf("p%d", i))
		if err := os.Mkdir(d, 0o700); err != nil {
			t.Fatal(err)
		}
		projects = append(projects, fmt.Sprintf("%q", d))
	}
	s := testServer(t, serverConfig{})
	w := prefsReq(t, s, "PUT", `{"projects":[`+strings.Join(projects, ",")+`],"access":"commands"}`)
	if w.Code != http.StatusBadRequest {
		t.Errorf("%d projects answered %d, want 400", maxProjects+1, w.Code)
	}
	// 100 are fine.
	w = prefsReq(t, s, "PUT", `{"projects":[`+strings.Join(projects[:maxProjects], ",")+`],"access":"commands"}`)
	if w.Code != http.StatusOK {
		t.Errorf("%d projects answered %d, want 200", maxProjects, w.Code)
	}
}

func TestPrefsBrokenFile(t *testing.T) {
	dir := t.TempDir()
	s := testServer(t, serverConfig{PrefsDir: dir})
	path := filepath.Join(dir, "app.json")

	// A broken file is an error in GET.
	if err := os.WriteFile(path, []byte("{oops"), 0o600); err != nil {
		t.Fatal(err)
	}
	w := prefsReq(t, s, "GET", "")
	if w.Code != http.StatusInternalServerError {
		t.Fatalf("GET on a broken file answered %d, want 500", w.Code)
	}
	var body map[string]string
	decodeJSON(t, w.Body.String(), &body)
	if body["error"] == "" {
		t.Error("the 500 has no error")
	}

	// A PUT over it renames the broken file first, never overwrites it
	// silently.
	good := t.TempDir()
	w = prefsReq(t, s, "PUT", fmt.Sprintf(`{"projects":[%q],"access":"full"}`, good))
	if w.Code != http.StatusOK {
		t.Fatalf("PUT answered %d", w.Code)
	}
	data, err := os.ReadFile(path + ".broken")
	if err != nil {
		t.Fatalf("the broken file was not kept: %v", err)
	}
	if string(data) != "{oops" {
		t.Errorf("app.json.broken = %q", data)
	}
	// And the new preferences are in place.
	w = prefsReq(t, s, "GET", "")
	var p Prefs
	decodeJSON(t, w.Body.String(), &p)
	if p.Access != "full" || len(p.Projects) != 1 {
		t.Errorf("after the broken file: %v", p)
	}

	// No temporary file was left behind.
	for _, name := range mustReadDir(t, dir) {
		if strings.HasPrefix(name, "app.json") && name != "app.json" && name != "app.json.broken" {
			t.Errorf("leftover %s", name)
		}
	}
}

func mustReadDir(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}
