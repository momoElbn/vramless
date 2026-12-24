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
			ID: "big", Status: catalog.StatusStable, Tier: catalog.TierTeam, InstanceTypes: []string{"g7e.2xlarge"}, Fallback: "sonnet",
			HFRepo: "Example/Big", Revision: strings.Repeat("a", 40), Image: "img@sha256:" + strings.Repeat("b", 64),
		},
		{ID: "small", Status: catalog.StatusCandidate, Tier: catalog.TierTrial, InstanceTypes: []string{"c7i.xlarge"}, Fallback: "off"},
	}}
	cmd := newModelsCmd(func() (*catalog.Catalog, error) { return c, nil }, scoreLoaders{}, cloudEnv{})
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"list"})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("models list: %v", err)
	}
	want := "" +
		"ID     STATUS     TIER   ENABLED  FALLBACK\n" +
		"big    stable     team   yes      sonnet\n" +
		"small  candidate  trial  no       -\n"
	if out.String() != want {
		t.Errorf("models list printed:\n%s\nwant:\n%s", out.String(), want)
	}
}

func TestModelsListLoadError(t *testing.T) {
	boom := errors.New("bad catalog")
	cmd := newModelsCmd(func() (*catalog.Catalog, error) { return nil, boom }, scoreLoaders{}, cloudEnv{})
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
	for _, id := range []string{"qwen4-35b-team-1m ", "qwen4-35b-budget-1m ", "dev-tiny "} {
		if !strings.Contains(out, "\n"+id) {
			t.Errorf("models list lacks %s:\n%s", id, out)
		}
	}
}

// madeUpScores are not Artificial Analysis's: the boxes only show them.
// glm-5 is unscored, as a model Artificial Analysis doesn't list.
func madeUpScores() (*results.Frontier, error) {
	score := func(v float64) results.FrontierScore { return results.FrontierScore{Score: &v} }
	return &results.Frontier{
		Source: "Artificial Analysis", Index: "Intelligence Index", Version: "5", Date: "2026-12-15",
		URL:    "https://artificialanalysis.ai/api/v2/language/models/free",
		Models: map[string]results.FrontierScore{"kimi-k3.1": score(11.5), "ergo": score(10), "deepseek-v3.2": score(9.25), "glm-5": {}},
	}, nil
}

// madeUpCapability is not Epoch's: the boxes only show it. glm-5 is
// unscored.
func madeUpCapability() (*results.Frontier, error) {
	score := func(v float64) results.FrontierScore { return results.FrontierScore{Score: &v} }
	return &results.Frontier{
		Source: "Epoch AI", Index: "Epoch Capabilities Index", Date: "2026-12-17", URL: "https://epoch.ai/data/benchmark_data.zip",
		Models: map[string]results.FrontierScore{"kimi-k3.1": score(160), "ergo": score(155), "kimi-k2.5": score(145), "deepseek-v3.2": score(140), "glm-5": {}},
	}, nil
}

// madeUpCoding is not Epoch's: the boxes only show it. ergo is unscored.
func madeUpCoding() (*results.Coding, error) {
	score := func(v float64) results.CodingScore { return results.CodingScore{Score: &v} }
	return &results.Coding{
		Source: "Epoch AI", Benchmark: "MirrorCode", License: "CC BY 4.0", Date: "2026-12-16", URL: "https://epoch.ai/data/benchmark_data.zip",
		Models: map[string]results.CodingScore{"kimi-k3.1": score(40), "glm-5": score(95.5), "ergo": {}},
	}, nil
}

func loaders(aa scoresLoader) scoreLoaders {
	return scoreLoaders{capability: madeUpCapability, aa: aa, coding: madeUpCoding}
}

func (h *harness) models(scores scoresLoader, args ...string) string {
	h.t.Helper()
	out, err := h.run(newModelsCmd(models.Load, loaders(scores), h.env), "", args...)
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

	// Without AA scores, no AA column.
	none := func() (*results.Frontier, error) { return nil, nil }
	out := h.models(none)
	if strings.Contains(out, "AA") {
		t.Errorf("an AA column without AA scores:\n%s", out)
	}
	contains(t, out, "SCORE (ECI)", "Sources: Epoch AI, CC BY 4.0 (score, coding) 2026-12-17 · Bedrock prices ")

	// Sorted by score: the best ECI first, the unscored last.
	out = h.models(madeUpScores, "--sort", "score")
	if i, j, k := strings.Index(out, "Kimi K3.1 (kimi-k3.1)"), strings.Index(out, "Amazon Ergo 1.0 (ergo, default)"), strings.Index(out, "GLM 5 (glm-5)"); i < 0 || i > j || j > k {
		t.Errorf("--sort score doesn't put Kimi K3.1 (160), then Ergo (155), ..., then GLM 5 (unscored):\n%s", out)
	}
	// Sorted by coding: the best first, the unscored last.
	out = h.models(madeUpScores, "--sort", "coding")
	if i, j := strings.Index(out, "GLM 5 (glm-5)"), strings.Index(out, "Kimi K3.1 (kimi-k3.1)"); i < 0 || j < 0 || i > j {
		t.Errorf("--sort coding doesn't put GLM 5 (95.5) before Kimi K3.1 (40):\n%s", out)
	}
	// Sorted by cost: the cheapest first.
	out = h.models(madeUpScores, "--sort", "cost")
	if i, j := strings.Index(out, "DeepSeek V3.2"), strings.Index(out, "Kimi K3.1 (kimi-k3.1)"); i < 0 || j < 0 || i > j {
		t.Errorf("--sort cost doesn't put DeepSeek V3.2 before Kimi K3.1:\n%s", out)
	}
	if _, err := h.run(newModelsCmd(models.Load, loaders(madeUpScores), h.env), "", "--sort", "speed"); err == nil {
		t.Error("--sort speed was taken")
	}

	// OpenRouter unreachable: no prices, said so.
	h.env.frontier.openRouter = openrouter.Client{Site: "http://127.0.0.1:1"}
	contains(t, h.models(madeUpScores, "--provider", "openrouter"), "No prices or cost levels: OpenRouter's prices couldn't be read now.")

	h.env.aws = func(context.Context, string) (*awsx.Clients, error) { return nil, errors.New("no credentials") }
	golden(t, "models_no_aws.golden.txt", h.models(madeUpScores, "--provider", "bedrock"))
}

func TestCostLevelsAndBars(t *testing.T) {
	// By the multiple of the cheapest: under 2x low, under 5x medium, else
	// high; close prices share a level, and no price gets none.
	rows := []frontierRow{{Name: "a", InPer1M: 1, OutPer1M: 1}, {Name: "b", InPer1M: 1.9, OutPer1M: 1.9}, {Name: "c", InPer1M: 2, OutPer1M: 2},
		{Name: "d", InPer1M: 4.9, OutPer1M: 4.9}, {Name: "e", InPer1M: 5, OutPer1M: 5}, {Name: "f"}}
	setCostLevels(rows, costBasis{InputShare: 0.5})
	for i, want := range []string{"low", "low", "medium", "medium", "high", ""} {
		if rows[i].Cost != want {
			t.Errorf("%s: %q, want %q", rows[i].Name, rows[i].Cost, want)
		}
	}
	// The catalog's prices, half and half: Ergo is low next to the cheapest
	// backup, and Kimi K3.1 high.
	rows = []frontierRow{{Name: "ergo", InPer1M: 1.1, OutPer1M: 3.3}, {Name: "kimi-k3.1", InPer1M: 4.4, OutPer1M: 22},
		{Name: "deepseek-v3.2", InPer1M: 0.62, OutPer1M: 1.85}}
	setCostLevels(rows, costBasis{InputShare: 0.5})
	if rows[0].Cost != "low" || rows[1].Cost != "high" || rows[2].Cost != "low" {
		t.Errorf("catalog prices: %+v", rows)
	}
	// The mix matters: input-heavy use makes cheap input the cheaper model.
	rows = []frontierRow{{Name: "cheap-in", InPer1M: 1, OutPer1M: 20}, {Name: "cheap-out", InPer1M: 5, OutPer1M: 5}}
	setCostLevels(rows, costBasis{InputShare: 0.95})
	if rows[0].Cost != "low" || rows[1].Cost != "medium" {
		t.Errorf("input-heavy: %+v", rows)
	}
	rows = []frontierRow{{Name: "cheap-in", InPer1M: 1, OutPer1M: 20}, {Name: "cheap-out", InPer1M: 5, OutPer1M: 5}}
	setCostLevels(rows, costBasis{InputShare: 0.05})
	if rows[0].Cost != "medium" || rows[1].Cost != "low" {
		t.Errorf("output-heavy: %+v", rows)
	}
	score := func(v float64) *float64 { return &v }
	// The bar: eighths of a cell, ten cells wide.
	for _, tc := range []struct {
		frac  float64
		label string
		utf8  bool
		want  string
	}{
		{0.978, "97.8", true, "█████████▊ 97.8"},
		{0.433, "43.3", true, "████▍░░░░░ 43.3"}, // 34.64 eighths: 35
		{0, "0", true, "░░░░░░░░░░ 0"},
		{1, "100", true, "██████████ 100"},
		{1.2, "x", true, "██████████ x"},
		{0.433, "43.3", false, "####...... 43.3"},
	} {
		if got := bar(tc.frac, tc.label, tc.utf8); got != tc.want {
			t.Errorf("bar(%v, %v) = %q, want %q", tc.frac, tc.utf8, got, tc.want)
		}
	}
	if costMark("medium", true) != "●●○ medium" || costMark("high", false) != "high" || costMark("", true) != "-" {
		t.Error("costMark")
	}
	// The ECI bar runs from 130 to the best shown.
	for _, tc := range []struct {
		s    *float64
		want string
	}{
		{score(160.9), "██████████ 160.9"},
		{score(145.45), "█████░░░░░ 145.4"},
		{score(130), "░░░░░░░░░░ 130.0"},
		{score(120), "░░░░░░░░░░ 120.0"},
		{nil, "not scored"},
	} {
		if got := eciBar(tc.s, 160.9, true); got != tc.want {
			t.Errorf("eciBar(%v) = %q, want %q", tc.s, got, tc.want)
		}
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
	// routing: country from ca-central-1 reaches only the Claude models, by
	// their Canada profile, and each model is red: those two need a request
	// to AWS (D33).
	for _, r := range v.Frontier {
		if r.Name == "haiku" || r.Name == "sonnet" {
			if !strings.HasPrefix(r.Profile, "ca.anthropic.") || r.NoRouteWhy != "" || r.ready() {
				t.Errorf("%s: profile %q, %q, ready %v with routing country", r.Name, r.Profile, r.NoRouteWhy, r.ready())
			}
			continue
		}
		if r.Profile != "" || r.OnDemand != "" || r.NoRouteWhy == "" || r.ready() {
			t.Errorf("%s: profile %q, on demand %q, ready %v with routing country", r.Name, r.Profile, r.OnDemand, r.ready())
		}
	}
	if !v.AWS || v.Frontier[0].Name != "ergo" || !v.Frontier[0].Default || len(v.Team) == 0 || len(v.Budget) != 2 {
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
