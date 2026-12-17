package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/momoElbn/vramless/bench/results"
	"github.com/momoElbn/vramless/internal/catalog"
)

// epochZip is a made-up benchmark_data.zip in Epoch's layout.
func epochZip(t *testing.T, metadata, mirrorcode string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range map[string]string{"benchmark_metadata.csv": metadata, "mirrorcode.csv": mirrorcode, "README.md": "CC BY 4.0", eciFile: testECI} {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

const testMetadata = "benchmark,in_eci,source_file,score_column,scale,random_baseline,score_ceiling,release_date,superseded_by\n" +
	"MirrorCode,True,mirrorcode.csv,Best score (across scorers),1.0,0.0,1.0,2026-06-26,\n"

const testMirrorcode = "Model version,mean_score,Best score (across scorers),Release date\n" +
	"claude-sonnet-5-5_max,0.5,0.9777777777777777,2026-11-01\n" +
	"claude-sonnet-5-5_high,0.9,0.61,2026-11-01\n" + // the best setting wins, by the metadata's column
	"kimi-k3.1-pro-together_max,0.43,0.43333333333333335,2026-11-01\n" +
	"claude-sonnet-5-5-preview_max,1,1,2026-10-01\n" + // another model: not a setting of claude-sonnet-5-5
	"gpt-6.2-astra_max,0.67,0.67,2026-11-01\n"

const testECI = "Model,Display name,eci,eci_ci_low,eci_ci_high,date\n" +
	"Kimi K3.1 Pro,Kimi K3.1 Pro,160.82,158.67,163.13,2026-10-23\n" +
	"Amazon Ergo,Amazon Ergo,157.72,155.47,160.23,2026-12-01\n" +
	"Amazon Ergo Mini,Amazon Ergo Mini,140,139,141,2026-12-01\n" // another model

func TestCodingFromEpoch(t *testing.T) {
	// Made-up catalog names for the made-up zip's models.
	saved := epochModels
	epochModels = map[string]string{"kimi-k3.1": saved["kimi-k3.1"], "sonnet": "claude-sonnet-5-5", "gpt-6.3-astra": "gpt-6.3-astra"}
	t.Cleanup(func() { epochModels = saved })
	zipData := epochZip(t, testMetadata, testMirrorcode)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(zipData) }))
	defer srv.Close()
	cat := &catalog.Catalog{Fallbacks: map[string]catalog.Fallback{"sonnet": {}, "kimi-k3.1": {}, "gpt-6.3-astra": {}, "ergo": {}, "glm-5": {}}}
	dir := t.TempDir()
	path, err := runCoding(t.Context(), srv.Client(), srv.URL+"/benchmark_data.zip", "2026-12-16", dir, cat)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(path) != "frontier-coding-2026-12-16.json" {
		t.Errorf("path %s", path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var got results.Coding
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	if got.Source != "Epoch AI" || got.License != "CC BY 4.0" || got.Column != "Best score (across scorers)" || got.Citation == "" {
		t.Errorf("header = %+v", got)
	}
	if s := got.Models["sonnet"]; s.Score == nil || *s.Score != 97.8 || s.Version != "claude-sonnet-5-5_max" {
		t.Errorf("sonnet = %+v, want 97.8 from claude-sonnet-5-5_max", s)
	}
	if s := got.Models["kimi-k3.1"]; s.Score == nil || *s.Score != 43.3 {
		t.Errorf("kimi-k3.1 = %+v", s)
	}
	if s := got.Models["gpt-6.3-astra"]; s.Score != nil {
		t.Errorf("gpt-6.3-astra = %+v: Epoch hasn't run it (gpt-6.2-astra is another model)", s)
	}

	// The Capabilities Index, from the same zip, in its own file.
	data, err = os.ReadFile(filepath.Join(dir, "frontier-capability-2026-12-16.json"))
	if err != nil {
		t.Fatal(err)
	}
	var eci results.Frontier
	if err := json.Unmarshal(data, &eci); err != nil {
		t.Fatal(err)
	}
	if eci.Source != "Epoch AI" || eci.Index != "Epoch Capabilities Index" || eci.License != "CC BY 4.0" || eci.Date != "2026-12-16" {
		t.Errorf("capability header = %+v", eci)
	}
	if s := eci.Models["ergo"]; s.Score == nil || *s.Score != 157.72 || s.Name != "Amazon Ergo" {
		t.Errorf("ergo = %+v, want 157.72 from Amazon Ergo", s)
	}
	if s := eci.Models["kimi-k3.1"]; s.Score == nil || *s.Score != 160.82 {
		t.Errorf("kimi-k3.1 = %+v", s)
	}
	if s := eci.Models["glm-5"]; s.Score != nil {
		t.Errorf("glm-5 = %+v: not in the made-up index", s)
	}
}

func TestCodingRefusesOtherPeoplesData(t *testing.T) {
	meta := "benchmark,in_eci,source_file,score_column,scale\nMirrorCode,True,mirrorcode_external.csv,score,1.0\n"
	zipData := epochZip(t, meta, testMirrorcode)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(zipData) }))
	defer srv.Close()
	if _, err := runCoding(t.Context(), srv.Client(), srv.URL, "2026-12-16", t.TempDir(), &catalog.Catalog{}); err == nil {
		t.Error("an _external file was used")
	}
	if _, err := runCoding(t.Context(), srv.Client(), srv.URL, "16/12/2026", t.TempDir(), &catalog.Catalog{}); err == nil {
		t.Error("a bad date was taken")
	}
}
