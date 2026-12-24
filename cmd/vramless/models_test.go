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
	cmd := newModelsCmd(func() (*catalog.Catalog, error) { return c, nil }, nil, cloudEnv{})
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
	cmd := newModelsCmd(func() (*catalog.Catalog, error) { return nil, boom }, nil, cloudEnv{})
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
// minimax-m2.5 and mistral-5-nano are unscored.
func madeUpScores() (*results.Coding, error) {
	score := func(v float64) results.CodingScore { return results.CodingScore{Score: &v, Version: "Made up (max)"} }
	return &results.Coding{
		Source: "Artificial Analysis", Benchmark: "Terminal-Bench 4.1", License: "Made up", Date: "2026-12-16", URL: "https://example.com/scores",
		Models: map[string]results.CodingScore{"kimi-k3.1": score(80), "ergo": score(45.5), "deepseek-v3.2": score(30), "minimax-m2.5": {},
			"qwen4-35b": score(20), "muse-glimmer-1.5": score(33.3), "mistral-5-nano": {}},
	}, nil
}

func (h *harness) models(scores codingLoader, args ...string) string {
	h.t.Helper()
	out, err := h.run(newModelsCmd(models.Load, scores, h.env), "", args...)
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

	// Without a score file, nothing is claimed or credited.
	out := h.models(func() (*results.Coding, error) { return nil, nil })
	if strings.Contains(out, "%") || strings.Contains(out, "by Artificial Analysis") || strings.Contains(out, "as released") {
		t.Errorf("scores or a credit without a score file:\n%s", out)
	}
	contains(t, out, "not tested", "Sources: Bedrock prices ")

	// Sorted by coding: the best first, the unscored last.
	out = h.models(madeUpScores, "--sort", "coding")
	if i, j, k := strings.Index(out, "Kimi K3.1 (kimi-k3.1)"), strings.Index(out, "Amazon Ergo 1.0 (ergo, default)"), strings.Index(out, "MiniMax M2.5 (minimax-m2.5)"); i < 0 || i > j || j > k {
		t.Errorf("--sort coding doesn't put Kimi K3.1 (80), then Ergo (45.5), ..., then MiniMax M2.5 (unscored):\n%s", out)
	}
	// Sorted by cost: the cheapest first.
	out = h.models(madeUpScores, "--sort", "cost")
	if i, j := strings.Index(out, "DeepSeek V3.2"), strings.Index(out, "Kimi K3.1 (kimi-k3.1)"); i < 0 || j < 0 || i > j {
		t.Errorf("--sort cost doesn't put DeepSeek V3.2 before Kimi K3.1:\n%s", out)
	}
	if _, err := h.run(newModelsCmd(models.Load, madeUpScores, h.env), "", "--sort", "speed"); err == nil {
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
	// The coding bar's scale is fixed, 0–100.
	score := func(v float64) *float64 { return &v }
	for _, tc := range []struct {
		s    *float64
		want string
	}{
		{score(68.2), "██████▉░░░ 68.2%"},
		{score(0), "░░░░░░░░░░ 0.0%"},
		{score(100), "██████████ 100.0%"},
		{nil, "not tested"},
	} {
		if got := codingBar(tc.s, true); got != tc.want {
			t.Errorf("codingBar(%v) = %q, want %q", tc.s, got, tc.want)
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

// The committed coding scores name every model the boxes show, so that a new
// model isn't "not tested" because someone forgot it, and no other.
func TestCommittedCodingCoversTheCatalog(t *testing.T) {
	cat, err := models.Load()
	if err != nil {
		t.Fatal(err)
	}
	c, err := results.NewestCoding()
	if err != nil || c == nil {
		t.Fatalf("coding scores: %v, %v", c, err)
	}
	shown := map[string]bool{}
	for name := range cat.Fallbacks {
		shown[name] = true
	}
	for _, m := range cat.Models {
		if m.Tier == catalog.TierBudget || m.Tier == catalog.TierPremium || m.Tier == catalog.TierTeam {
			shown[m.Family] = true
		}
	}
	for name := range shown {
		if _, ok := c.Models[name]; !ok {
			t.Errorf("%s has no entry: add its score, or null when it hasn't been run", name)
		}
	}
	for name := range c.Models {
		if _, ok := cat.Retired[name]; ok {
			continue // scored before AWS retired it
		}
		if !shown[name] {
			t.Errorf("%s isn't a model the boxes show", name)
		}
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
