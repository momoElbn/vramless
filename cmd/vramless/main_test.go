package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/momoElbn/vramless/internal/version"
)

func execute(t *testing.T, args ...string) (string, error) {
	t.Helper()
	cmd := newRootCmd()
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs(args)
	err := cmd.Execute()
	return out.String(), err
}

func TestVersionCommand(t *testing.T) {
	out, err := execute(t, "version")
	if err != nil {
		t.Fatalf("version: %v", err)
	}
	want := "vramless " + version.Get().String() + "\n"
	if out != want {
		t.Errorf("version printed %q, want %q", out, want)
	}
}

func TestVersionFlag(t *testing.T) {
	out, err := execute(t, "--version")
	if err != nil {
		t.Fatalf("--version: %v", err)
	}
	if !strings.Contains(out, version.Get().String()) {
		t.Errorf("--version printed %q, want it to contain %q", out, version.Get().String())
	}
}

func TestVersionRejectsArgs(t *testing.T) {
	if _, err := execute(t, "version", "extra"); err == nil {
		t.Error("version with an argument: want an error, got nil")
	}
}

func TestUnknownCommand(t *testing.T) {
	if _, err := execute(t, "no-such-command"); err == nil {
		t.Error("unknown command: want an error, got nil")
	}
}
