package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/momoElbn/vramless/bench/results"
	"github.com/momoElbn/vramless/internal/catalog"
	"github.com/momoElbn/vramless/models"
)

// serve answers like the leaderboard, from the pages in testdata.
func serve(t *testing.T, status int) (*httptest.Server, *[]string) {
	t.Helper()
	var keys []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		keys = append(keys, r.Header.Get("x-api-key"))
		if r.URL.Path != "/api/v2"+modelsPath {
			http.NotFound(w, r)
			return
		}
		if status != http.StatusOK {
			http.Error(w, `{"error": "subscription required"}`, status)
			return
		}
		page, ok := map[string]string{"1": "models-free-page-1.json", "2": "models-free-page-2.json"}[r.URL.Query().Get("page")]
		if !ok {
			http.NotFound(w, r)
			return
		}
		data, err := os.ReadFile(filepath.Join("testdata", page))
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(data)
	}))
	t.Cleanup(srv.Close)
	return srv, &keys
}

func TestRecordsEachFrontierModel(t *testing.T) {
	srv, keys := serve(t, http.StatusOK)
	// The made-up pages' models: the catalog's no longer has Opus or GPT.
	cat := &catalog.Catalog{Fallbacks: map[string]catalog.Fallback{
		"opus": {Name: "Claude Opus 5.5"}, "gpt-6-sol": {Name: "GPT-6 Sol"}, "kimi-k3.1": {Name: "Kimi K3.1"}, "ergo": {Name: "Amazon Ergo 1.0"},
	}}
	dir := t.TempDir()
	path, err := run(context.Background(), srv.Client(), srv.URL+"/api/v2", "k", "2026-12-15", dir, cat)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(path) != "frontier-models-2026-12-15.json" || len(*keys) != 2 || (*keys)[0] != "k" {
		t.Errorf("wrote %s after %d requests with keys %q", path, len(*keys), *keys)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var f results.Frontier
	if err := json.Unmarshal(data, &f); err != nil {
		t.Fatal(err)
	}
	if f.Source != "Artificial Analysis" || f.Index != "Intelligence Index" || f.Version != "5" || f.Date != "2026-12-15" ||
		!strings.HasSuffix(f.URL, "/language/models/free") {
		t.Errorf("header = %+v", f)
	}
	if len(f.Models) != len(cat.Fallbacks) {
		t.Errorf("%d models, want every one of the catalog's %d", len(f.Models), len(cat.Fallbacks))
	}
	// The highest across pages, should a slug come twice.
	opus := f.Models["opus"]
	if opus.Score == nil || *opus.Score != 12.5 || opus.Name != "Claude Opus 5.5 (Low)" {
		t.Errorf("opus = %+v", opus)
	}
	// By the exact slug: gpt-6 is not gpt-6-sol.
	if s := f.Models["gpt-6-sol"].Score; s == nil || *s != 22.25 {
		t.Errorf("gpt-6-sol = %v", s)
	}
	// Listed without an index, or not listed: null.
	for _, name := range []string{"kimi-k3.1", "ergo"} {
		if m := f.Models[name]; m.Score != nil || m.Name != "" {
			t.Errorf("%s = %+v, want no score", name, m)
		}
	}
	if !strings.Contains(string(data), `"score": null`) {
		t.Errorf("unscored models aren't written as null:\n%s", data)
	}
}

func TestRefusals(t *testing.T) {
	cat, err := models.Load()
	if err != nil {
		t.Fatal(err)
	}
	srv, _ := serve(t, http.StatusTooManyRequests)
	if _, err := run(context.Background(), srv.Client(), srv.URL+"/api/v2", "k", "2026-12-15", t.TempDir(), cat); err == nil || !strings.Contains(err.Error(), "used up") {
		t.Errorf("a 429: %v", err)
	}
	if _, err := run(context.Background(), srv.Client(), srv.URL+"/api/v2", "", "2026-12-15", t.TempDir(), cat); err == nil || !strings.Contains(err.Error(), "AA_API_KEY") {
		t.Errorf("no key: %v", err)
	}
	if _, err := run(context.Background(), srv.Client(), srv.URL+"/api/v2", "k", "15/12/2026", t.TempDir(), cat); err == nil {
		t.Error("a bad date was taken")
	}
}

func TestSlugOf(t *testing.T) {
	for name, want := range map[string]string{"Claude Opus 5.5": "claude-opus-5-5", "Kimi K3.1": "kimi-k3-1", "GPT-6.3 Astra": "gpt-6-3-astra"} {
		if got := slugOf("x", name); got != want {
			t.Errorf("slugOf(%q) = %q, want %q", name, got, want)
		}
	}
}
