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
	cmd := newModelsCmd(func() (*catalog.Catalog, error) { return c, nil }, nil, cloudEnv{})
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

func (h *harness) models(scores scoresLoader, args ...string) string {
	h.t.Helper()
	out, err := h.run(newModelsCmd(models.Load, scores, h.env), "", args...)
	if err != nil {
		h.t.Fatalf("models: %v\n%s", err, out)
	}
	return out
}

// TestModelsBoxes pins the three boxes: with scores (and a model the
// source hasn't scored), without any score file, and without AWS.
func TestModelsBoxes(t *testing.T) {
	h := newHarness(t)
	h.withPrices()
	golden(t, "models_scored.golden.txt", h.models(madeUpScores))

	none := func() (*results.Frontier, error) { return nil, nil }
	out := h.models(none)
	contains(t, out, "AA index: no score yet", "not scored")

	h.env.aws = func(context.Context, string) (*awsx.Clients, error) { return nil, errors.New("no credentials") }
	golden(t, "models_no_aws.golden.txt", h.models(madeUpScores))
}

func TestModelsJSONAndRouting(t *testing.T) {
	h := newHarness(t)
	h.withPrices()
	writeConfig(t, h.home, "stacks:\n  dev:\n    model: dev-tiny\n    routing: country\n")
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
	h.cloud.Errors["GetInferenceProfile"] = errors.New("ThrottlingException")
	out := h.models(madeUpScores)
	if strings.Contains(out, "any Region") || !strings.Contains(out, "unknown") {
		t.Errorf("an unread profile:\n%s", out)
	}
}
