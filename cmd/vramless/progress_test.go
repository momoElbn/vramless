package main

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/momoElbn/vramless/internal/agent"
)

func TestSize(t *testing.T) {
	for n, want := range map[int64]string{
		0: "0 B", 1023: "1023 B", 1024: "1.0 KiB", 1536: "1.5 KiB", 5 << 20: "5.0 MiB", 3 << 30: "3.0 GiB", 35 << 30: "35.0 GiB",
	} {
		if got := size(n); got != want {
			t.Errorf("size(%d) = %q, want %q", n, got, want)
		}
	}
}

func TestBarWithoutATerminalPrintsALineForEachTenth(t *testing.T) {
	var out bytes.Buffer
	b := newWeightsBar(&out, time.Now)
	if b.tty {
		t.Fatal("a buffer is not a terminal")
	}
	for _, copied := range []int64{0, 5, 9, 10, 14, 55, 100, 100} {
		b.update(agent.Progress{Copied: copied, Total: 100})
	}
	want := []string{"0%", "10%", "55%", "100%"}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != len(want) {
		t.Fatalf("lines = %q, want one each for %v", lines, want)
	}
	for i, w := range want {
		if !strings.Contains(lines[i], "copying the weights: "+w+" (") {
			t.Errorf("line %d = %q, want %s", i, lines[i], w)
		}
	}
	b.finish()
	if strings.HasSuffix(out.String(), "\n\n") {
		t.Error("finish ended a line that wasn't open")
	}
}

func TestBarOnATerminalRedrawsOneLine(t *testing.T) {
	var out bytes.Buffer
	now := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	b := &weightsBar{out: &out, tty: true, now: func() time.Time { return now }, printed: -1}

	b.update(agent.Progress{Copied: 0, Total: 100 << 20})
	if got := out.String(); !strings.HasPrefix(got, "\r  Copying the weights [>") || !strings.Contains(got, "  0%  0 B of 100.0 MiB") || strings.Contains(got, "left") {
		t.Errorf("first frame = %q: want an empty bar and no time left yet", got)
	}
	out.Reset()

	now = now.Add(20 * time.Second)
	b.update(agent.Progress{Copied: 50 << 20, Total: 100 << 20})
	got := out.String()
	for _, want := range []string{"\r", "[============>", " 50%", "50.0 MiB of 100.0 MiB", "2.5 MiB/s", "~20s left", "\x1b[K"} {
		if !strings.Contains(got, want) {
			t.Errorf("frame = %q, want %q", got, want)
		}
	}
	if strings.Count(got, "\n") != 0 {
		t.Error("a frame ended the line")
	}
	out.Reset()

	b.update(agent.Progress{Copied: 100 << 20, Total: 100 << 20})
	if got := out.String(); !strings.Contains(got, "[========================] 100%") || strings.Contains(got, "left") {
		t.Errorf("last frame = %q: want a full bar and nothing left", got)
	}
	out.Reset()

	b.finish()
	b.finish()
	if out.String() != "\n" {
		t.Errorf("finish wrote %q, want one newline to end the bar's line", out.String())
	}
}

func TestBarIgnoresWhatMakesNoSense(t *testing.T) {
	var out bytes.Buffer
	b := newWeightsBar(&out, time.Now)
	b.update(agent.Progress{Copied: 5, Total: 0})
	b.update(agent.Progress{Copied: 500, Total: 100}) // more than the total: shown as done
	b.update(agent.Progress{Copied: -5, Total: 100})
	if got := out.String(); !strings.Contains(got, "100% (100 B of 100 B)") || strings.Contains(got, "-") {
		t.Errorf("out = %q", got)
	}
}
