package models

import (
	"errors"
	"io/fs"
	"maps"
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
	// Kimi K3.1 is the default frontier model (VRAMLESS.md, D19), reached
	// from ca-central-1 through its US profile.
	if got := c.DefaultFallback(); got != "kimi-k3.1" {
		t.Errorf("the default fallback is %q, want kimi-k3.1", got)
	}
	r, err := c.Fallbacks["kimi-k3.1"].Route("ca-central-1", catalog.RoutingAuto)
	if err != nil || r.ProfileID != "us.moonshotai.kimi-k3.1" || !r.Prices.Known() {
		t.Errorf("kimi-k3.1 from ca-central-1: %+v, %v; want its US profile, priced", r, err)
	}
	// Only Anthropic's models have a Canada profile.
	if got, want := c.HasProfile(catalog.GeoCanada), []string{"haiku", "sonnet"}; !slices.Equal(got, want) {
		t.Errorf("models with a Canada profile: %v, want %v", got, want)
	}
	// Every frontier model of the plan's Frontier box and the backups (D22),
	// each with its model card's context and at least one priced profile.
	want := []string{"ergo", "glm-5", "glm-5.4", "gpt-5.4", "gpt-6-luna", "gpt-6-sol", "gpt-6.1-sol", "gpt-6.1-terra",
		"gpt-6.3-astra", "grok-4.6", "grok-4.7", "haiku", "kimi-k2.5", "kimi-k3", "kimi-k3.1", "opus", "sonnet"}
	if got := slices.Sorted(maps.Keys(c.Fallbacks)); !slices.Equal(got, want) {
		t.Errorf("fallbacks = %v, want %v", got, want)
	}
	for name, f := range c.Fallbacks {
		priced := false
		for _, p := range f.Prices {
			priced = priced || p.Known()
		}
		if f.Context == 0 || !priced {
			t.Errorf("fallback %s: context %d, prices %v: want the card's context and a price", name, f.Context, f.Prices)
		}
	}
	// The backups: each reached from the default Region under routing auto,
	// and not reached under routing country.
	if got, want := c.Backups(), []string{"glm-5", "kimi-k2.5"}; !slices.Equal(got, want) {
		t.Errorf("backups = %v, want %v", got, want)
	}
	for _, name := range c.Backups() {
		f := c.Fallbacks[name]
		r, err := f.Route("ca-central-1", catalog.RoutingAuto)
		if err != nil || r.Region != "us-east-1" || r.ProfileID != f.BedrockModelID || !r.Prices.Known() {
			t.Errorf("backup %s from ca-central-1: route %+v, err %v; want on demand in us-east-1, priced", name, r, err)
		}
		if _, err := f.Route("ca-central-1", catalog.RoutingCountry); err == nil {
			t.Errorf("backup %s: routing country reached it from Canada", name)
		}
	}
	for _, m := range c.Models {
		if f := m.FallbackName(); f != "" && f != "kimi-k3.1" {
			t.Errorf("model %s falls back to %s, want the default kimi-k3.1", m.ID, f)
		}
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
		"the catalog's args": tiny.Args,
		"docker-compose.yml": compose.Services["vllm"].Command,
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
