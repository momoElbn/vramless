package main

import (
	"bytes"
	"context"
	"io"
	"strings"
	"testing"

	"github.com/momoElbn/vramless/internal/version"
)

func TestRunPrintsVersion(t *testing.T) {
	var out bytes.Buffer
	if err := run(context.Background(), []string{"version"}, func(string) string { return "" }, &out, io.Discard); err != nil {
		t.Fatalf("run: %v", err)
	}
	want := "vramless-agent " + version.Get().String() + "\n"
	if got := out.String(); got != want {
		t.Errorf("run printed %q, want %q", got, want)
	}
}

func TestRunRefusesToStart(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
		want string
	}{
		{"unknown argument", []string{"--help"}, "unknown arguments"},
		{"no environment", nil, "VRAMLESS_STACK is not set"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := run(context.Background(), tc.args, func(string) string { return "" }, io.Discard, io.Discard)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("run: %v, want an error saying %q", err, tc.want)
			}
		})
	}
}
