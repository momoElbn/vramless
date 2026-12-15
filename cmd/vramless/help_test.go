package main

import (
	"strings"
	"testing"
)

func (h *harness) root(args ...string) (string, error) {
	h.t.Helper()
	return h.run(buildRoot(h.load, h.env), "", args...)
}

func TestBareVramlessBeforeInit(t *testing.T) {
	h := newHarness(t)
	out, err := h.root()
	if err != nil {
		t.Fatal(err)
	}
	golden(t, "bare_no_config.golden.txt", out)
	if strings.Contains(out, "█") || strings.Contains(out, "\x1b") {
		t.Errorf("a pipe got the banner or a colour:\n%q", out)
	}
}

func TestBareVramlessNextStepFollowsTheState(t *testing.T) {
	h := newHarness(t)
	writeConfig(t, h.home, "stacks:\n  dev:\n    model: dev-tiny\n")
	out, err := h.root()
	if err != nil {
		t.Fatal(err)
	}
	contains(t, out, "Next: vramless up   (create the stack in your AWS account and start a coding session)")

	// Once the stack exists, up still is the next step, and status is named.
	h.mustUp("--model", "dev-tiny", "--yes")
	out, err = h.root()
	if err != nil {
		t.Fatal(err)
	}
	contains(t, out, "Next: vramless up   (start a coding session; `vramless status` shows what is running)")
}

func TestHelpShowsFourCommands(t *testing.T) {
	h := newHarness(t)
	out, err := h.root("--help")
	if err != nil {
		t.Fatal(err)
	}
	golden(t, "help.golden.txt", out)
	section := out[strings.Index(out, "Available Commands:"):]
	section = section[:strings.Index(section, "\n\n")]
	var names []string
	for _, line := range strings.Split(section, "\n")[1:] {
		names = append(names, strings.Fields(line)[0])
	}
	if got := strings.Join(names, " "); got != "init up down status" {
		t.Errorf("--help lists %q, want the four everyday commands", got)
	}
}

func TestHelpAllListsTheHiddenCommands(t *testing.T) {
	h := newHarness(t)
	out, err := h.root("help", "--all")
	if err != nil {
		t.Fatal(err)
	}
	golden(t, "help_all.golden.txt", out)
	root := buildRoot(h.load, h.env)
	for _, c := range root.Commands() {
		if c.Name() == "help" || c.Name() == "completion" {
			continue
		}
		if !strings.Contains(out, "  "+c.Name()+" ") {
			t.Errorf("help --all leaves out %s", c.Name())
		}
	}
}

func TestHelpForOneCommand(t *testing.T) {
	h := newHarness(t)
	out, err := h.root("help", "init")
	if err != nil {
		t.Fatal(err)
	}
	contains(t, out, "--idle-timeout", "--fallback", "--yes")
	if _, err := h.root("help", "nope"); err == nil || !strings.Contains(err.Error(), "help --all") {
		t.Errorf("err = %v, want the way to list the commands", err)
	}
	// A hidden command is still reachable by name.
	if out, err := h.root("version"); err != nil || !strings.HasPrefix(out, "vramless ") {
		t.Errorf("version: %q, %v", out, err)
	}
}
