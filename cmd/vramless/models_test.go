package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/momoElbn/vramless/bench/results"
	"github.com/momoElbn/vramless/internal/awsx"
	"github.com/momoElbn/vramless/internal/catalog"
	"github.com/momoElbn/vramless/internal/openrouter"
	"github.com/momoElbn/vramless/models"
)

func TestModelsListTable(t *testing.T) {
	c := &catalog.Catalog{Models: []catalog.Model{
		{
			ID: "big", Status: catalog.StatusStable, GPUProfile: "gpu-96g", Fallback: "sonnet",
			HFRepo: "Example/Big", Revision: strings.Repeat("a", 40), Image: "img@sha256:" + strings.Repeat("b", 64),
		},
		{ID: "small", Status: catalog.StatusCandidate, GPUProfile: "cpu", Fallback: "off"},
	}}
	cmd := newModelsCmd(func() (*catalog.Catalog, error) { return c, nil }, nil, nil, cloudEnv{})
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"list"})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("models list: %v", err)
	}
	want := "" +
		"ID     STATUS     PROFILE  ENABLED  FALLBACK\n" +
		"big    stable     gpu-96g  yes      sonnet\n" +
		"small  candidate  cpu      no       -\n"
	if out.String() != want {
		t.Errorf("models list printed:\n%s\nwant:\n%s", out.String(), want)
	}
}

func TestModelsListLoadError(t *testing.T) {
	boom := errors.New("bad catalog")
	cmd := newModelsCmd(func() (*catalog.Catalog, error) { return nil, boom }, nil, nil, cloudEnv{})
	cmd.SetOut(&bytes.Buffer{})
	cmd.SetErr(&bytes.Buffer{})
	cmd.SetArgs([]string{"list"})
	if err := cmd.Execute(); !errors.Is(err, boom) {
		t.Errorf("models list: err = %v, want %v", err, boom)
	}
}

// The real binary lists the embedded catalog.
func TestModelsListEmbeddedCatalog(t *testing.T) {
	out, err := execute(t, "models", "list")
	if err != nil {
		t.Fatalf("models list: %v", err)
	}
	for _, id := range []string{"qwen4-35b ", "qwen4-35b-budget ", "dev-tiny "} {
		if !strings.Contains(out, "\n"+id) {
			t.Errorf("models list lacks %s:\n%s", id, out)
		}
	}
}

// madeUpScores are not Artificial Analysis's: the boxes only show them.
// kimi-k3 is unscored, as a model Artificial Analysis doesn't list.
func madeUpScores() (*results.Frontier, error) {
	score := func(v float64) results.FrontierScore { return results.FrontierScore{Score: &v} }
	return &results.Frontier{
		Source: "Artificial Analysis", Index: "Intelligence Index", Version: "5", Date: "2026-12-15",
		URL:    "https://artificialanalysis.ai/api/v2/language/models/free",
		Models: map[string]results.FrontierScore{"kimi-k3.1": score(11.5), "opus": score(10), "gpt-6-sol": score(9.25), "kimi-k3": {}},
	}, nil
}

// madeUpCoding is not Epoch's: the boxes only show it. ergo is unscored.
func madeUpCoding() (*results.Coding, error) {
	score := func(v float64) results.CodingScore { return results.CodingScore{Score: &v} }
	return &results.Coding{
		Source: "Epoch AI", Benchmark: "MirrorCode", License: "CC BY 4.0", Date: "2026-12-16", URL: "https://epoch.ai/data/benchmark_data.zip",
		Models: map[string]results.CodingScore{"kimi-k3.1": score(40), "sonnet": score(95.5), "opus": score(90), "gpt-6-luna": score(25), "grok-4.7": score(55), "ergo": {}},
	}, nil
}

func (h *harness) models(scores scoresLoader, args ...string) string {
	h.t.Helper()
	out, err := h.run(newModelsCmd(models.Load, scores, madeUpCoding, h.env), "", args...)
	if err != nil {
		h.t.Fatalf("models: %v\n%s", err, out)
	}
	return out
}

// TestModelsBoxes pins the boxes: through OpenRouter, with coding bars,
// cost levels and prices from OpenRouter; on Bedrock, the default; without
// any score file; and without AWS.
func TestModelsBoxes(t *testing.T) {
	h := newHarness(t)
	h.withPrices()
	h.env.frontier.openRouter = openrouter.Client{Site: newFakeOpenRouter(t).srv.URL}
	golden(t, "models_scored.golden.txt", h.models(madeUpScores, "--provider", "openrouter"))
	golden(t, "models_bedrock.golden.txt", h.models(madeUpScores, "--provider", "bedrock"))

	none := func() (*results.Frontier, error) { return nil, nil }
	out := h.models(none)
	contains(t, out, "AA: no score yet", "-")

	// Sorted by coding: the best first, the unscored last.
	out = h.models(madeUpScores, "--sort", "coding")
	if i, j := strings.Index(out, "Claude Sonnet 5.5"), strings.Index(out, "Kimi K3.1 (kimi-k3.1)"); i < 0 || j < 0 || i > j {
		t.Errorf("--sort coding doesn't put Sonnet (95.5) before Kimi K3.1 (40):\n%s", out)
	}
	// Sorted by cost: the cheapest first.
	out = h.models(madeUpScores, "--sort", "cost")
	if i, j := strings.Index(out, "GPT-6 Luna"), strings.Index(out, "Claude Opus 5.5"); i < 0 || j < 0 || i > j {
		t.Errorf("--sort cost doesn't put GPT-6 Luna before Opus:\n%s", out)
	}
	if _, err := h.run(newModelsCmd(models.Load, madeUpScores, madeUpCoding, h.env), "", "--sort", "speed"); err == nil {
		t.Error("--sort speed was taken")
	}

	// OpenRouter unreachable: no prices, said so.
	h.env.frontier.openRouter = openrouter.Client{Site: "http://127.0.0.1:1"}
	contains(t, h.models(madeUpScores, "--provider", "openrouter"), "No prices or cost levels: OpenRouter's prices couldn't be read now.")

	h.env.aws = func(context.Context, string) (*awsx.Clients, error) { return nil, errors.New("no credentials") }
	golden(t, "models_no_aws.golden.txt", h.models(madeUpScores, "--provider", "bedrock"))
}

func TestCostLevelsAndBars(t *testing.T) {
	rows := []frontierRow{{Name: "a", InPer1M: 1, OutPer1M: 1}, {Name: "b", InPer1M: 2, OutPer1M: 2}, {Name: "c", InPer1M: 3, OutPer1M: 3},
		{Name: "d", InPer1M: 3, OutPer1M: 3}, {Name: "e"}}
	setCostLevels(rows, costBasis{InputShare: 0.5})
	for i, want := range []string{"low", "medium", "high", "high", ""} {
		if rows[i].Cost != want {
			t.Errorf("%s: %q, want %q", rows[i].Name, rows[i].Cost, want)
		}
	}
	// The mix matters: input-heavy use makes cheap input the cheaper model.
	rows = []frontierRow{{Name: "cheap-in", InPer1M: 1, OutPer1M: 20}, {Name: "cheap-out", InPer1M: 5, OutPer1M: 5}}
	setCostLevels(rows, costBasis{InputShare: 0.95})
	if rows[0].Cost != "low" || rows[1].Cost != "high" {
		t.Errorf("input-heavy: %+v", rows)
	}
	score := func(v float64) *float64 { return &v }
	for _, tc := range []struct {
		s    *float64
		utf8 bool
		want string
	}{
		{score(97.8), true, "█████████▊ 97.8"},
		{score(43.3), true, "████▍░░░░░ 43.3"}, // 34.64 eighths: 35
		{score(0), true, "░░░░░░░░░░ 0"},
		{score(100), true, "██████████ 100"},
		{score(43.3), false, "####...... 43.3"},
		{nil, true, "not scored"},
	} {
		if got := codingBar(tc.s, tc.utf8); got != tc.want {
			t.Errorf("codingBar(%v, %v) = %q, want %q", tc.s, tc.utf8, got, tc.want)
		}
	}
	if costMark("medium", true) != "●●○ medium" || costMark("high", false) != "high" || costMark("", true) != "-" {
		t.Error("costMark")
	}
}

func TestModelsJSONAndRouting(t *testing.T) {
	h := newHarness(t)
	h.withPrices()
	writeConfig(t, h.home, "stacks:\n  dev:\n    model: dev-tiny\n    provider: bedrock\n    routing: country\n")
	golden(t, "models.golden.json", h.models(madeUpScores, "--json"))

	var v modelsView
	if err := json.Unmarshal([]byte(h.models(madeUpScores, "--json")), &v); err != nil {
		t.Fatal(err)
	}
	// routing: country from ca-central-1 reaches only the Canada profiles.
	for _, r := range v.Frontier {
		if reach := r.Profile != ""; reach != (r.Name == "sonnet" || r.Name == "haiku") {
			t.Errorf("%s: profile %q with routing country", r.Name, r.Profile)
		}
	}
	if !v.AWS || v.Frontier[0].Name != "kimi-k3.1" || !v.Frontier[0].Default || len(v.Regular) == 0 || len(v.Budget) != 1 {
		t.Errorf("view = %+v", v)
	}
}

// A profile whose Regions can't be read is "unknown", never "any Region".
func TestModelsUnreadProfile(t *testing.T) {
	h := newHarness(t)
	writeConfig(t, h.home, "stacks: {dev: {provider: bedrock}}\n")
	h.cloud.Errors["GetInferenceProfile"] = errors.New("ThrottlingException")
	out := h.models(madeUpScores)
	if strings.Contains(out, "any Region") || !strings.Contains(out, "unknown") {
		t.Errorf("an unread profile:\n%s", out)
	}
}
