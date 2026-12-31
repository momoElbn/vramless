package shipping

import (
	"crypto/sha256"
	"fmt"
	"maps"
	"slices"
	"testing"
)

func TestNorwayExpress(t *testing.T) {
	for grams, want := range map[int]int{10000: 8900, 10001: 10450, 20000: 10450, 20001: 16300} {
		if got := NorwayExpress(grams); got != want {
			t.Errorf("NorwayExpress(%d) = %d, want %d", grams, got, want)
		}
	}
}

func TestEveryOtherPrice(t *testing.T) {
	h := sha256.New()
	for _, name := range slices.Sorted(maps.Keys(Rates)) {
		for _, grams := range []int{1, 500, 501, 1000, 1001, 2000, 2001, 5000, 5001, 10000, 10001, 20000, 20001} {
			fmt.Fprintf(h, "%s %d %d\n", name, grams, Rates[name](grams))
		}
	}
	if got := fmt.Sprintf("%x", h.Sum(nil)); got != "15ac921c9d6c8732ea2c5afc5153189ed9e9aa9d2754d373a4d176d14262958f" {
		t.Error("another price changed too")
	}
}
