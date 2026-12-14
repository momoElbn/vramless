package models

import (
	"errors"
	"io/fs"
	"os"
	"slices"
	"strconv"
	"testing"

	"go.yaml.in/yaml/v3"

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

// TestDevTinyContextMatchesTheLocalBackend keeps the three places that size
// dev-tiny in step. opencode is told the catalog's context, so the server it
// reaches, deployed or local, has to be started with that much.
func TestDevTinyContextMatchesTheLocalBackend(t *testing.T) {
	c, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	var tiny catalog.Model
	for _, m := range c.Models {
		if m.ID == "dev-tiny" {
			tiny = m
		}
	}
	if tiny.Context == 0 {
		t.Fatal("dev-tiny has no context: opencode would ask for more than the server has")
	}
	want := strconv.Itoa(tiny.Context)

	data, err := os.ReadFile("../deploy/dev/docker-compose.yml")
	if err != nil {
		t.Fatal(err)
	}
	var compose struct {
		Services map[string]struct {
			Command []string `yaml:"command"`
		} `yaml:"services"`
	}
	if err := yaml.Unmarshal(data, &compose); err != nil {
		t.Fatalf("docker-compose.yml: %v", err)
	}
	for name, args := range map[string][]string{
		"the catalog's vllm_args": tiny.VLLMArgs,
		"docker-compose.yml":      compose.Services["vllm"].Command,
	} {
		i := slices.Index(args, "--max-model-len")
		if i < 0 || i+1 >= len(args) || args[i+1] != want {
			t.Errorf("%s: want --max-model-len %s, got %q", name, want, args)
		}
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
