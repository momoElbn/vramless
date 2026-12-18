package main

import (
	"strings"
	"testing"

	"github.com/momoElbn/vramless/internal/config"
	"github.com/momoElbn/vramless/models"
)

// Kimi K3.1's Bedrock card states a context but no maximum output, so
// opencode got no limit for it and used its own default. A person who sets
// context has to say max_output too, and can only go down from the model's own
// context.
func TestStackLimitsReplaceTheCatalogsForAFrontierModel(t *testing.T) {
	cat, err := models.Load()
	if err != nil {
		t.Fatal(err)
	}
	kimi, ergo := cat.Fallbacks["kimi-k3.1"], cat.Fallbacks["ergo"]
	if kimi.Context == 0 || kimi.MaxOutput != 0 || ergo.Context == 0 || ergo.MaxOutput == 0 {
		t.Fatalf("the catalog changed under this test: kimi %d/%d, ergo %d/%d", kimi.Context, kimi.MaxOutput, ergo.Context, ergo.MaxOutput)
	}
	for name, tc := range map[string]struct {
		model            string
		ctx, out         int
		wantCtx, wantOut int
		wantErr          string
	}{
		"none set":                             {"ergo", 0, 0, ergo.Context, ergo.MaxOutput, ""},
		"lower the context":                    {"ergo", 200000, 0, 200000, ergo.MaxOutput, ""},
		"both, for a model with no max_output": {"kimi-k3.1", 256000, 32768, 256000, 32768, ""},
		"the model's own context":              {"kimi-k3.1", kimi.Context, 32768, kimi.Context, 32768, ""},
		"above the model":                      {"kimi-k3.1", kimi.Context + 1, 32768, 0, 0, "is above Kimi K3.1's maximum"},
		"context without output for a model that has none": {"kimi-k3.1", 256000, 0, 0, 0, "set max_output too"},
		"output alone is below the catalog's context":      {"ergo", 0, 4096, ergo.Context, 4096, ""},
		"output as large as the context":                   {"ergo", 0, ergo.Context, 0, 0, "must be below context"},
	} {
		t.Run(name, func(t *testing.T) {
			fb := cat.Fallbacks[tc.model]
			stack := config.Defaults()
			stack.GPU, stack.Fallback = config.GPUOff, tc.model
			stack.Context, stack.MaxOutput = tc.ctx, tc.out
			got, err := withStackLimits(fb, &config.Config{}, stack)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("err = %v, want %q", err, tc.wantErr)
				}
				return
			}
			if err != nil || got.Context != tc.wantCtx || got.MaxOutput != tc.wantOut {
				t.Errorf("got %d/%d, %v; want %d/%d", got.Context, got.MaxOutput, err, tc.wantCtx, tc.wantOut)
			}
		})
	}
}

// The limits reach the block written into opencode's config, which is all they are for.
func TestStackLimitsReachOpencode(t *testing.T) {
	cat, err := models.Load()
	if err != nil {
		t.Fatal(err)
	}
	stack := config.Defaults()
	stack.GPU, stack.Fallback, stack.Provider = config.GPUOff, "kimi-k3.1", config.ProviderBedrock
	stack.Hybrid = config.HybridOff
	stack.Context, stack.MaxOutput = 256000, 32768
	cfg := &config.Config{}
	fb, route, _, via, err := resolveFallback(cat, cfg, stack)
	if err != nil {
		t.Fatal(err)
	}
	d := deployment{stackRef: stackRef{stack: stack, cfg: cfg}, catalog: cat, frontierOnly: true, frontier: fb, route: route, via: via}
	block := frontierOpencodeModel(d).JSON()
	if !strings.Contains(block, `"context": 256000`) || !strings.Contains(block, `"output": 32768`) {
		t.Errorf("opencode's block has no limit for the model:\n%s", block)
	}

	// Without the stack's limits Kimi K3.1 has none to send, as on 2026-12-18.
	stack.Context, stack.MaxOutput = 0, 0
	fb, _, _, _, err = resolveFallback(cat, cfg, stack)
	if err != nil {
		t.Fatal(err)
	}
	d.stack, d.frontier = stack, fb
	if block := frontierOpencodeModel(d).JSON(); strings.Contains(block, `"limit"`) {
		t.Errorf("the catalog has no max_output for Kimi K3.1, yet the block has a limit:\n%s", block)
	}
}
