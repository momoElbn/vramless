package ui

import (
	"bytes"
	"context"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var update = flag.Bool("update", false, "rewrite the golden files")

// golden compares got with testdata/name; -update rewrites it.
func golden(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join("testdata", name)
	if *update {
		if err := os.WriteFile(path, []byte(got), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	// A checkout may convert line endings.
	if w := strings.ReplaceAll(string(want), "\r\n", "\n"); got != w {
		t.Errorf("%s differs; run go test ./internal/ui -update\ngot:\n%s", path, got)
	}
}

func headline(env Env) string {
	var out bytes.Buffer
	New(&out, env).Headline("v0.1.0")
	return out.String()
}

func TestHeadlineBanner(t *testing.T) {
	got := headline(Env{Terminal: true, Width: 100, UTF8: true})
	golden(t, "headline-banner.golden", got)
	if strings.Contains(got, "\x1b") {
		t.Error("colour codes without colour")
	}
	lines := strings.Split(strings.TrimRight(got, "\n"), "\n")
	if len(lines) != 7 {
		t.Fatalf("%d lines, want the banner's 6 and the tagline", len(lines))
	}
	for _, l := range lines {
		if n := len([]rune(l)); n > bannerWidth {
			t.Errorf("%q is %d columns, the banner is %d", l, n, bannerWidth)
		}
	}
	if !strings.HasSuffix(lines[6], "v0.1.0") || len([]rune(lines[6])) != bannerWidth {
		t.Errorf("the version should end at the banner's right edge: %q", lines[6])
	}
}

func TestHeadlinePlainFallback(t *testing.T) {
	for name, env := range map[string]Env{
		"a narrow terminal": {Terminal: true, Width: bannerWidth - 1, UTF8: true},
		"an unknown width":  {Terminal: true, UTF8: true},
		"a non-UTF-8 one":   {Terminal: true, Width: 200},
	} {
		t.Run(name, func(t *testing.T) {
			golden(t, "headline-plain.golden", headline(env))
		})
	}
}

func TestHeadlineIsNeverWrittenToAPipe(t *testing.T) {
	if got := headline(Env{Width: 200, UTF8: true, Colour: TrueColour}); got != "" {
		t.Errorf("a pipe got %q", got)
	}
}

func TestHeadlineIsTheAccentColour(t *testing.T) {
	got := headline(Env{Terminal: true, Width: 100, UTF8: true, Colour: TrueColour})
	if !strings.HasPrefix(got, "\x1b[38;2;31;111;235m") || strings.Count(got, "\x1b[0m") != 7 {
		t.Errorf("the banner isn't #1F6FEB on every line: %q", got[:60])
	}
}

func TestAccentLevels(t *testing.T) {
	for _, tc := range []struct {
		c    Colour
		want string
	}{
		{NoColour, ""},
		{TrueColour, "\x1b[38;2;31;111;235m"},
		{ANSI256, "\x1b[38;5;26m"}, // #005fd7, the cube's nearest blue
		{ANSI16, "\x1b[94m"},       // bright blue
	} {
		if got := accentCode(tc.c); got != tc.want {
			t.Errorf("accentCode(%d) = %q, want %q", tc.c, got, tc.want)
		}
	}
	if got := New(&bytes.Buffer{}, Env{}).Accent("x"); got != "x" {
		t.Errorf("Accent without colour = %q", got)
	}
}

func TestDetect(t *testing.T) {
	env := func(kv ...string) func(string) string {
		m := map[string]string{}
		for ; len(kv) >= 2; kv = kv[2:] {
			m[kv[0]] = kv[1]
		}
		return func(k string) string { return m[k] }
	}
	if got := Detect(&bytes.Buffer{}, env("COLORTERM", "truecolor")); got != (Env{}) {
		t.Errorf("a buffer is a terminal: %+v", got)
	}
	for _, tc := range []struct {
		name string
		env  func(string) string
		want Colour
	}{
		{"truecolor", env("COLORTERM", "truecolor", "TERM", "xterm"), TrueColour},
		{"24bit", env("COLORTERM", "24bit"), TrueColour},
		{"256", env("TERM", "xterm-256color"), ANSI256},
		{"plain xterm", env("TERM", "xterm"), ANSI16},
		{"NO_COLOR wins", env("NO_COLOR", "1", "COLORTERM", "truecolor"), NoColour},
		{"dumb", env("TERM", "dumb"), NoColour},
	} {
		if got := colourLevel(tc.env); got != tc.want {
			t.Errorf("%s: colour = %d, want %d", tc.name, got, tc.want)
		}
	}
	for _, tc := range []struct {
		name string
		env  func(string) string
		want bool
	}{
		{"LANG utf8", env("LANG", "en_CA.UTF-8"), true},
		{"lower case", env("LANG", "C.utf8"), true},
		{"LC_ALL beats LANG", env("LC_ALL", "C", "LANG", "en_CA.UTF-8"), false},
		{"none", env(), false},
		{"latin-1", env("LANG", "fr_CA.ISO-8859-1"), false},
	} {
		if got := isUTF8(tc.env); got != tc.want {
			t.Errorf("%s: UTF-8 = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestResultLines(t *testing.T) {
	run := func(env Env) string {
		var out bytes.Buffer
		u := New(&out, env)
		u.Pass("AWS credentials", "account ********3452")
		u.Warn("Spot quota", "could not be checked", "look at the console")
		u.Fail("instance types", "none offered", "use another region")
		return out.String()
	}
	// A pipe and a plain terminal print what the commands always printed.
	plain := "  ok    AWS credentials: account ********3452\n" +
		"  warn  Spot quota: could not be checked\n        look at the console\n" +
		"  FAIL  instance types: none offered\n        Fix: use another region\n"
	for name, env := range map[string]Env{"a pipe": {}, "a non-UTF-8 terminal": {Terminal: true}} {
		if got := run(env); got != plain {
			t.Errorf("%s:\n%s", name, got)
		}
	}
	golden(t, "results-utf8.golden", run(Env{Terminal: true, UTF8: true}))
	if got := run(Env{Terminal: true, UTF8: true, Colour: TrueColour}); !strings.Contains(got, "\x1b[38;2;31;111;235m✓") {
		t.Errorf("the check mark isn't the accent colour: %q", got)
	}
}

func TestSpinOnAPipeIsTwoLines(t *testing.T) {
	var out bytes.Buffer
	done := New(&out, Env{}).Spin("Creating the AWS setup; this takes a few minutes...")
	done("The AWS setup is up to date.")
	if want := "Creating the AWS setup; this takes a few minutes...\nThe AWS setup is up to date.\n"; out.String() != want {
		t.Errorf("out = %q", out.String())
	}
}

func TestSpinOnATerminalEndsWithAMark(t *testing.T) {
	var out syncBuffer
	done := New(&out, Env{Terminal: true, UTF8: true}).Spin("Waiting")
	time.Sleep(250 * time.Millisecond)
	done("Done")
	done("again") // a second call changes nothing
	got := out.String()
	if !strings.Contains(got, "\r⠋ Waiting") || !strings.HasSuffix(got, "\r✓ Done\x1b[K\n") || strings.Contains(got, "again") {
		t.Errorf("out = %q", got)
	}
}

func TestSize(t *testing.T) {
	for n, want := range map[int64]string{
		0: "0 B", 1023: "1023 B", 1024: "1.0 KiB", 1536: "1.5 KiB", 5 << 20: "5.0 MiB", 3 << 30: "3.0 GiB", 35 << 30: "35.0 GiB",
	} {
		if got := Size(n); got != want {
			t.Errorf("Size(%d) = %q, want %q", n, got, want)
		}
	}
}

func TestBarWithoutATerminalPrintsALineForEachTenth(t *testing.T) {
	var out bytes.Buffer
	b := NewBar(&out, Env{}, time.Now, "copying the weights")
	for _, done := range []int64{0, 5, 9, 10, 14, 55, 100, 100} {
		b.Update(done, 100)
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
	b.Finish()
	if strings.HasSuffix(out.String(), "\n\n") {
		t.Error("Finish ended a line that wasn't open")
	}
}

func TestBarOnATerminalRedrawsOneLine(t *testing.T) {
	var out bytes.Buffer
	now := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	b := NewBar(&out, Env{Terminal: true}, func() time.Time { return now }, "copying the weights")

	b.Update(0, 100<<20)
	if got := out.String(); !strings.HasPrefix(got, "\r  Copying the weights [>") || !strings.Contains(got, "  0%  0 B of 100.0 MiB") || strings.Contains(got, "left") {
		t.Errorf("first frame = %q: want an empty bar and no time left yet", got)
	}
	out.Reset()

	now = now.Add(20 * time.Second)
	b.Update(50<<20, 100<<20)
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

	b.Update(100<<20, 100<<20)
	if got := out.String(); !strings.Contains(got, "[========================] 100%") || strings.Contains(got, "left") {
		t.Errorf("last frame = %q: want a full bar and nothing left", got)
	}
	out.Reset()

	b.Finish()
	b.Finish()
	if out.String() != "\n" {
		t.Errorf("Finish wrote %q, want one newline to end the bar's line", out.String())
	}
}

func TestBarIgnoresWhatMakesNoSense(t *testing.T) {
	var out bytes.Buffer
	b := NewBar(&out, Env{}, time.Now, "copying the weights")
	b.Update(5, 0)
	b.Update(500, 100) // more than the total: shown as done
	b.Update(-5, 100)
	if got := out.String(); !strings.Contains(got, "100% (100 B of 100 B)") || strings.Contains(got, "-") {
		t.Errorf("out = %q", got)
	}
}

func TestLinePrompter(t *testing.T) {
	ctx := context.Background()
	run := func(input string, f func(p Prompter)) string {
		var out bytes.Buffer
		f(NewLinePrompter(strings.NewReader(input), &out))
		return out.String()
	}
	run("y\nYES\nn\n\n\n", func(p Prompter) {
		for i, want := range []bool{true, true, false, false, true} {
			def := i == 4
			if got, err := p.Confirm(ctx, "Go?", def); err != nil || got != want {
				t.Errorf("answer %d = %v, %v, want %v", i, got, err, want)
			}
		}
	})
	if got := run("", func(p Prompter) {
		if ok, err := p.Confirm(ctx, "Go?", true); ok || err != nil {
			t.Errorf("the input ended: %v, %v, want a no", ok, err)
		}
	}); got != "Go? [Y/n] " {
		t.Errorf("question = %q", got)
	}

	opts := []Option{{"Qwen4", "qwen4-35b"}, {"Tiny", "dev-tiny"}}
	run("2\n\n9\nx\n1\n", func(p Prompter) {
		for i, want := range []string{"dev-tiny", "qwen4-35b", "qwen4-35b"} {
			if got, err := p.Select(ctx, "Model", opts, "qwen4-35b"); err != nil || got != want {
				t.Errorf("selection %d = %q, %v, want %q", i, got, err, want)
			}
		}
	})
	if got := run("5\n", func(p Prompter) {
		if _, err := p.Select(ctx, "Model", opts, "qwen4-35b"); err == nil {
			t.Error("a Select kept asking after the input ended without an answer")
		}
	}); !strings.Contains(got, "Type a number from 1 to 2.") || !strings.Contains(got, " * 1. Qwen4") {
		t.Errorf("out = %q", got)
	}

	notEmpty := func(s string) error {
		if s == "" {
			return os.ErrInvalid
		}
		return nil
	}
	run("\nabc\n", func(p Prompter) {
		if got, err := p.Input(ctx, "Timeout", "", notEmpty); err != nil || got != "abc" {
			t.Errorf("input = %q, %v", got, err)
		}
	})
	run("\n", func(p Prompter) {
		if got, err := p.Input(ctx, "Timeout", "15m", nil); err != nil || got != "15m" {
			t.Errorf("input = %q, %v, want the default", got, err)
		}
	})
}

// syncBuffer is a buffer the spinner's goroutine and the test can share.
type syncBuffer struct {
	mu  chan struct{}
	buf bytes.Buffer
}

func (b *syncBuffer) lock() func() {
	if b.mu == nil {
		b.mu = make(chan struct{}, 1)
	}
	b.mu <- struct{}{}
	return func() { <-b.mu }
}

func (b *syncBuffer) Write(p []byte) (int, error) { defer b.lock()(); return b.buf.Write(p) }
func (b *syncBuffer) String() string              { defer b.lock()(); return b.buf.String() }
