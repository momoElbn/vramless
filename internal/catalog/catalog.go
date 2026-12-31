// Package catalog parses and validates the model catalog, models/catalog.yaml
// (PLAN.md, Contracts: Model catalog).
package catalog

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"maps"
	"path"
	"slices"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"
)

// Status says whether a model has passed the evals.
type Status string

// Statuses.
const (
	StatusCandidate Status = "candidate"
	StatusStable    Status = "stable" // needs a passing results file in evals/results/
)

// Tier is the catalog tier a model belongs to: what `vramless models` and
// the tier question show it under. The model is the tier's concrete
// variant: its instance types, engine, context and speed.
type Tier string

// Tiers. A model's tier decides the box it appears in and the `--tier` value
// that selects it; the model is the variant (its GPU, context and engine).
const (
	TierBudget  Tier = "budget"  // the cheapest GPU; one session
	TierPremium Tier = "premium" // a faster or larger-context GPU for solo use
	TierTeam    Tier = "team"    // a GPU for several people at once (Phase 12)
	// TierTrial is the CPU model of local development and the tests. It is
	// not a tier the CLI offers (not in Tiers), so `init` never presents it.
	TierTrial Tier = "trial"
)

// Tiers lists the tiers in the order the CLI shows them.
var Tiers = []Tier{TierBudget, TierPremium, TierTeam}

// ValidTier reports whether t is a catalog tier.
func ValidTier(t Tier) bool { return slices.Contains(Tiers, t) }

// String is the tier's name as the CLI shows it.
func (t Tier) String() string { return string(t) }

// Geo keys a frontier model's inference profiles: the country all of a
// profile's destination Regions are in (ca, us), or global.
type Geo string

// Geos.
const (
	GeoCanada Geo = "ca"
	GeoUS     Geo = "us"
	GeoGlobal Geo = "global"
)

// Routing is how a stack picks a frontier model's inference profile (the
// config's routing key).
type Routing string

// Routings.
const (
	// RoutingAuto takes the profile for the stack's country when the model
	// has one, else its us profile, else its global one.
	RoutingAuto Routing = "auto"
	// RoutingCountry takes only the profile for the stack's country.
	RoutingCountry Routing = "country"
	// RoutingGlobal takes the global profile.
	RoutingGlobal Routing = "global"
)

// Routings lists the routings in the order the config's rules give them.
var Routings = []Routing{RoutingAuto, RoutingCountry, RoutingGlobal}

// Endpoint is the Bedrock API a frontier model is called through.
type Endpoint string

// Endpoints.
const (
	EndpointConverse Endpoint = "converse"
)

// Retention is what a frontier model's model card says about Bedrock's
// data retention modes.
type Retention string

// Retentions. Empty means the model card doesn't say.
const (
	// RetentionZero: Bedrock keeps none of the model's inputs and outputs,
	// whatever the account's mode.
	RetentionZero Retention = "zero"
	// RetentionRequired: the model doesn't run under mode none without an
	// opt-in with its maker, so a request then fails.
	RetentionRequired Retention = "required"
)

// Engine is the inference server that runs a model on the instance.
type Engine string

// Engines.
const (
	EngineVLLM     Engine = "vllm"     // reads the weights from S3
	EngineLlamaCpp Engine = "llamacpp" // llama.cpp's server, reading GGUF files from the instance's disk
	EngineStrata   Engine = "strata"   // Strata's container, reading its files from the instance's disk
)

// LlamaCppModels is where a llama.cpp model's files are inside its
// container: the instance's copy of them, mounted read-only.
const LlamaCppModels = "/models"

// StrataContext is the Strata image's setting for the context it serves.
const StrataContext = "CONTEXT"

// StrataReserved are the Strata image's settings that Vramless sets on the
// instance: the folder of the files, the port and the engine's key.
var StrataReserved = []string{"MODEL_PATH", "PORT", "API_KEY", "API_KEY_FILE"}

// FallbackOff means "no fallback" wherever a fallback name is expected.
const FallbackOff = "off"

// Catalog is the whole file.
type Catalog struct {
	Models    []Model             `yaml:"models"`
	Fallbacks map[string]Fallback `yaml:"fallbacks"`
	// Retired are the frontier models Vramless offered until AWS announced
	// their end of life on Bedrock (D36), by the name configs have.
	Retired map[string]Retired `yaml:"retired"`
}

// Retired is a frontier model that is no longer offered. Its prices are for
// the cost report of the requests it answered.
type Retired struct {
	Name      string `yaml:"name"`
	EndOfLife string `yaml:"end_of_life"` // YYYY-MM-DD, from its Bedrock model card
	Prices    Prices `yaml:"prices"`
}

// Find returns the model with the given id, or the variant that lists it in
// legacy_ids: a stack configured by an older Vramless keeps its model.
func (c *Catalog) Find(id string) (Model, bool) {
	for _, m := range c.Models {
		if m.ID == id {
			return m, true
		}
	}
	for _, m := range c.Models {
		if slices.Contains(m.LegacyIDs, id) {
			return m, true
		}
	}
	return Model{}, false
}

// Model is one self-hosted model and how its engine serves it.
type Model struct {
	ID     string `yaml:"id"`
	Status Status `yaml:"status"`
	// Tier is the catalog tier the model is shown under (budget, premium,
	// team, trial). Required: every deployable model belongs to one.
	Tier Tier `yaml:"tier"`
	// Family groups the variants of one model, as the picker shows them
	// (qwen4-35b); Variant names a variant of it (1M, 512K).
	Family  string `yaml:"family"`
	Variant string `yaml:"variant"`
	// LegacyIDs are the model ids this variant answers as, so that a stack
	// configured by an older Vramless keeps the same model and context.
	LegacyIDs  []string `yaml:"legacy_ids,omitempty"`
	HFRepo     string   `yaml:"hf_repo,omitempty"`
	Revision   string   `yaml:"revision,omitempty"` // a 40-character commit SHA
	ServedName string   `yaml:"served_name,omitempty"`
	// Quant says what the weights are quantized to, as people write it
	// ("FP8", "4-bit IQ4_XS"): shown on `up`'s model card, nothing reads it.
	Quant string `yaml:"quant,omitempty"`
	// Notice is what a person must know before choosing the model, such as a
	// license with conditions: init and up show it and ask whether to go on.
	Notice string `yaml:"notice,omitempty"`
	// InstanceTypes are the EC2 types this variant runs on. They are the
	// variant's own: two variants of one family differ by the types and the
	// context they were measured on.
	InstanceTypes []string `yaml:"instance_types"`
	// RootGB is the variant's root volume; SpotAllocation its group's Spot
	// allocation strategy (empty: the Terraform module chooses).
	RootGB         int    `yaml:"root_gb"`
	SpotAllocation string `yaml:"spot_allocation,omitempty"`
	// Engine is vllm unless set.
	Engine Engine `yaml:"engine,omitempty"`
	// Image is the engine's container image, pinned by @sha256: digest.
	Image string `yaml:"image,omitempty"`
	// Args are the engine's arguments. The CLI adds the model's location
	// and name for vLLM, and the name for llama.cpp, whose args name the
	// model file under /models; --host and --port are added on the
	// instance. Strata's image takes its settings from the environment, so
	// a Strata model's args are NAME=value settings (MODEL, FAMILY, CONTEXT,
	// ...); the instance adds MODEL_PATH, PORT and the key.
	Args []string `yaml:"args,omitempty"`
	// Files are the patterns (path.Match, on the repository's paths) of the
	// files to mirror; none means all of them. A llama.cpp or Strata model
	// needs them: a GGUF repository holds every quantization.
	Files []string `yaml:"files,omitempty"`
	// Links give a Strata model's files other names: local name -> the
	// repository's path of one of the files. Strata finds a build's files by
	// the names it pins, which another repository's copy may not have.
	Links          map[string]string `yaml:"links,omitempty"`
	MaxConcurrency int               `yaml:"max_concurrency"`
	Fallback       string            `yaml:"fallback,omitempty"`

	// The token limits clients are told about: the context the server is
	// started with, and the most one answer may take from it. Set together;
	// zero until the context is pinned or measured.
	Context   int `yaml:"context,omitempty"`
	MaxOutput int `yaml:"max_output,omitempty"`

	// Images says that the model reads pictures as it is served here: its
	// engine loads the picture reader. ReadsImages asks.
	Images bool `yaml:"images,omitempty"`

	// Efforts are the values of reasoning_effort the model takes, from its
	// engine's recipe or source. None: it takes no effort, and the gateway
	// leaves one out.
	Efforts []string `yaml:"efforts,omitempty"`

	// Speed is how fast it answers, as measured; nil until it is.
	Speed *Speed `yaml:"speed,omitempty"`
}

// Speed is a model's measured output speed, in tokens a second: medians of
// the runs in Source, a file of bench/results.
type Speed struct {
	// TokensPerS is one person's answer to a short prompt, in prose.
	TokensPerS float64 `yaml:"tokens_per_s" json:"tokens_per_s"`
	// CodeTokensPerS is the same when it writes code; 0 when not measured.
	CodeTokensPerS float64 `yaml:"code_tokens_per_s,omitempty" json:"code_tokens_per_s,omitempty"`
	// EightPeopleTokensPerS is each person's speed with 8 people asking at
	// once, in conversations of 100,000 tokens (the team tier).
	EightPeopleTokensPerS float64 `yaml:"eight_people_tokens_per_s,omitempty" json:"eight_people_tokens_per_s,omitempty"`
	Source                string  `yaml:"source" json:"source"`
}

// String is the speed as init's questions show it; empty when not measured.
func (s *Speed) String() string {
	if s == nil {
		return ""
	}
	out := fmt.Sprintf("%.0f tok/s", s.TokensPerS)
	if s.CodeTokensPerS > 0 {
		out += fmt.Sprintf(", %.0f writing code", s.CodeTokensPerS)
	}
	if s.EightPeopleTokensPerS > 0 {
		out += fmt.Sprintf(", %.0f each for 8 people", s.EightPeopleTokensPerS)
	}
	return out
}

// Enabled reports whether the model can be deployed: its weights and image
// are both pinned. Validation guarantees that a set value is pinned.
func (m Model) Enabled() bool {
	return m.HFRepo != "" && m.Revision != "" && m.Image != ""
}

// Profile is the variant's hardware: the instance types it was measured on,
// its root volume and its Spot allocation strategy.
func (m Model) Profile() GPUProfile {
	return GPUProfile{InstanceTypes: m.InstanceTypes, RootGB: m.RootGB, SpotAllocation: m.SpotAllocation}
}

// EngineName returns the model's engine, vllm when it isn't set.
func (m Model) EngineName() Engine {
	if m.Engine == "" {
		return EngineVLLM
	}
	return m.Engine
}

// EngineTitle is the engine's name as people know it.
func (m Model) EngineTitle() string {
	switch m.EngineName() {
	case EngineLlamaCpp:
		return "llama.cpp"
	case EngineStrata:
		return "Strata"
	}
	return "vLLM"
}

// ReadsImages reports whether the model reads pictures when its engine is
// started with args: its own, or those a team's GPU was started with.
func (m Model) ReadsImages(args []string) bool { return m.Images && !textOnly(args) }

// textOnly reports whether args leave the picture reader out.
func textOnly(args []string) bool {
	return slices.Contains(args, "--language-model-only") || slices.Contains(args, "VISION=off")
}

// LocalFiles reports whether the engine reads the model's files from the
// instance's disk, where the agent copies them, rather than from S3.
func (m Model) LocalFiles() bool {
	e := m.EngineName()
	return e == EngineLlamaCpp || e == EngineStrata
}

// ContextArg is the engine's argument that sets the context it serves:
// a setting, for Strata.
func (m Model) ContextArg() string {
	switch m.EngineName() {
	case EngineLlamaCpp:
		return "--ctx-size"
	case EngineStrata:
		return StrataContext
	}
	return "--max-model-len"
}

// Setting returns the value of a Strata model's NAME=value setting.
func (m Model) Setting(name string) (string, bool) {
	for _, a := range m.Args {
		if v, ok := strings.CutPrefix(a, name+"="); ok {
			return v, true
		}
	}
	return "", false
}

// MaxOutputFor is the most one answer may take from a context: a quarter of
// it, at most 32768 tokens (PLAN.md, Contracts: Model catalog).
func MaxOutputFor(context int) int { return min(context/4, 32768) }

// WithContext returns the model served with context tokens: its engine's
// context argument and its token limits set to match.
func (m Model) WithContext(context int) Model {
	arg, value := m.ContextArg(), strconv.Itoa(context)
	args := slices.Clone(m.Args)
	if m.EngineName() == EngineStrata {
		set := arg + "=" + value
		if i := slices.IndexFunc(args, func(a string) bool { return strings.HasPrefix(a, arg+"=") }); i >= 0 {
			args[i] = set
		} else {
			args = append(args, set)
		}
	} else if i := slices.Index(args, arg); i >= 0 && i+1 < len(args) {
		args[i+1] = value
	} else {
		args = append(args, arg, value)
	}
	m.Args, m.Context, m.MaxOutput = args, context, MaxOutputFor(context)
	return m
}

// Wants reports whether a file of the repository is one the model uses.
func (m Model) Wants(file string) bool {
	if len(m.Files) == 0 {
		return true
	}
	for _, p := range m.Files {
		if ok, _ := path.Match(p, file); ok {
			return true
		}
	}
	return false
}

// FallbackName returns the model's fallback, or "" when it has none.
func (m Model) FallbackName() string {
	if m.Fallback == FallbackOff {
		return ""
	}
	return m.Fallback
}

// Fallback is a frontier model (docs/decisions.md, D20): it answers while the GPU
// is cold, draining or full, and in hybrid mode. It is reached through
// OpenRouter (its OpenRouter ID) or Bedrock (its Bedrock fields), whichever
// the stack's provider is.
type Fallback struct {
	Name string `yaml:"name"` // as people know it, such as "Kimi K3.1"
	// OpenRouter is OpenRouter's ID for the model, such as
	// moonshotai/kimi-k3.1-pro, when OpenRouter serves it through a
	// zero-retention provider with tool calls (checked on OpenRouterChecked,
	// against its list of zero-retention endpoints). Empty: not offered
	// through OpenRouter.
	OpenRouter        string `yaml:"openrouter,omitempty"`
	OpenRouterChecked string `yaml:"openrouter_checked,omitempty"` // YYYY-MM-DD
	// BedrockModelID and the fields after it are for Bedrock. Empty: not
	// offered through Bedrock.
	BedrockModelID string `yaml:"bedrock_model_id,omitempty"`
	OpenWeights    bool   `yaml:"open_weights,omitempty"`
	// NoImages is set for a model whose Bedrock model card lists no image
	// input: the gateway leaves an image out of a request to it and says so in
	// the text, since Bedrock refuses the whole request otherwise ("This model
	// doesn't support the image content block"). Unset: images are sent.
	NoImages  bool      `yaml:"no_images,omitempty"`
	Default   bool      `yaml:"default,omitempty"` // the fallback a new stack gets
	Endpoint  Endpoint  `yaml:"endpoint,omitempty"`
	Retention Retention `yaml:"retention,omitempty"`
	// Backup ranks a model that a new Bedrock stack gets as a backup of its
	// fallback (D22): 1 first. Zero: not a backup.
	Backup int `yaml:"backup,omitempty"`
	// OutOfBoxChecked is the day (YYYY-MM-DD) a new account called the
	// model without a quota request, a form or a sales contact (D23). Empty:
	// it needs one of them.
	OutOfBoxChecked string `yaml:"out_of_box_checked,omitempty"`
	// Profiles are the system-defined inference profile IDs by Geo.
	Profiles map[Geo]string `yaml:"profiles,omitempty"`
	// CallIn are the Regions, by Geo, Bedrock is called in when that isn't
	// the stack's: the Geo's profile there (Ergo's us profile exists only
	// from us-east-1), or, without one, the model by its ID on demand, which
	// runs in that Region only (D22, D23).
	CallIn map[Geo]string `yaml:"call_in,omitempty"`
	// Quotas are the Service Quotas codes of the model's tokens-per-minute
	// quotas in Bedrock: QuotaGeo for its ca and us profiles or its
	// on-demand calls, QuotaGlobal for its global profile.
	Quotas map[string]string `yaml:"quotas,omitempty"`
	// Context and MaxOutput are the model card's limits, in tokens.
	// MaxOutput is zero when the card states none.
	Context   int `yaml:"context"`
	MaxOutput int `yaml:"max_output,omitempty"`
	// Efforts are the values of reasoning_effort that change how much the
	// model thinks, from its Bedrock card. None: its effort is fixed.
	Efforts []string `yaml:"efforts,omitempty"`
	// CachePoints means the model takes Converse cache points (explicit
	// prompt caching). The others cache by themselves, if at all.
	CachePoints bool `yaml:"cache_points,omitempty"`
	// Prices per profile, from the Bedrock pricing page (Standard tier).
	Prices    map[Geo]Prices `yaml:"prices,omitempty"`
	PriceDate string         `yaml:"price_date,omitempty"` // YYYY-MM-DD the prices were read
}

// Prices are USD per 1M tokens. Zero means not known.
type Prices struct {
	In         float64 `yaml:"in"`
	Out        float64 `yaml:"out"`
	CacheRead  float64 `yaml:"cache_read,omitempty"`
	CacheWrite float64 `yaml:"cache_write,omitempty"`
}

// Known reports whether the input and output prices are set.
func (p Prices) Known() bool { return p.In > 0 && p.Out > 0 }

// OnBedrock reports whether the model is offered through Bedrock.
func (f Fallback) OnBedrock() bool { return f.BedrockModelID != "" }

// OnOpenRouter reports whether the model is offered through OpenRouter.
func (f Fallback) OnOpenRouter() bool { return f.OpenRouter != "" }

// Family is the model's maker as its Bedrock model ID names it, such as
// anthropic or moonshotai. The Converse adapter's rules differ by family.
func (f Fallback) Family() string {
	family, _, _ := strings.Cut(f.BedrockModelID, ".")
	return family
}

// Keys of Fallback.Quotas.
const (
	QuotaGeo    = "geo"
	QuotaGlobal = "global"
)

// Route is the inference profile a stack's routing picked.
type Route struct {
	Geo Geo
	// ProfileID is the inference profile, or the model ID when the model is
	// called on demand.
	ProfileID string
	// Region is the Bedrock Region to call when it isn't the stack's.
	Region string
	// OnDemand: the model is called by its ID, without a profile, and runs
	// in Region only.
	OnDemand  bool
	Prices    Prices // zero when the catalog has none for this profile
	QuotaCode string // the tokens-per-minute quota it counts against; "" when not known
}

// ErrNoRoute is returned when a routing finds no profile for the model.
var ErrNoRoute = errors.New("no inference profile for this routing")

// Country is the Geo of a Region: ca-central-1 is in ca.
func Country(region string) Geo {
	country, _, _ := strings.Cut(region, "-")
	return Geo(country)
}

// Route picks the inference profile for a stack in region (PLAN.md,
// Contracts: Config).
func (f Fallback) Route(region string, r Routing) (Route, error) {
	home := Country(region)
	var order []Geo
	switch r {
	case RoutingAuto:
		order = []Geo{home, GeoUS, GeoGlobal}
	case RoutingCountry:
		order = []Geo{home}
	case RoutingGlobal:
		order = []Geo{GeoGlobal}
	default:
		return Route{}, fmt.Errorf("routing %q: want auto, country or global", r)
	}
	for _, g := range order {
		if id := f.Profiles[g]; id != "" {
			quota := f.Quotas[QuotaGeo]
			if g == GeoGlobal {
				quota = f.Quotas[QuotaGlobal]
			}
			return Route{Geo: g, ProfileID: id, Region: f.CallIn[g], Prices: f.Prices[g], QuotaCode: quota}, nil
		}
		if region := f.CallIn[g]; region != "" {
			return Route{Geo: g, ProfileID: f.BedrockModelID, Region: region, OnDemand: true, Prices: f.Prices[g], QuotaCode: f.Quotas[QuotaGeo]}, nil
		}
	}
	return Route{}, fmt.Errorf("%s: routing %s from %s: %w", f.Name, r, region, ErrNoRoute)
}

// DefaultFallback returns the name of the entry marked default, or "" when
// none is.
func (c *Catalog) DefaultFallback() string {
	for _, name := range slices.Sorted(maps.Keys(c.Fallbacks)) {
		if c.Fallbacks[name].Default {
			return name
		}
	}
	return ""
}

// Backups returns the names of the fallbacks marked backup, by rank.
func (c *Catalog) Backups() []string {
	var names []string
	for _, name := range slices.Sorted(maps.Keys(c.Fallbacks)) {
		if c.Fallbacks[name].Backup > 0 {
			names = append(names, name)
		}
	}
	slices.SortStableFunc(names, func(a, b string) int { return c.Fallbacks[a].Backup - c.Fallbacks[b].Backup })
	return names
}

// OutOfBox reports whether a new account can call the model as it is.
func (f Fallback) OutOfBox() bool { return f.OutOfBoxChecked != "" }

// OnOpenRouter returns, sorted, the names of the fallbacks offered through
// OpenRouter.
func (c *Catalog) OnOpenRouter() []string {
	var names []string
	for _, name := range slices.Sorted(maps.Keys(c.Fallbacks)) {
		if c.Fallbacks[name].OnOpenRouter() {
			names = append(names, name)
		}
	}
	return names
}

// HasProfile returns, sorted, the names of the fallbacks with a profile for
// g, or a Region in it to call the model in.
func (c *Catalog) HasProfile(g Geo) []string {
	var names []string
	for _, name := range slices.Sorted(maps.Keys(c.Fallbacks)) {
		if f := c.Fallbacks[name]; f.Profiles[g] != "" || f.CallIn[g] != "" {
			names = append(names, name)
		}
	}
	return names
}

// OutOfBoxIn reports whether a model that works on a new account has a
// profile for g, or a Region in it to call the model in.
func (c *Catalog) OutOfBoxIn(g Geo) bool {
	return slices.ContainsFunc(c.HasProfile(g), func(name string) bool { return c.Fallbacks[name].OutOfBox() })
}

// GPUProfile is the hardware a model runs on: its instance types, root volume and Spot strategy.
type GPUProfile struct {
	InstanceTypes []string `yaml:"instance_types"`
	RootGB        int      `yaml:"root_gb"`
	// SpotAllocation is the Auto Scaling group's Spot allocation strategy.
	// Empty: the module chooses (capacity-optimized-prioritized, in the
	// profile's order, when every type is offered in every zone, else
	// price-capacity-optimized).
	SpotAllocation string `yaml:"spot_allocation,omitempty"`
}

// SpotAllocations are the strategies a profile may name.
var SpotAllocations = []string{"price-capacity-optimized", "capacity-optimized", "capacity-optimized-prioritized", "lowest-price"}

// Parse decodes a catalog and fills its defaults: status candidate and
// max_concurrency 1. Unknown keys are errors. Call Validate next.
func Parse(data []byte) (*Catalog, error) {
	var c Catalog
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&c); err != nil {
		if errors.Is(err, io.EOF) {
			return nil, errors.New("parse catalog: the file is empty")
		}
		return nil, fmt.Errorf("parse catalog: %w", err)
	}
	for i := range c.Models {
		m := &c.Models[i]
		if m.Status == "" {
			m.Status = StatusCandidate
		}
		if m.MaxConcurrency == 0 {
			m.MaxConcurrency = 1
		}
	}
	return &c, nil
}
