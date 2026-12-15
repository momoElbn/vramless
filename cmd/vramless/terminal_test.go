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

	"github.com/momoElbn/vramless/internal/ui"
	"github.com/momoElbn/vramless/internal/ui/uitest"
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
