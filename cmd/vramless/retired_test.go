package main

import (
	"context"
	"strings"
	"testing"

	"github.com/momoElbn/vramless/internal/config"
	"github.com/momoElbn/vramless/internal/openrouter"
	"github.com/momoElbn/vramless/models"
)

// A config written before AWS retired a model still works (D36): its backups
// skip the model, and its past requests keep their price.
func TestRetiredBackupsAreSkipped(t *testing.T) {
	cat, err := models.Load()
	if err != nil {
		t.Fatal(err)
	}
	s := config.Defaults()
	s.Provider, s.Fallback = config.ProviderBedrock, "ergo"
	s.Backups = []string{"kimi-k2.5", "glm-5", "deepseek-v3.2"}
	bs, err := backupRoutes(cat, s)
	if err != nil || len(bs) != 1 || bs[0].Name != "deepseek-v3.2" {
		t.Errorf("backups = %+v, %v; want deepseek-v3.2 alone", bs, err)
	}
	p, err := frontierPrices(context.Background(), models.Load, &config.Config{}, s, openrouter.Client{})
	if err != nil || p.Backups["glm-5"].InPer1M != 1 || !p.Backups["kimi-k2.5"].Known() || !p.Backups["deepseek-v3.2"].Known() {
		t.Errorf("prices = %+v, %v", p.Backups, err)
	}
}

func TestRetiredModelsCannotBeChosen(t *testing.T) {
	const why = "AWS retires GLM 5 from Bedrock on 2027-04-25"
	h := newHarness(t)
	for _, flag := range []string{"--fallback", "--hybrid", "--backups"} {
		if out, err := h.init("", "--provider", "bedrock", flag, "glm-5", "--yes"); err == nil || !strings.Contains(err.Error(), why) {
			t.Errorf("init %s glm-5: %v\n%s", flag, err, out)
		}
	}

	// A stack that already uses one is told what to run.
	writeConfig(t, h.home, "stacks: {dev: {model: dev-tiny, fallback: glm-5}}\n")
	if out, err := h.up("--yes", "--no-code"); err == nil || !strings.Contains(err.Error(), why) || !strings.Contains(err.Error(), "`vramless up --fallback ergo`") {
		t.Errorf("up: %v\n%s", err, out)
	}
	if out, err := h.up("--yes", "--no-code", "--fallback", "ergo"); err != nil {
		t.Errorf("up --fallback ergo: %v\n%s", err, out)
	}

	// init moves it to the default.
	writeConfig(t, h.home, "stacks: {dev: {model: dev-tiny, fallback: glm-5, hybrid: glm-5}}\n")
	out, err := h.init("", "--yes")
	if err != nil {
		t.Fatalf("init: %v\n%s", err, out)
	}
	contains(t, out, why+": Amazon Ergo 1.0 takes its place")
	if s := h.config().Stacks["dev"]; s.Fallback != "ergo" || s.Hybrid != "ergo" {
		t.Errorf("fallback %s, hybrid %s", s.Fallback, s.Hybrid)
	}
}
