package models

import (
	"errors"
	"io/fs"
	"os"
	"testing"

	"github.com/momoElbn/vramless/internal/catalog"
)

// TestCatalogIsValid is the CI gate for models/catalog.yaml, including the
// rule that a stable model needs a results file in evals/results/.
func TestCatalogIsValid(t *testing.T) {
	c, err := catalog.Parse(catalogYAML)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if err := c.Validate(evalResults(t)); err != nil {
		t.Fatalf("Validate:\n%v", err)
	}
}

// TestCatalogContents pins what PLAN.md, Phase 1 asks the catalog to hold.
func TestCatalogContents(t *testing.T) {
	c, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	for _, id := range []string{"qwen4-35b", "qwen4-35b-budget", "dev-tiny"} {
		if !hasModel(c, id) {
			t.Errorf("model %s is missing", id)
		}
	}
	f, ok := c.Fallbacks["sonnet"]
	if !ok {
		t.Fatal("fallback sonnet is missing")
	}
	// The fallback must keep requests in Canada (VRAMLESS.md, D8).
	if f.Routing != catalog.RoutingGeo || f.Profiles[catalog.RoutingGeo] != "ca.anthropic.claude-sonnet-5-5" {
		t.Errorf("fallback sonnet routes through %s %q, want geo through the Canada profile", f.Routing, f.Profiles[f.Routing])
	}
}

// evalResults returns evals/results/ as a file system; an empty one if the
// directory doesn't exist yet.
func evalResults(t *testing.T) fs.FS {
	t.Helper()
	const dir = "../evals/results"
	if _, err := os.Stat(dir); errors.Is(err, fs.ErrNotExist) {
		return os.DirFS(t.TempDir())
	} else if err != nil {
		t.Fatal(err)
	}
	return os.DirFS(dir)
}

func hasModel(c *catalog.Catalog, id string) bool {
	for _, m := range c.Models {
		if m.ID == id {
			return true
		}
	}
	return false
}
