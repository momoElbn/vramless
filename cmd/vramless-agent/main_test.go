package main

import (
	"bytes"
	"testing"

	"github.com/momoElbn/vramless/internal/version"
)

func TestRunPrintsVersion(t *testing.T) {
	var out bytes.Buffer
	if err := run(&out); err != nil {
		t.Fatalf("run: %v", err)
	}
	want := "vramless-agent " + version.Get().String() + "\n"
	if got := out.String(); got != want {
		t.Errorf("run printed %q, want %q", got, want)
	}
}
