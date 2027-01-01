package models

import (
	"slices"
	"strings"
	"testing"

	"github.com/momoElbn/vramless/internal/catalog"
)

// Every GPU model a tier offers reads pictures (D59), and Strata's have their
// picture reader among the files copied to the instance. Mistral 5 Nano's is
// Strata's own, from another repository: Strata fetches it at each start (D102).
func TestTierModelsReadImages(t *testing.T) {
	t.Parallel()
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range c.Models {
		if !m.Enabled() || m.Tier == catalog.TierTrial {
			continue
		}
		if !m.ReadsImages(m.Args) {
			t.Errorf("%s doesn't read images", m.ID)
		}
		if m.ReadsImages([]string{"--language-model-only"}) || m.ReadsImages([]string{"VISION=off"}) {
			t.Errorf("%s: a GPU started without the picture reader can't", m.ID)
		}
		if m.EngineName() == catalog.EngineStrata && m.Family != "mistral-5-nano" && !slices.ContainsFunc(m.Files, func(f string) bool { return strings.Contains(f, "mmproj") }) {
			t.Errorf("%s: no picture reader among its files", m.ID)
		}
	}
}
