// Package catalog parses and validates the model catalog, models/catalog.yaml
// (PLAN.md, Contracts: Model catalog).
package catalog

import (
	"bytes"
	"errors"
	"fmt"
	"io"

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

// FallbackOff means "no fallback" wherever a fallback name is expected.
const FallbackOff = "off"

// Catalog is the whole file.
type Catalog struct {
	Models      []Model               `yaml:"models"`
	Fallbacks   map[string]Fallback   `yaml:"fallbacks"`
	GPUProfiles map[string]GPUProfile `yaml:"gpu_profiles"`
}

// Model is one self-hosted model and how vLLM serves it.
type Model struct {
	ID             string   `yaml:"id"`
	Status         Status   `yaml:"status"`
	HFRepo         string   `yaml:"hf_repo,omitempty"`
	Revision       string   `yaml:"revision,omitempty"` // a 40-character commit SHA
	ServedName     string   `yaml:"served_name,omitempty"`
	GPUProfile     string   `yaml:"gpu_profile"`
	VLLMImage      string   `yaml:"vllm_image,omitempty"` // pinned by @sha256: digest
	VLLMArgs       []string `yaml:"vllm_args,omitempty"`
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
	return m.HFRepo != "" && m.Revision != "" && m.VLLMImage != ""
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
