package catalog

import (
	"encoding/json"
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

// Efforts are the words for how much a model thinks, from the least to the most.
var Efforts = []string{"none", "low", "medium", "high", "xhigh", "max"}

// badEfforts returns the entries that aren't in Efforts, or are there twice.
func badEfforts(list []string) []string {
	var bad []string
	for i, e := range list {
		if !slices.Contains(Efforts, e) || slices.Contains(list[:i], e) {
			bad = append(bad, e)
		}
	}
	return bad
}

// Validate enforces the rules in PLAN.md, Contracts: Model catalog:
//
//   - a set revision is a commit SHA and a set image is pinned by digest;
//   - the engine is vllm, llamacpp or strata; a llamacpp model has files,
//     and its args name one of them under /models with --model; a strata
//     model has files, and its args are NAME=value settings that include
//     MODEL and leave out the ones the instance sets (StrataReserved);
//   - a model's context and max_output are set together, with max_output
//     below context;
//   - every model has instance_types and a family/variant;
//   - efforts are words of Efforts, each once;
//   - every fallback exists, has a profile for ca, us or global, and
//     exactly one is the default;
//   - status stable needs a pinned revision and a passing results file
//     for that revision and the current suite, named
//     <id>-<revision>-*.json in evalResults (evals/results/), or a
//     passing result whose covers names the id and whose build matches;
//
// plus the shape of each entry. evalResults may be nil only where the eval
// files aren't available (an installed CLI); the stable-evidence check is
// then skipped, and CI runs it instead (see the models package tests).
// suiteVersion is the current suite's hash; it is needed when evalResults
// is not nil.
func (c *Catalog) Validate(evalResults fs.FS, suiteVersion string) error {
	var errs []error
	add := func(format string, args ...any) { errs = append(errs, fmt.Errorf(format, args...)) }

	for _, name := range slices.Sorted(maps.Keys(c.Fallbacks)) {
		f := c.Fallbacks[name]
		if name == FallbackOff || !nameRE.MatchString(name) {
			add("fallback %q: use lowercase letters, digits, dots and hyphens, and not %q", name, FallbackOff)
		}
		errs = append(errs, f.validate(name)...)
	}
	if len(c.Fallbacks) > 0 {
		var defaults []string
		for _, name := range slices.Sorted(maps.Keys(c.Fallbacks)) {
			if c.Fallbacks[name].Default {
				defaults = append(defaults, name)
			}
		}
		if len(defaults) != 1 {
			add("fallbacks: exactly one entry is default: true, not %d (%s)", len(defaults), strings.Join(defaults, ", "))
		}
	}

	for _, name := range slices.Sorted(maps.Keys(c.Retired)) {
		r := c.Retired[name]
		if _, ok := c.Fallbacks[name]; ok {
			add("retired %s: it is also a fallback", name)
		}
		if _, err := time.Parse(time.DateOnly, r.EndOfLife); err != nil || r.Name == "" || !r.Prices.Known() {
			add("retired %s: it needs a name, an end_of_life (YYYY-MM-DD) and prices", name)
		}
	}

	ranks := map[int]string{}
	for _, name := range slices.Sorted(maps.Keys(c.Fallbacks)) {
		if r := c.Fallbacks[name].Backup; r > 0 {
			if other, ok := ranks[r]; ok {
				add("fallbacks %s and %s: both are backup %d", other, name, r)
			}
			ranks[r] = name
		}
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
		errs = append(errs, m.validate(c, evalResults, suiteVersion)...)
	}
	return errors.Join(errs...)
}

func (m Model) validate(c *Catalog, evalResults fs.FS, suiteVersion string) []error {
	var errs []error
	add := func(format string, args ...any) {
		errs = append(errs, fmt.Errorf("model %q: "+format, append([]any{m.ID}, args...)...))
	}

	if !nameRE.MatchString(m.ID) {
		add("id: use lowercase letters, digits, dots and hyphens")
	}
	if m.Tier == "" {
		add("tier is missing: one of %s", strings.Join(tierNames(), ", "))
	} else if !ValidTier(m.Tier) && m.Tier != TierTrial {
		add("tier %q: want one of %s", m.Tier, strings.Join(tierNames(), ", "))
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
	if m.Images && textOnly(m.Args) {
		add("images: its args leave the picture reader out")
	}
	switch m.EngineName() {
	case EngineVLLM:
	case EngineLlamaCpp:
		errs = append(errs, m.validateLlamaCpp()...)
	case EngineStrata:
		errs = append(errs, m.validateStrata()...)
	default:
		add("engine %q: want vllm, llamacpp or strata", m.Engine)
	}
	if len(m.Links) > 0 && m.EngineName() != EngineStrata {
		add("links are for engine strata")
	}
	if m.MaxConcurrency < 1 {
		add("max_concurrency must be at least 1")
	}
	for _, e := range badEfforts(m.Efforts) {
		add("effort %q: use each of %s at most once", e, strings.Join(Efforts, ", "))
	}
	// An answer that may take the whole context leaves no room for a prompt.
	if s := m.Speed; s != nil && (s.TokensPerS <= 0 || s.CodeTokensPerS < 0 || s.EightPeopleTokensPerS < 0 || !strings.HasPrefix(s.Source, "bench/results/")) {
		add("speed: set tokens_per_s, and the bench/results file it comes from as source")
	}
	if (m.Context != 0 || m.MaxOutput != 0) && (m.MaxOutput <= 0 || m.MaxOutput >= m.Context) {
		add("context %d and max_output %d: set both, with max_output positive and below context", m.Context, m.MaxOutput)
	}

	if m.Family == "" {
		add("family is missing")
	}
	if m.Variant == "" {
		add("variant is missing")
	}
	if len(m.InstanceTypes) == 0 {
		add("instance_types is empty")
	}
	for _, t := range m.InstanceTypes {
		if !instanceTypeRE.MatchString(t) {
			add("instance_types: %q is not an EC2 instance type", t)
		}
	}
	for _, id := range m.LegacyIDs {
		if !nameRE.MatchString(id) {
			add("legacy_ids: %q is not a model id", id)
		}
	}
	if m.RootGB <= 0 {
		add("root_gb must be positive")
	}
	if m.SpotAllocation != "" && !slices.Contains(SpotAllocations, m.SpotAllocation) {
		add("spot_allocation %q: want one of %s", m.SpotAllocation, strings.Join(SpotAllocations, ", "))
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
		} else if evalResults != nil && revisionRE.MatchString(m.Revision) && (m.Image == "" || imageRE.MatchString(m.Image)) { // an unpinned revision or image is reported above
			errs = append(errs, m.stableEvidence(c, evalResults, suiteVersion)...)
		}
	default:
		add("status %q: want candidate or stable", m.Status)
	}
	return errs
}

// evalResult is the part of a result file the promotion check reads.
type evalResult struct {
	Model        string   `json:"model"`
	Covers       []string `json:"covers"`
	HFRepo       string   `json:"hf_repo"`
	Revision     string   `json:"revision"`
	Engine       string   `json:"engine"`
	Image        string   `json:"image"`
	Args         []string `json:"args"`
	SuiteVersion string   `json:"suite_version"`
	Pass         bool     `json:"pass"`
}

// otherBuild names what of the build the result was run on differs from the
// catalog entry ran: its weights, engine, image or arguments. The revision
// has its own message.
func (r evalResult) otherBuild(ran Model) []string {
	var out []string
	if r.HFRepo != ran.HFRepo {
		out = append(out, fmt.Sprintf("hf_repo %q, not %q", r.HFRepo, ran.HFRepo))
	}
	if r.Engine != string(ran.EngineName()) {
		out = append(out, fmt.Sprintf("engine %q, not %q", r.Engine, ran.EngineName()))
	}
	if r.Image != ran.Image {
		out = append(out, fmt.Sprintf("image %q, not %q", r.Image, ran.Image))
	}
	if !slices.Equal(r.Args, ran.Args) {
		out = append(out, fmt.Sprintf("args %q, not %q", r.Args, ran.Args))
	}
	return out
}

// stableEvidence accepts status stable only with a passing result for this
// revision and the current suite: the model's own file, or a result whose
// covers names it and whose catalog entry is the same build. Either way the
// result's build (hf_repo, engine, image, args) is still the catalog entry's
// that was run: an image or arguments changed since aren't what was scored.
func (m Model) stableEvidence(c *Catalog, evalResults fs.FS, suiteVersion string) []error {
	add := func(format string, args ...any) error {
		return fmt.Errorf("model %q: "+format, append([]any{m.ID}, args...)...)
	}
	if suiteVersion == "" {
		return []error{add("status stable needs the current suite version")}
	}
	pattern := m.ID + "-" + m.Revision + "-*.json"
	names, err := fs.Glob(evalResults, "*.json")
	if err != nil {
		return []error{add("look for eval results: %w", err)}
	}
	own, err := fs.Glob(evalResults, pattern)
	if err != nil {
		return []error{add("look for eval results: %w", err)}
	}

	var sawOwn, sawCover, accepted bool
	var why []error
	for _, name := range names {
		isOwn := slices.Contains(own, name)
		r, err := readEvalResult(evalResults, name)
		if err != nil {
			if isOwn {
				why = append(why, add("eval result %s: %w", name, err))
			}
			continue
		}
		isCover := slices.Contains(r.Covers, m.ID)
		if !isOwn && !isCover {
			continue
		}
		ran := m // the entry the result was run on
		if isOwn {
			sawOwn = true
		}
		if isCover {
			sawCover = true
			run, ok := c.Find(r.Model)
			if !ok {
				why = append(why, add("covers: result %s names model %q, which is not in the catalog", name, r.Model))
				continue
			}
			if !sameBuild(run, m) {
				why = append(why, add("covers: %s is not the same build as %s", r.Model, m.ID))
				continue
			}
			ran = run
		}
		switch other := r.otherBuild(ran); {
		case !r.Pass:
			why = append(why, add("status stable needs a passing eval result, and %s has pass: false", name))
		case r.Revision != m.Revision:
			why = append(why, add("status stable needs a result of revision %s, and %s has %s", m.Revision, name, r.Revision))
		case len(other) > 0:
			why = append(why, add("status stable needs a result of the build %s has now, and %s has %s", ran.ID, name, strings.Join(other, ", ")))
		case r.SuiteVersion != suiteVersion:
			why = append(why, add("status stable needs suite version %s, and %s has %s", suiteVersion, name, r.SuiteVersion))
		default:
			accepted = true
		}
	}
	if accepted {
		return nil
	}
	if len(why) > 0 {
		return why
	}
	if !sawOwn && !sawCover {
		return []error{add("status stable needs evals/results/%s", pattern)}
	}
	return []error{add("status stable needs a passing eval result")}
}

func readEvalResult(fsys fs.FS, name string) (evalResult, error) {
	data, err := fs.ReadFile(fsys, name)
	if err != nil {
		return evalResult{}, err
	}
	var r evalResult
	if err := json.Unmarshal(data, &r); err != nil {
		return evalResult{}, err
	}
	return r, nil
}

// sameBuild reports whether two catalog entries serve the same weights with
// the same engine, image and files (PLAN.md, Phase 16: covers).
func sameBuild(a, b Model) bool {
	return a.HFRepo == b.HFRepo && a.Revision == b.Revision && a.EngineName() == b.EngineName() && a.Image == b.Image && slices.Equal(a.Files, b.Files)
}

// validateLlamaCpp checks what llama.cpp needs: the files to copy to the
// instance, and --model naming one of them under /models.
func tierNames() []string {
	out := make([]string, len(Tiers))
	for i, t := range Tiers {
		out[i] = string(t)
	}
	return out
}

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

// validateStrata checks what Strata's image needs: the files to copy to the
// instance, and its settings as NAME=value, MODEL among them.
func (m Model) validateStrata() []error {
	var errs []error
	add := func(format string, args ...any) {
		errs = append(errs, fmt.Errorf("model %q: "+format, append([]any{m.ID}, args...)...))
	}
	if len(m.Files) == 0 {
		add("engine strata needs files: the patterns of the files to copy")
	}
	seen := map[string]bool{}
	for _, a := range m.Args {
		name, _, ok := strings.Cut(a, "=")
		switch {
		case !ok || !settingRE.MatchString(name):
			add("args: %q is not a NAME=value setting of Strata's image", a)
		case slices.Contains(StrataReserved, name):
			add("args: %s is set on the instance", name)
		case seen[name]:
			add("args: %s is set twice", name)
		}
		seen[name] = true
	}
	if _, ok := m.Setting("MODEL"); !ok {
		add("engine strata needs MODEL=<build> in args")
	}
	for _, name := range slices.Sorted(maps.Keys(m.Links)) {
		if p := m.Links[name]; name == "" || strings.ContainsAny(name, "/\\ \t\n") || strings.HasPrefix(name, ".") || !m.Wants(p) || strings.ContainsAny(p, " \t\n") {
			add("links: %q -> %q: want a file name -> one of the files", name, p)
		}
	}
	return errs
}

// settingRE is the name of an environment variable.
var settingRE = regexp.MustCompile(`^[A-Z][A-Z0-9_]*$`)

func (f Fallback) validate(name string) []error {
	var errs []error
	add := func(format string, args ...any) {
		errs = append(errs, fmt.Errorf("fallback %q: "+format, append([]any{name}, args...)...))
	}

	if f.Name == "" {
		add("name is missing")
	}
	if f.OpenRouter != "" {
		if !openRouterRE.MatchString(f.OpenRouter) {
			add("openrouter %q: want OpenRouter's <maker>/<model> ID", f.OpenRouter)
		}
		if _, err := time.Parse(time.DateOnly, f.OpenRouterChecked); err != nil {
			add("openrouter_checked %q: the date OpenRouter's zero-retention list was checked, as YYYY-MM-DD", f.OpenRouterChecked)
		}
	} else if f.OpenRouterChecked != "" {
		add("openrouter_checked without openrouter")
	}
	if !f.OnBedrock() {
		if f.OpenRouter == "" {
			add("give openrouter, bedrock_model_id, or both")
		}
		if len(f.Profiles) > 0 || len(f.CallIn) > 0 || len(f.Quotas) > 0 || len(f.Prices) > 0 || f.Endpoint != "" || f.Backup != 0 {
			add("profiles, call_in, quotas, prices, endpoint and backup are Bedrock's: they need bedrock_model_id")
		}
	} else {
		errs = append(errs, f.validateBedrock(name)...)
	}
	if f.Context <= 0 {
		add("context must be positive")
	}
	if f.Backup < 0 {
		add("backup %d: a rank, 1 first", f.Backup)
	}
	if f.OutOfBoxChecked == "" && f.OnBedrock() && f.Backup > 0 {
		add("a backup must work on a new account: set out_of_box_checked, or leave backup out")
	}
	if f.OutOfBoxChecked != "" {
		if _, err := time.Parse(time.DateOnly, f.OutOfBoxChecked); err != nil {
			add("out_of_box_checked %q: the day a new account called it, as YYYY-MM-DD", f.OutOfBoxChecked)
		}
	}
	if f.MaxOutput < 0 || f.MaxOutput > f.Context {
		add("max_output must be at most context (0 when the model card states none)")
	}

	return errs
}

// validateBedrock checks the fields a model reached through Bedrock needs.
func (f Fallback) validateBedrock(name string) []error {
	var errs []error
	add := func(format string, args ...any) {
		errs = append(errs, fmt.Errorf("fallback %q: "+format, append([]any{name}, args...)...))
	}
	if !strings.Contains(f.BedrockModelID, ".") {
		add("bedrock_model_id %q: want <maker>.<model>", f.BedrockModelID)
	}
	if len(f.Profiles) == 0 && len(f.CallIn) == 0 {
		add("profiles: give at least one of ca, us or global, or a call_in Region")
	}
	for _, g := range slices.Sorted(maps.Keys(f.CallIn)) {
		region := f.CallIn[g]
		switch {
		case g == GeoGlobal || !validGeo(g):
			add("call_in: %q is not ca or us", g)
		case !regionRE.MatchString(region) || Country(region) != g:
			add("call_in.%s %q: want an AWS Region in %s", g, region, g)
		}
	}
	for _, g := range slices.Sorted(maps.Keys(f.Profiles)) {
		id := f.Profiles[g]
		if !validGeo(g) {
			add("profiles: %q is not ca, us or global", g)
		}
		if want := string(g) + "." + f.BedrockModelID; id != want {
			add("profiles.%s is %q, want %q", g, id, want)
		}
	}
	for _, k := range slices.Sorted(maps.Keys(f.Quotas)) {
		if k != QuotaGeo && k != QuotaGlobal {
			add("quotas: %q is not geo or global", k)
		}
		if !quotaCodeRE.MatchString(f.Quotas[k]) {
			add("quotas.%s %q is not a Service Quotas code (L-XXXXXXXX)", k, f.Quotas[k])
		}
	}
	if f.Endpoint != EndpointConverse {
		add("endpoint %q: want converse", f.Endpoint)
	}
	for _, g := range slices.Sorted(maps.Keys(f.Prices)) {
		p := f.Prices[g]
		if f.Profiles[g] == "" && f.CallIn[g] == "" {
			add("prices.%s: the model has no %s profile or call_in Region", g, g)
		}
		if p.In < 0 || p.Out < 0 || p.CacheRead < 0 || p.CacheWrite < 0 {
			add("prices.%s: prices can't be negative", g)
		}
		if !p.Known() {
			add("prices.%s: in and out are both needed", g)
		}
	}
	if len(f.Prices) > 0 {
		if _, err := time.Parse(time.DateOnly, f.PriceDate); err != nil {
			add("price_date %q: prices need the date they were read, as YYYY-MM-DD", f.PriceDate)
		}
	}
	return errs
}

func validGeo(g Geo) bool {
	return g == GeoCanada || g == GeoUS || g == GeoGlobal
}

var (
	quotaCodeRE    = regexp.MustCompile(`^L-[0-9A-F]{8}$`)
	openRouterRE   = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]*/[a-z0-9][a-z0-9._-]*$`)
	nameRE         = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]*$`)
	regionRE       = regexp.MustCompile(`^[a-z]{2}(-[a-z]+)+-[0-9]$`)
	hfRepoRE       = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*/[A-Za-z0-9][A-Za-z0-9._-]*$`)
	revisionRE     = regexp.MustCompile(`^[0-9a-f]{40}$`)
	imageRE        = regexp.MustCompile(`^[^@\s]+@sha256:[0-9a-f]{64}$`)
	instanceTypeRE = regexp.MustCompile(`^[a-z][a-z0-9-]*\.[a-z0-9-]+$`)
)
