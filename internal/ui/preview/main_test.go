package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/momoElbn/vramless/internal/ui"
	"github.com/momoElbn/vramless/internal/ui/uitest"
)

func TestPreview(t *testing.T) {
	var out bytes.Buffer
	run(ui.New(&out, ui.Env{Terminal: true, UTF8: true, Width: 100}), func(int) {}, 0)
	got := strings.Join(uitest.Screen(out.String()), "\n")
	for _, want := range []string{"██╗", "╭─ Model", "╭─ Plan agent", "╭─ Fallback", "✓ Account ready", "✓ Instance started  Spot $0.37–$2.20/h", "✓ Model ready", "Opening opencode"} {
		if !strings.Contains(got, want) {
			t.Errorf("the preview lacks %q:\n%s", want, got)
		}
	}
}
