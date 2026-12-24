package main

import (
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/momoElbn/vramless/internal/catalog"
	"github.com/momoElbn/vramless/internal/ui"
)

const budgetModel = "qwen4-35b-budget-1m"

// When AWS has no Spot capacity, the choice is --on-capacity, else a question
// on a terminal, else waiting (#23).
func TestCapacityChoice(t *testing.T) {
	h := newHarness(t)
	cat, err := h.load()
	if err != nil {
		t.Fatal(err)
	}
	d := deployment{catalog: cat}
	d.model.Tier = catalog.TierBudget
	out := &strings.Builder{}
	u := ui.New(out, ui.Env{})
	choose := func(terminal bool, stdin string, o upOptions, d deployment) (string, string) {
		env := h.env
		env.terminal = func(io.Reader) bool { return terminal }
		got, err := capacityChoice(t.Context(), u, env, h.cloud.Clients(), strings.NewReader(stdin), out, o, d)()
		if err != nil {
			t.Fatal(err)
		}
		return got, out.String()
	}
	if got, _ := choose(false, "", upOptions{}, d); got != "wait" {
		t.Errorf("no terminal: %q, want wait", got)
	}
	if got, _ := choose(true, "", upOptions{yes: true}, d); got != "wait" {
		t.Errorf("--yes: %q, want wait", got)
	}
	for _, flag := range []string{"wait", "premium", "stop"} {
		if got, _ := choose(false, "", upOptions{onCapacity: flag}, d); got != flag {
			t.Errorf("--on-capacity %s: %q", flag, got)
		}
	}
	if got, _ := choose(false, "", upOptions{onCapacity: "budget"}, d); got != "wait" {
		t.Errorf("budget for the budget tier: %q, want wait", got)
	}
	// One person's stack on the team model has nothing to switch to.
	other := deployment{catalog: cat}
	other.model.Tier = catalog.TierTeam
	if got, _ := choose(false, "", upOptions{onCapacity: "premium"}, other); got != "wait" {
		t.Errorf("premium for the team tier: %q, want wait", got)
	}
	// On a terminal, the questions are asked; Enter waits, 2 switches, 3 stops.
	got, shown := choose(true, "\n", upOptions{}, d)
	if got != "wait" || !strings.Contains(shown, "Try the premium tier") || !strings.Contains(shown, "Keep waiting") {
		t.Errorf("Enter: %q\n%s", got, shown)
	}
	if got, _ := choose(true, "2\n", upOptions{}, d); got != "premium" {
		t.Errorf("2: %q, want premium", got)
	}
	if got, _ := choose(true, "3\n", upOptions{}, d); got != "stop" {
		t.Errorf("3: %q, want stop", got)
	}
}

func TestAskOnCapacityTurnsTheChoiceIntoAnError(t *testing.T) {
	u := ui.New(io.Discard, ui.Env{})
	ask := func(choice string) error {
		return askOnCapacity(u, deployment{onCapacity: func() (string, error) { return choice, nil }})
	}
	if err := ask("wait"); err != nil {
		t.Errorf("wait: %v", err)
	}
	h := newHarness(t)
	cat, err := h.load()
	if err != nil {
		t.Fatal(err)
	}
	var sw errSwitchTier
	if err := askOnCapacity(u, deployment{catalog: cat, onCapacity: func() (string, error) { return "premium", nil }}); !errors.As(err, &sw) || sw.model != "qwen4-35b-premium-1m" {
		t.Errorf("premium: %v", err)
	}
	if err := ask("stop"); !errors.Is(err, errStopWaiting) {
		t.Errorf("stop: %v", err)
	}
	if err := askOnCapacity(u, deployment{}); err != nil {
		t.Errorf("no choice wired: %v", err)
	}
}

func TestUpRejectsAnUnknownOnCapacity(t *testing.T) {
	h := newHarness(t)
	if out, err := h.up("--model", "dev-tiny", "--on-capacity", "pray", "--yes"); err == nil || !strings.Contains(err.Error(), "wait, budget, premium or stop") {
		t.Errorf("%v\n%s", err, out)
	}
}
