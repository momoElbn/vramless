package main

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/momoElbn/vramless/internal/meter"
	"github.com/momoElbn/vramless/internal/ui"
	"github.com/momoElbn/vramless/internal/ui/uitest"
	"github.com/momoElbn/vramless/models"
)

// onATerminal makes the commands draw the compact view, as on a UTF-8
// terminal without colour.
func (h *harness) onATerminal() {
	h.env.screen = func(io.Writer) ui.Env { return ui.Env{Terminal: true, UTF8: true, Width: 100} }
}

// seen is what a person sees at the end. Paths and the version change from
// one run to the next, so they are written as placeholders.
func seen(t *testing.T, h *harness, out string) string {
	t.Helper()
	s := strings.Join(uitest.Screen(out), "\n") + "\n"
	s = strings.ReplaceAll(s, h.home, "~")
	// A path under it is written with the separators the golden files use.
	s = regexp.MustCompile(`~[^\s)]*`).ReplaceAllStringFunc(s, func(p string) string { return filepath.ToSlash(p) })
	return regexp.MustCompile(`(?m)^ +Big models.*$`).ReplaceAllString(s, "  <tagline>")
}

func TestInitOnATerminal(t *testing.T) {
	h := newHarness(t)
	h.onATerminal()
	out, err := h.init("", "--yes", "--fallback", "off", "--idle-timeout", "20m")
	if err != nil {
		t.Fatalf("init: %v\n%s", err, out)
	}
	golden(t, "init_terminal.golden.txt", seen(t, h, out))
}

func TestDownOnATerminal(t *testing.T) {
	h := newHarness(t)
	h.mustUp("--model", "dev-tiny", "--yes", "--no-code")
	h.onATerminal()
	golden(t, "down_terminal.golden.txt", seen(t, h, h.mustDown()))
	golden(t, "down_remove_terminal.golden.txt", seen(t, h, h.mustDown("--remove", "--yes")))
}

func TestStatusOnATerminal(t *testing.T) {
	h := newHarness(t)
	h.onATerminal()
	writeConfig(t, h.home, "stacks:\n  dev:\n    model: dev-tiny\n")
	golden(t, "status_terminal.golden.txt", seen(t, h, h.status()))
}

// Hybrid mode (Phase 10B): the plan agent's model, and today's hybrid
// requests apart from the fallback's, on the same day.
func TestStatusWithHybridOnATerminal(t *testing.T) {
	h := newHarness(t)
	h.onATerminal()
	writeConfig(t, h.home, "stacks:\n  dev:\n    model: dev-tiny\n    hybrid: kimi-k3.1\n")
	store, err := meter.OpenSQLite(filepath.Join(h.home, ".vramless", "usage.db"))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	for _, r := range []meter.Request{
		{TS: now, Stack: "dev", Model: "vramless/dev-tiny", Backend: meter.BackendBedrock, Status: 200, Duration: time.Second,
			PromptTokens: 1_000_000, CompletionTokens: 100_000, FallbackReason: "cold", FrontierModel: "ergo"},
		{TS: now, Stack: "dev", Model: "vramless/kimi-k3.1", Backend: meter.BackendBedrock, Status: 200, Duration: time.Second,
			PromptTokens: 200_000, CompletionTokens: 20_000, FrontierModel: "kimi-k3.1"},
		{TS: now, Stack: "dev", Model: "vramless/kimi-k3.1", Backend: meter.BackendBedrock, Status: 200, Duration: time.Second,
			PromptTokens: 100_000, CompletionTokens: 10_000, FrontierModel: "kimi-k3.1"},
	} {
		if err := store.Record(t.Context(), r); err != nil {
			t.Fatal(err)
		}
	}
	_ = store.Close()
	out := seen(t, h, h.status())
	golden(t, "status_hybrid_terminal.golden.txt", out)
	contains(t, out, "Plan agent  Kimi K3.1 · Bedrock · US", "3 requests · 1 from the fallback (cold 1)",
		"Planning    2 requests · 300,000 tokens in, 30,000 out · $")
	if strings.Contains(out, "us.moonshotai") {
		t.Errorf("the compact status names the inference profile:\n%s", out)
	}
}

// What was run on 2026-12-15: removing twice, then purging, said nothing on
// a terminal, and the next up didn't greet a stack it set up again.
func TestRemoveAndPurgeOnATerminal(t *testing.T) {
	h := newHarness(t)
	h.mustUp("--model", "dev-tiny", "--yes", "--no-code")
	h.onATerminal()
	contains(t, seen(t, h, h.mustDown("--remove", "--yes")), "✓ AWS setup deleted")
	if _, err := os.Stat(filepath.Join(h.home, ".vramless/stacks/dev/terraform.tfstate")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the emptied Terraform state is still there: %v", err)
	}
	contains(t, seen(t, h, h.mustDown("--remove", "--yes")), "Nothing to delete: stack dev isn't set up in ca-central-1.")
	purged := seen(t, h, h.mustDown("--purge", "--yes"))
	contains(t, purged, "✓ Weights bucket deleted")
	if strings.Contains(purged, "Nothing to delete") || strings.Contains(purged, "bucket stays") {
		t.Errorf("purge says:\n%s", purged)
	}
	if got := seen(t, h, h.mustUp("--yes", "--no-code")); !strings.Contains(got, "██╗") {
		t.Errorf("setting the stack up again doesn't greet it:\n%s", got)
	}
}

// On a terminal, models starts with the headline (a blank line above it),
// and each Frontier row with its circle, which the box measures two cells
// wide.
func TestModelsOnATerminal(t *testing.T) {
	h := newHarness(t)
	// Wide enough for the Frontier table: a narrower terminal wraps it.
	h.env.screen = func(io.Writer) ui.Env { return ui.Env{Terminal: true, UTF8: true, Width: 220} }
	h.withPrices()
	writeConfig(t, h.home, "stacks:\n  dev:\n    model: dev-tiny\n")
	h.cloud.Quotas["L-B37A8021"] = 0 // Kimi K3.1's: red
	out := seen(t, h, h.models(madeUpScores, "--provider", "bedrock"))
	golden(t, "models_terminal.golden.txt", out)
	if !strings.HasPrefix(out, "\n") {
		t.Errorf("no blank line above the headline:\n%s", out)
	}
	contains(t, out, "🟢 Amazon Ergo 1.0 (ergo, default)", "🔴 Kimi K3.1 (kimi-k3.1)", "needs a quota increase",
		"🟢 works on a new AWS account as it is", "🔴 needs a request to AWS first", "Sources: Terminal-Bench 4.1 by Artificial Analysis")
}

// `up --budget --hybrid` opens with the headline and one card each for the
// model, the plan agent and the fallback, side by side (#23).
func TestUpCardsOnATerminal(t *testing.T) {
	h := newHarness(t)
	h.load = models.Load // the shipped catalog: the budget model is pinned there
	h.withPrices()
	h.env.screen = func(io.Writer) ui.Env { return ui.Env{Terminal: true, UTF8: true, Width: 100} }
	out, err := h.up("--tier", "budget", "--hybrid", "ergo", "--dry-run", "--yes")
	if err != nil {
		t.Fatalf("up: %v\n%s", err, out)
	}
	got := seen(t, h, out)
	golden(t, "up_cards_terminal.golden.txt", got)
	for _, want := range []string{"╭─ Model", "qwen4-35b-budget", "1M context · 4-bit IQ4_XS", "Strata", "╭─ Plan agent", "Amazon Ergo 1.0", "╭─ Fallback"} {
		if !strings.Contains(got, want) {
			t.Errorf("the cards lack %q:\n%s", want, got)
		}
	}
}
