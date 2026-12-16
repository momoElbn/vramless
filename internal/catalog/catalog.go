// Package catalog parses and validates the model catalog, models/catalog.yaml
// (PLAN.md, Contracts: Model catalog).
package catalog

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"path"
	"slices"
	"strconv"

	"go.yaml.in/yaml/v3"
)

// Status says whether a model has passed the evals.
type Status string

// Statuses.
const (
	StatusCandidate Status = "candidate"
	StatusStable    Status = "stable" // needs a results file in evals/results/
)

// Routing is how Bedrock requests reach the fallback model.
type Routing string

// Routings.
const (
	RoutingInRegion Routing = "in-region" // the bare model ID, in the stack's region
	RoutingGeo      Routing = "geo"       // a geographic inference profile
	RoutingGlobal   Routing = "global"    // a global inference profile, any commercial region
)

// Endpoint is the Bedrock API the fallback is called through.
type Endpoint string

// Endpoints.
const (
	EndpointOpenAI   Endpoint = "openai-compatible"
	EndpointConverse Endpoint = "converse"
)

// Engine is the inference server that runs a model on the instance.
type Engine string

// Engines.
const (
	EngineVLLM     Engine = "vllm"     // reads the weights from S3
	EngineLlamaCpp Engine = "llamacpp" // llama.cpp's server, reading GGUF files from the instance's disk
)

// LlamaCppModels is where a llama.cpp model's files are inside its
// container: the instance's copy of them, mounted read-only.
const LlamaCppModels = "/models"

// FallbackOff means "no fallback" wherever a fallback name is expected.
const FallbackOff = "off"

// Catalog is the whole file.
type Catalog struct {
	Models      []Model               `yaml:"models"`
	Fallbacks   map[string]Fallback   `yaml:"fallbacks"`
	GPUProfiles map[string]GPUProfile `yaml:"gpu_profiles"`
}

// Model is one self-hosted model and how its engine serves it.
type Model struct {
	ID         string `yaml:"id"`
	Status     Status `yaml:"status"`
	HFRepo     string `yaml:"hf_repo,omitempty"`
	Revision   string `yaml:"revision,omitempty"` // a 40-character commit SHA
	ServedName string `yaml:"served_name,omitempty"`
	GPUProfile string `yaml:"gpu_profile"`
	// Engine is vllm unless set.
	Engine Engine `yaml:"engine,omitempty"`
	// Image is the engine's container image, pinned by @sha256: digest.
	Image string `yaml:"image,omitempty"`
	// Args are the engine's arguments. The CLI adds the model's location
	// and name for vLLM, and the name for llama.cpp, whose args name the
	// model file under /models; --host and --port are added on the
	// instance.
	Args []string `yaml:"args,omitempty"`
	// Files are the patterns (path.Match, on the repository's paths) of the
	// files to mirror; none means all of them. A llama.cpp model needs them:
	// a GGUF repository holds every quantization.
	Files          []string `yaml:"files,omitempty"`
	MaxConcurrency int      `yaml:"max_concurrency"`
	Fallback       string   `yaml:"fallback,omitempty"`

	// The token limits clients are told about: the context the server is
	// started with, and the most one answer may take from it. Set together;
	// zero until the context is pinned or measured.
	Context   int `yaml:"context,omitempty"`
	MaxOutput int `yaml:"max_output,omitempty"`
}

// Enabled reports whether the model can be deployed: its weights and image
// are both pinned. Validation guarantees that a set value is pinned.
func (m Model) Enabled() bool {
	return m.HFRepo != "" && m.Revision != "" && m.Image != ""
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
	if m.EngineName() == EngineLlamaCpp {
		return "llama.cpp"
	}
	return "vLLM"
}

// ContextArg is the engine's argument that sets the context it serves.
func (m Model) ContextArg() string {
	if m.EngineName() == EngineLlamaCpp {
		return "--ctx-size"
	}
	return "--max-model-len"
}

// MaxOutputFor is the most one answer may take from a context: a quarter of
// it, at most 32768 tokens (PLAN.md, Contracts: Model catalog).
func MaxOutputFor(context int) int { return min(context/4, 32768) }

// WithContext returns the model served with context tokens: its engine's
// context argument and its token limits set to match.
func (m Model) WithContext(context int) Model {
	arg, value := m.ContextArg(), strconv.Itoa(context)
	args := slices.Clone(m.Args)
	if i := slices.Index(args, arg); i >= 0 && i+1 < len(args) {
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

// Fallback is a Bedrock model used while the GPU is cold, draining or full.
type Fallback struct {
	BedrockModelID string             `yaml:"bedrock_model_id"`
	Routing        Routing            `yaml:"routing"`
	Endpoint       Endpoint           `yaml:"endpoint"`
	Profiles       map[Routing]string `yaml:"profiles,omitempty"` // inference profile ID per routing: geo, global
	Context        int                `yaml:"context"`
	MaxOutput      int                `yaml:"max_output"`

	// Prices in USD per 1M tokens. Zero means not known yet.
	PriceInPer1M         float64 `yaml:"price_in_per_1m,omitempty"`
	PriceOutPer1M        float64 `yaml:"price_out_per_1m,omitempty"`
	PriceCacheReadPer1M  float64 `yaml:"price_cache_read_per_1m,omitempty"`
	PriceCacheWritePer1M float64 `yaml:"price_cache_write_per_1m,omitempty"`
	PriceDate            string  `yaml:"price_date,omitempty"` // YYYY-MM-DD the prices were read
}

// GPUProfile is the hardware a model runs on.
type GPUProfile struct {
	InstanceTypes []string `yaml:"instance_types"`
	RootGB        int      `yaml:"root_gb"`
}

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
