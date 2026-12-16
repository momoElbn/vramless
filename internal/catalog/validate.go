package catalog

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Validate enforces the rules in PLAN.md, Contracts: Model catalog:
//
//   - a set revision is a commit SHA and a set image is pinned by digest;
//   - the engine is vllm or llamacpp; a llamacpp model has files, and its
//     args name one of them under /models with --model;
//   - a model's context and max_output are set together, with max_output
//     below context;
//   - every gpu_profile exists;
//   - every fallback exists;
//   - status stable needs a pinned revision and a results file
//     <id>-<revision>-*.json in evalResults (evals/results/);
//
// plus the shape of each entry. evalResults may be nil only where the eval
// files aren't available (an installed CLI); the stable-evidence check is
// then skipped, and CI runs it instead (see the models package tests).
func (c *Catalog) Validate(evalResults fs.FS) error {
	var errs []error
	add := func(format string, args ...any) { errs = append(errs, fmt.Errorf(format, args...)) }

	for _, name := range slices.Sorted(maps.Keys(c.GPUProfiles)) {
		p := c.GPUProfiles[name]
		if !nameRE.MatchString(name) {
			add("gpu profile %q: use lowercase letters, digits, dots and hyphens", name)
		}
		if len(p.InstanceTypes) == 0 {
			add("gpu profile %q: instance_types is empty", name)
		}
		for _, t := range p.InstanceTypes {
			if !instanceTypeRE.MatchString(t) {
				add("gpu profile %q: %q is not an EC2 instance type", name, t)
			}
		}
		if p.RootGB <= 0 {
			add("gpu profile %q: root_gb must be positive", name)
		}
	}

	for _, name := range slices.Sorted(maps.Keys(c.Fallbacks)) {
		f := c.Fallbacks[name]
		if name == FallbackOff || !nameRE.MatchString(name) {
			add("fallback %q: use lowercase letters, digits, dots and hyphens, and not %q", name, FallbackOff)
		}
		errs = append(errs, f.validate(name)...)
	}

	if len(c.Models) == 0 {
		add("models: the catalog has none")
	}
	seen := map[string]bool{}
	for _, m := range c.Models {
		if seen[m.ID] {
			add("model %q: listed twice", m.ID)
		}
		seen[m.ID] = true
		errs = append(errs, m.validate(c, evalResults)...)
	}
	return errors.Join(errs...)
}

func (m Model) validate(c *Catalog, evalResults fs.FS) []error {
	var errs []error
	add := func(format string, args ...any) {
		errs = append(errs, fmt.Errorf("model %q: "+format, append([]any{m.ID}, args...)...))
	}

	if !nameRE.MatchString(m.ID) {
		add("id: use lowercase letters, digits, dots and hyphens")
	}
	if m.HFRepo != "" && !hfRepoRE.MatchString(m.HFRepo) {
		add("hf_repo %q: want owner/name", m.HFRepo)
	}
	if m.Revision != "" && !revisionRE.MatchString(m.Revision) {
		add("revision %q is not pinned: use the full 40-character commit SHA", m.Revision)
	}
	if m.Image != "" && !imageRE.MatchString(m.Image) {
		add("image %q is not pinned: use name@sha256:<64 hex digits>", m.Image)
	}
	for _, p := range m.Files {
		if _, err := path.Match(p, ""); err != nil || p == "" || strings.HasPrefix(p, "/") || strings.Contains(p, "..") {
			add("files: %q is not a pattern of the repository's paths", p)
		}
	}
	switch m.EngineName() {
	case EngineVLLM:
	case EngineLlamaCpp:
		errs = append(errs, m.validateLlamaCpp()...)
	default:
		add("engine %q: want vllm or llamacpp", m.Engine)
	}
	if m.MaxConcurrency < 1 {
		add("max_concurrency must be at least 1")
	}
	// An answer that may take the whole context leaves no room for a prompt.
	if (m.Context != 0 || m.MaxOutput != 0) && (m.MaxOutput <= 0 || m.MaxOutput >= m.Context) {
		add("context %d and max_output %d: set both, with max_output positive and below context", m.Context, m.MaxOutput)
	}

	if m.GPUProfile == "" {
		add("gpu_profile is missing")
	} else if _, ok := c.GPUProfiles[m.GPUProfile]; !ok {
		add("gpu_profile %q is not in gpu_profiles", m.GPUProfile)
	}

	if f := m.FallbackName(); f != "" {
		if _, ok := c.Fallbacks[f]; !ok {
			add("fallback %q is not in fallbacks", f)
		}
	}

	switch m.Status {
	case StatusCandidate:
	case StatusStable:
		if m.Revision == "" {
			add("status stable needs a pinned revision")
		} else if evalResults != nil && revisionRE.MatchString(m.Revision) { // an unpinned revision is reported above
			pattern := m.ID + "-" + m.Revision + "-*.json"
			matches, err := fs.Glob(evalResults, pattern)
			if err != nil {
				add("look for eval results: %w", err)
			} else if len(matches) == 0 {
				add("status stable needs evals/results/%s", pattern)
			}
		}
	default:
		add("status %q: want candidate or stable", m.Status)
	}
	return errs
}

// validateLlamaCpp checks what llama.cpp needs: the files to copy to the
// instance, and --model naming one of them under /models.
func (m Model) validateLlamaCpp() []error {
	var errs []error
	add := func(format string, args ...any) {
		errs = append(errs, fmt.Errorf("model %q: "+format, append([]any{m.ID}, args...)...))
	}
	if len(m.Files) == 0 {
		add("engine llamacpp needs files: the patterns of the GGUF files to copy")
	}
	model := ""
	for i, a := range m.Args {
		if (a == "--model" || a == "-m") && i+1 < len(m.Args) {
			model = m.Args[i+1]
		}
	}
	switch file, ok := strings.CutPrefix(model, LlamaCppModels+"/"); {
	case model == "" && len(m.Args) > 0:
		add("engine llamacpp needs --model %s/<file> in args", LlamaCppModels)
	case model != "" && (!ok || !m.Wants(file)):
		add("--model %s is not under %s/ or not one of the files", model, LlamaCppModels)
	}
	return errs
}

func (f Fallback) validate(name string) []error {
	var errs []error
	add := func(format string, args ...any) {
		errs = append(errs, fmt.Errorf("fallback %q: "+format, append([]any{name}, args...)...))
	}

	if f.BedrockModelID == "" {
		add("bedrock_model_id is missing")
	}
	for _, r := range slices.Sorted(maps.Keys(f.Profiles)) {
		id := f.Profiles[r]
		if r != RoutingGeo && r != RoutingGlobal {
			add("profiles: %q is not geo or global", r)
		}
		if id == "" {
			add("profiles.%s is empty", r)
		}
	}
	switch f.Routing {
	case RoutingInRegion:
	case RoutingGeo, RoutingGlobal:
		if f.Profiles[f.Routing] == "" {
			add("routing %s needs profiles.%s", f.Routing, f.Routing)
		}
	default:
		add("routing %q: want in-region, geo or global", f.Routing)
	}
	if !slices.Contains([]Endpoint{EndpointOpenAI, EndpointConverse}, f.Endpoint) {
		add("endpoint %q: want openai-compatible or converse", f.Endpoint)
	}
	if f.Context <= 0 {
		add("context must be positive")
	}
	if f.MaxOutput <= 0 || f.MaxOutput > f.Context {
		add("max_output must be positive and at most context")
	}

	prices := []float64{f.PriceInPer1M, f.PriceOutPer1M, f.PriceCacheReadPer1M, f.PriceCacheWritePer1M}
	anyPrice := false
	for _, p := range prices {
		if p < 0 {
			add("prices can't be negative")
			break
		}
		anyPrice = anyPrice || p > 0
	}
	if anyPrice {
		if _, err := time.Parse(time.DateOnly, f.PriceDate); err != nil {
			add("price_date %q: prices need the date they were read, as YYYY-MM-DD", f.PriceDate)
		}
	}
	return errs
}

var (
	nameRE         = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]*$`)
	hfRepoRE       = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*/[A-Za-z0-9][A-Za-z0-9._-]*$`)
	revisionRE     = regexp.MustCompile(`^[0-9a-f]{40}$`)
	imageRE        = regexp.MustCompile(`^[^@\s]+@sha256:[0-9a-f]{64}$`)
	instanceTypeRE = regexp.MustCompile(`^[a-z][a-z0-9-]*\.[a-z0-9-]+$`)
)
