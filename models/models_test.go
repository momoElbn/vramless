package models

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/momoElbn/vramless/evals"
	"github.com/momoElbn/vramless/internal/catalog"
)

// TestCatalogIsValid is the CI gate for models/catalog.yaml, including the
// rule that a stable model needs a passing results file in evals/results/.
func TestCatalogIsValid(t *testing.T) {
	c, err := catalog.Parse(catalogYAML)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	suite, err := evals.Version(evals.Files)
	if err != nil {
		t.Fatalf("suite version: %v", err)
	}
	if err := c.Validate(evalResults(t), suite); err != nil {
		t.Fatalf("Validate:\n%v", err)
	}
}

// TestCatalogContents pins what PLAN.md, Phase 1 asks the catalog to hold.
func TestCatalogContents(t *testing.T) {
	c, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	for _, id := range []string{"qwen4-35b-team-1m", "qwen4-35b-budget-1m", "dev-tiny"} {
		if !hasModel(c, id) {
			t.Errorf("model %s is missing", id)
		}
	}
	// Amazon Ergo 1.0 is the default frontier model (docs/decisions.md, D23),
	// reached from ca-central-1 through its US profile, called in us-east-1.
	if got := c.DefaultFallback(); got != "ergo" {
		t.Errorf("the default fallback is %q, want ergo", got)
	}
	r, err := c.Fallbacks["ergo"].Route("ca-central-1", catalog.RoutingAuto)
	if err != nil || r.ProfileID != "us.amazon.ergo-1.0" || r.Region != "us-east-1" || r.OnDemand || !r.Prices.Known() {
		t.Errorf("ergo from ca-central-1: %+v, %v; want its US profile in us-east-1, priced", r, err)
	}
	r, err = c.Fallbacks["kimi-k3.1"].Route("ca-central-1", catalog.RoutingAuto)
	if err != nil || r.ProfileID != "us.moonshotai.kimi-k3.1" || r.Region != "" || !r.Prices.Known() {
		t.Errorf("kimi-k3.1 from ca-central-1: %+v, %v; want its US profile, priced", r, err)
	}
	// Only the Claude models have a Canada profile, and they need a request to
	// AWS (D33): routing country leaves no model that works on a new account.
	if got := c.HasProfile(catalog.GeoCanada); !slices.Equal(got, []string{"haiku", "sonnet"}) || c.OutOfBoxIn(catalog.GeoCanada) {
		t.Errorf("models with a Canada profile: %v (one works on a new account: %t), want haiku and sonnet, which don't", got, c.OutOfBoxIn(catalog.GeoCanada))
	}
	// Each has its model card's context and at least one priced profile, and
	// all but the Claude models work on a new account (D23, D33).
	want := []string{"deepseek-v3.2", "ergo", "haiku", "kimi-k3.1", "minimax-m2.5", "sonnet"}
	if got := slices.Sorted(maps.Keys(c.Fallbacks)); !slices.Equal(got, want) {
		t.Errorf("fallbacks = %v, want %v", got, want)
	}
	for name, f := range c.Fallbacks {
		priced := false
		for _, p := range f.Prices {
			priced = priced || p.Known()
		}
		if f.Context == 0 || !priced || f.OutOfBox() == (name == "haiku" || name == "sonnet") {
			t.Errorf("fallback %s: context %d, prices %v, out of box %q: want the card's context, a price and, but for the Claude models, the day it was checked", name, f.Context, f.Prices, f.OutOfBoxChecked)
		}
	}
	// The backups, strongest first: each on demand in us-east-1 under
	// routing auto, and not reached under routing country.
	if got, want := c.Backups(), []string{"deepseek-v3.2", "minimax-m2.5"}; !slices.Equal(got, want) {
		t.Errorf("backups = %v, want %v", got, want)
	}
	for _, name := range c.Backups() {
		f := c.Fallbacks[name]
		r, err := f.Route("ca-central-1", catalog.RoutingAuto)
		if err != nil || r.Region != "us-east-1" || !r.OnDemand || r.ProfileID != f.BedrockModelID || !r.Prices.Known() {
			t.Errorf("backup %s from ca-central-1: route %+v, err %v; want on demand in us-east-1, priced", name, r, err)
		}
		if _, err := f.Route("ca-central-1", catalog.RoutingCountry); err == nil {
			t.Errorf("backup %s: routing country reached it from Canada", name)
		}
	}
	for _, m := range c.Models {
		if f := m.FallbackName(); f != "" && f != "ergo" {
			t.Errorf("model %s falls back to %s, want the default ergo", m.ID, f)
		}
	}
}

// TestTiers pins the catalog's tiers (D29): the budget tier's two L4 types,
// the premium tier's RTX PRO 4500, and the team tier's 96 GB GPU.
func TestTiers(t *testing.T) {
	c, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	want := map[string][]string{
		"qwen4-35b-budget-1m":    {"g6.4xlarge", "gr6.4xlarge"},
		"qwen4-35b-premium-1m":   {"g7.4xlarge"},
		"qwen4-35b-premium-512k": {"g7.2xlarge"},
	}
	for id, types := range want {
		m, ok := c.Find(id)
		if !ok {
			t.Errorf("model %s is missing", id)
			continue
		}
		if !slices.Equal(m.InstanceTypes, types) {
			t.Errorf("%s instance types = %q, want %q", id, m.InstanceTypes, types)
		}
		if m.RootGB != 120 || m.SpotAllocation != "price-capacity-optimized" {
			t.Errorf("%s: root_gb %d, spot allocation %q", id, m.RootGB, m.SpotAllocation)
		}
	}
	for _, m := range c.Models {
		if m.Tier == "" {
			t.Errorf("model %s has no tier", m.ID)
		}
	}
}

// TestPhase12BModels pins the models of Phase 12B: their weights and hardware
// are chosen, but none can be deployed, or claims a context, before its live
// check. Muse Glimmer 1.5 passed on Premium (2026-12-24, and 2026-12-25 at
// 512K), on Team and on Budget (2026-12-25); Mistral 5 Nano on Premium and on
// Team (2027-01-01). Each comes after its tier's Qwen4 model,
// which stays the tier's default.
func TestPhase12BModels(t *testing.T) {
	c, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	want := map[string]struct {
		tier    catalog.Tier
		types   []string
		context string
		checked bool
	}{
		"muse-glimmer-1.5-budget-512k":  {catalog.TierBudget, []string{"g6.2xlarge", "g6.4xlarge", "gr6.4xlarge"}, "524288", true},
		"muse-glimmer-1.5-premium-1m":   {catalog.TierPremium, []string{"g7.4xlarge"}, "1048576", true},
		"muse-glimmer-1.5-premium-512k": {catalog.TierPremium, []string{"g7.2xlarge"}, "524288", true},
		"muse-glimmer-1.5-team-1m":      {catalog.TierTeam, []string{"g7e.2xlarge", "g7e.4xlarge"}, "1048576", true},
		"mistral-5-nano-budget-1m":      {catalog.TierBudget, []string{"g6.4xlarge", "gr6.4xlarge"}, "1048576", false},
		"mistral-5-nano-premium-1m":     {catalog.TierPremium, []string{"g7.4xlarge"}, "1048576", true},
		"mistral-5-nano-team-1m":        {catalog.TierTeam, []string{"g7e.2xlarge", "g7e.4xlarge"}, "1048576", true},
	}
	first := map[catalog.Tier]string{}
	for _, m := range c.Models {
		if first[m.Tier] == "" {
			first[m.Tier] = m.Family
		}
	}
	for id, w := range want {
		m, ok := c.Find(id)
		if !ok {
			t.Errorf("model %s is missing", id)
			continue
		}
		if m.Tier != w.tier || !slices.Equal(m.InstanceTypes, w.types) {
			t.Errorf("%s: tier %s on %q, want %s on %q", id, m.Tier, m.InstanceTypes, w.tier, w.types)
		}
		if m.HFRepo == "" || m.Revision == "" {
			t.Errorf("%s: its weights are not pinned", id)
		}
		if m.Enabled() != w.checked || (m.Context != 0) != w.checked || (m.MaxOutput != 0) != w.checked {
			t.Errorf("%s: enabled %t, context %d, max_output %d; want them set only after its live check (%t)", id, m.Enabled(), m.Context, m.MaxOutput, w.checked)
		}
		if m.Family == "mistral-5-nano" && m.Notice == "" {
			t.Errorf("%s: no notice of Mistral's license", id)
		}
		served, ok := m.Setting(m.ContextArg()) // Strata: CONTEXT=<n>
		if i := slices.Index(m.Args, m.ContextArg()); !ok && i >= 0 && i+1 < len(m.Args) {
			served = m.Args[i+1]
		}
		if served != w.context {
			t.Errorf("%s: want %s %s, got %q", id, m.ContextArg(), w.context, m.Args)
		}
		if first[w.tier] != "qwen4-35b" {
			t.Errorf("tier %s starts with %s, want its default qwen4-35b", w.tier, first[w.tier])
		}
	}
}

// TestSpeedsAreMeasured: every GPU model that can be deployed says how fast it
// is, with numbers of a committed result file, rounded to a tenth.
func TestSpeedsAreMeasured(t *testing.T) {
	c, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	for _, m := range c.Models {
		if m.Speed == nil {
			if m.Enabled() && m.Tier != catalog.TierTrial {
				t.Errorf("%s has no measured speed", m.ID)
			}
			continue
		}
		b, err := os.ReadFile(filepath.Join("..", filepath.FromSlash(m.Speed.Source)))
		if err != nil {
			t.Errorf("%s: %v", m.ID, err)
			continue
		}
		measured := map[string]bool{}
		for _, f := range regexp.MustCompile(`(?:decode|predicted)\w*tokens_per_s": *([\d.]+)`).FindAllStringSubmatch(string(b), -1) {
			n, err := strconv.ParseFloat(f[1], 64)
			if err != nil {
				t.Fatal(err)
			}
			measured[fmt.Sprintf("%.1f", n)] = true
		}
		for _, n := range []float64{m.Speed.TokensPerS, m.Speed.CodeTokensPerS, m.Speed.EightPeopleTokensPerS} {
			if n != 0 && !measured[fmt.Sprintf("%.1f", n)] {
				t.Errorf("%s: %.1f tokens/s isn't in %s", m.ID, n, m.Speed.Source)
			}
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
