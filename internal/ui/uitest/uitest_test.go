package uitest

import (
	"slices"
	"testing"
)

func TestScreen(t *testing.T) {
	got := Screen("\r\x1b[K⠋ one\r\x1b[K✓ \x1b[2mdone\x1b[0m\nkeep\rK\n  tail")
	want := []string{"✓ done", "Keep", "  tail"}
	if !slices.Equal(got, want) {
		t.Errorf("Screen = %q, want %q", got, want)
	}
}
