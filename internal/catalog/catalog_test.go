package catalog

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
)

// evalFiles holds the results file that makes testdata/valid.yaml's stable
// model valid.
var evalFiles = fstest.MapFS{
	"big-0123456789abcdef0123456789abcdef01234567-2026-12-13.json": {Data: []byte(`{
  "date": "2026-12-13",
  "model": "big",
  "hf_repo": "Example/Big-FP8",
  "revision": "0123456789abcdef0123456789abcdef01234567",
  "engine": "vllm",
  "image": "vllm/vllm-openai:v1@sha256:abababababababababababababababababababababababababababababababab",
  "args": ["--enable-prefix-caching", "--max-model-len", "auto"],
  "suite_version": "suitefixture",
  "pass": true
}`)},
	"README.md": {Data: []byte("not a result")},
}

func load(t *testing.T, path string) (*Catalog, error) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return Parse(data)
}

func TestValidCatalogLoads(t *testing.T) {
	c, err := load(t, "testdata/valid.yaml")
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if err := c.Validate(evalFiles, testSuite); err != nil {
		t.Fatalf("Validate: %v", err)
	}

	if got := len(c.Models); got != 3 {
		t.Fatalf("%d models, want 3", got)
	}
	big, small, gguf := c.Models[0], c.Models[1], c.Models[2]
	if !big.Enabled() || big.Status != StatusStable || big.FallbackName() != "sonnet" {
		t.Errorf("big = %+v: want enabled, stable, fallback sonnet", big)
	}
	wantArgs := []string{"--enable-prefix-caching", "--max-model-len", "auto"}
	if !reflect.DeepEqual(big.Args, wantArgs) {
		t.Errorf("big.Args = %q, want %q", big.Args, wantArgs)
	}
	if big.EngineName() != EngineVLLM || big.ContextArg() != "--max-model-len" || !big.Wants("any/file.safetensors") {
		t.Errorf("big: engine %s, context arg %s: want vllm's, and every file", big.EngineName(), big.ContextArg())
	}
	if gguf.EngineName() != EngineLlamaCpp || gguf.EngineTitle() != "llama.cpp" || gguf.ContextArg() != "--ctx-size" || !gguf.Enabled() {
		t.Errorf("gguf = %+v: want enabled, on llama.cpp", gguf)
	}
	if !gguf.Wants("Q4/Big-Q4-00002-of-00002.gguf") || gguf.Wants("Q8/Big-Q8.gguf") || gguf.Wants("README.md") {
		t.Errorf("gguf wants the wrong files: %q", gguf.Files)
	}
	// Defaults, and "off" meaning no fallback.
	if small.Enabled() || small.Status != StatusCandidate || small.MaxConcurrency != 1 || small.FallbackName() != "" {
		t.Errorf("small = %+v: want not enabled, candidate, max_concurrency 1, no fallback", small)
	}

	f := c.Fallbacks["sonnet"]
	if f.Profiles[GeoCanada] != "ca.example.model-1" || f.Endpoint != EndpointConverse || f.Family() != "example" {
		t.Errorf("fallback sonnet = %+v", f)
	}
	if want := (Prices{In: 1.25, Out: 2.5, CacheRead: 0.125, CacheWrite: 1.5}); f.Prices[GeoCanada] != want {
		t.Errorf("prices.ca = %+v, want %+v", f.Prices[GeoCanada], want)
	}
	if c.DefaultFallback() != "sonnet" {
		t.Errorf("DefaultFallback() = %q, want sonnet", c.DefaultFallback())
	}
	if o := c.Fallbacks["open"]; !o.OpenWeights || o.Retention != RetentionZero || o.MaxOutput != 0 {
		t.Errorf("fallback open = %+v: want open weights, zero retention, no max_output", o)
	}
	if f.PriceDate != "2026-12-13" {
		t.Errorf("price_date = %q, want the date as written", f.PriceDate)
	}
	if p := c.Models[1].Profile(); !reflect.DeepEqual(p.InstanceTypes, []string{"c7i.xlarge", "c6i.xlarge"}) || p.RootGB != 40 {
		t.Errorf("small profile = %+v", p)
	}
}

func TestStableNeedsEvalResults(t *testing.T) {
	c, err := load(t, "testdata/valid.yaml")
	if err != nil {
		t.Fatal(err)
	}
	err = c.Validate(fstest.MapFS{"big-ffffffffffffffffffffffffffffffffffffffff-2026-12-13.json": {}}, testSuite)
	want := "status stable needs evals/results/big-0123456789abcdef0123456789abcdef01234567-*.json"
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("Validate without a matching eval file: err = %v, want %q", err, want)
	}
	// Without the eval files (an installed CLI), the evidence check is skipped.
	if err := c.Validate(nil, ""); err != nil {
		t.Errorf("Validate(nil): %v", err)
	}
}

// Each fixture in testdata/invalid breaks exactly one rule.
func TestInvalidFixtures(t *testing.T) {
	want := map[string]string{
		// The four rules from the contract.
		"unpinned-revision":       `model "big": revision "main" is not pinned`,
		"unpinned-image":          `model "big": image "vllm/vllm-openai:latest" is not pinned`,
		"unknown-fallback":        `model "big": fallback "opus" is not in fallbacks`,
		"stable-without-revision": `model "big": status stable needs a pinned revision`,
		"images-without-reader":   `model "packed": images: its args leave the picture reader out`,
		// The shape of entries.
		"unknown-key":           "field max_concurency not found",
		"duplicate-id":          `model "big": listed twice`,
		"profile-not-the-model": `fallback "sonnet": profiles.global is "global.example.model-9", want "global.example.model-1"`,
		"no-profiles":           `fallback "sonnet": profiles: give at least one`,
		"two-defaults":          `fallbacks: exactly one entry is default: true, not 2 (other, sonnet)`,
		"price-without-date":    `fallback "sonnet": price_date ""`,
		"bad-status":            `model "big": status "beta"`,
		"bad-instance-type":     `instance_types: "g7e" is not an EC2 instance type`,
		"fallback-named-off":    `fallback "off": use lowercase`,
		// A model called in another Region.
		"call-in-wrong-country": `fallback "sonnet": call_in.ca "us-east-1": want an AWS Region in ca`,
		// The engine, and the files llama.cpp reads.
		"unknown-engine": `model "gguf": engine "tgi": want vllm, llamacpp or strata`,
		// Strata's settings.
		"strata-without-model":        `model "packed": engine strata needs MODEL=<build> in args`,
		"strata-reserved-setting":     `model "packed": args: PORT is set on the instance`,
		"strata-not-a-setting":        `model "packed": args: "--jinja" is not a NAME=value setting`,
		"strata-bad-link":             `model "packed": links: "../escape.gguf" -> "Q4/Big-Q4-00002-of-00002.gguf": want a file name`,
		"llamacpp-without-files":      `model "gguf": engine llamacpp needs files`,
		"llamacpp-model-not-in-files": `model "gguf": --model /models/Q8/Big-Q4-00001-of-00002.gguf is not under /models/ or not one of the files`,
		"bad-files-pattern":           `model "gguf": files: "../etc/*" is not a pattern`,
		// A model's token limits.
		"context-without-max-output": `model "small": context 32768 and max_output 0: set both`,
		"max-output-fills-context":   `model "small": context 4096 and max_output 4096: set both`,
	}
	files, err := filepath.Glob("testdata/invalid/*.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != len(want) {
		t.Errorf("%d fixtures in testdata/invalid, %d cases in this test: keep them in step", len(files), len(want))
	}
	for _, path := range files {
		name := strings.TrimSuffix(filepath.Base(path), ".yaml")
		t.Run(name, func(t *testing.T) {
			wantErr, ok := want[name]
			if !ok {
				t.Fatalf("no expected error for %s", path)
			}
			c, err := load(t, path)
			if err == nil {
				err = c.Validate(evalFiles, testSuite)
				// Validate joins one error per line: a fixture must break one rule.
				if n := strings.Count(fmt.Sprint(err), "\n") + 1; err != nil && n != 1 {
					t.Errorf("%d errors, want exactly 1:\n%v", n, err)
				}
			}
			if err == nil {
				t.Fatalf("want an error containing %q, got nil", wantErr)
			}
			if !strings.Contains(err.Error(), wantErr) {
				t.Errorf("err = %v\nwant one containing %q", err, wantErr)
			}
		})
	}
}

func TestParseEmpty(t *testing.T) {
	if _, err := Parse(nil); err == nil || !strings.Contains(err.Error(), "empty") {
		t.Errorf("Parse(nil): err = %v, want one saying the file is empty", err)
	}
}

func TestValidateEmptyCatalog(t *testing.T) {
	c, err := Parse([]byte("models: []\n"))
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Validate(nil, ""); err == nil || !strings.Contains(err.Error(), "has none") {
		t.Errorf("Validate(empty): err = %v, want one saying there are no models", err)
	}
}

// TestRoute pins the config contract's routings from ca-central-1, for a
// model with a Canada profile, one with only a US one, and one with only a
// global one.
func TestRoute(t *testing.T) {
	withCA := Fallback{Name: "Sonnet", Profiles: map[Geo]string{"ca": "ca.m", "us": "us.m", "global": "global.m"},
		Prices: map[Geo]Prices{"ca": {In: 2.2, Out: 11}}}
	withUS := Fallback{Name: "Kimi", Profiles: map[Geo]string{"us": "us.k", "global": "global.k"}}
	globalOnly := Fallback{Name: "Ergo", Profiles: map[Geo]string{"global": "global.e"}}
	tests := []struct {
		f       Fallback
		region  string
		routing Routing
		want    string // the profile, or "" for ErrNoRoute
	}{
		{withCA, "ca-central-1", RoutingAuto, "ca.m"},
		{withCA, "ca-central-1", RoutingCountry, "ca.m"},
		{withCA, "ca-central-1", RoutingGlobal, "global.m"},
		{withCA, "us-east-1", RoutingAuto, "us.m"},
		{withUS, "ca-central-1", RoutingAuto, "us.k"},
		{withUS, "ca-central-1", RoutingCountry, ""},
		{withUS, "us-west-2", RoutingCountry, "us.k"},
		{withUS, "ca-central-1", RoutingGlobal, "global.k"},
		{globalOnly, "ca-central-1", RoutingAuto, "global.e"},
		{globalOnly, "ca-central-1", RoutingCountry, ""},
		{globalOnly, "us-east-1", RoutingCountry, ""},
	}
	for _, tt := range tests {
		got, err := tt.f.Route(tt.region, tt.routing)
		switch {
		case tt.want == "" && !errors.Is(err, ErrNoRoute):
			t.Errorf("%s from %s, %s: got %+v, %v; want ErrNoRoute", tt.f.Name, tt.region, tt.routing, got, err)
		case tt.want != "" && (err != nil || got.ProfileID != tt.want):
			t.Errorf("%s from %s, %s: got %+v, %v; want %s", tt.f.Name, tt.region, tt.routing, got, err, tt.want)
		}
	}
	// A model called on demand in us-east-1: routing auto reaches it from
	// Canada, by its ID and in that Region; routing country doesn't.
	onDemand := Fallback{Name: "GLM", BedrockModelID: "zai.glm-5", CallIn: map[Geo]string{"us": "us-east-1"}, Prices: map[Geo]Prices{"us": {In: 1, Out: 3.2}}}
	if r, err := onDemand.Route("ca-central-1", RoutingAuto); err != nil || r.ProfileID != "zai.glm-5" || r.Region != "us-east-1" || r.Geo != GeoUS || r.Prices.In != 1 {
		t.Errorf("on demand from ca-central-1: %+v, %v", r, err)
	}
	for _, rt := range []Routing{RoutingCountry, RoutingGlobal} {
		if _, err := onDemand.Route("ca-central-1", rt); !errors.Is(err, ErrNoRoute) {
			t.Errorf("on demand, routing %s: %v, want ErrNoRoute", rt, err)
		}
	}
	if r, err := onDemand.Route("us-west-2", RoutingCountry); err != nil || r.Region != "us-east-1" || !r.OnDemand {
		t.Errorf("on demand from us-west-2, routing country: %+v, %v", r, err)
	}
	// A profile called in another Region: Ergo's us profile, from us-east-1.
	ergo := Fallback{Name: "Ergo", BedrockModelID: "amazon.ergo-1.0", Profiles: map[Geo]string{"us": "us.amazon.ergo-1.0", "global": "global.amazon.ergo-1.0"},
		CallIn: map[Geo]string{"us": "us-east-1"}}
	if r, err := ergo.Route("ca-central-1", RoutingAuto); err != nil || r.ProfileID != "us.amazon.ergo-1.0" || r.Region != "us-east-1" || r.OnDemand {
		t.Errorf("ergo from ca-central-1: %+v, %v", r, err)
	}
	if r, err := ergo.Route("ca-central-1", RoutingGlobal); err != nil || r.ProfileID != "global.amazon.ergo-1.0" || r.Region != "" {
		t.Errorf("ergo global: %+v, %v", r, err)
	}
	if r, _ := withCA.Route("ca-central-1", RoutingAuto); r.Geo != GeoCanada || r.Prices.In != 2.2 {
		t.Errorf("route = %+v: want the ca profile with its prices", r)
	}
	if _, err := withCA.Route("ca-central-1", "nearest"); err == nil || errors.Is(err, ErrNoRoute) {
		t.Errorf("an unknown routing: got %v, want a routing error", err)
	}
}

func TestFallbackProviders(t *testing.T) {
	bedrock := Fallback{Name: "B", BedrockModelID: "maker.b", Endpoint: EndpointConverse, Context: 1000,
		Profiles: map[Geo]string{GeoGlobal: "global.maker.b"}}
	for _, tc := range []struct {
		name    string
		f       Fallback
		wantErr string
	}{
		{"openrouter only", Fallback{Name: "O", OpenRouter: "maker/o", OpenRouterChecked: "2026-12-16", Context: 1000}, ""},
		{"bedrock only", bedrock, ""},
		{"both", func() Fallback { f := bedrock; f.OpenRouter, f.OpenRouterChecked = "maker/b", "2026-12-16"; return f }(), ""},
		{"backup not checked", func() Fallback { f := bedrock; f.Backup = 1; return f }(), "a backup must work on a new account"},
		{"backup checked", func() Fallback { f := bedrock; f.Backup, f.OutOfBoxChecked = 1, "2026-12-17"; return f }(), ""},
		{"neither", Fallback{Name: "N", Context: 1000}, "give openrouter, bedrock_model_id, or both"},
		{"bad id", Fallback{Name: "O", OpenRouter: "Maker O", OpenRouterChecked: "2026-12-16", Context: 1000}, "want OpenRouter's"},
		{"no date", Fallback{Name: "O", OpenRouter: "maker/o", Context: 1000}, "openrouter_checked"},
		{"date alone", Fallback{Name: "O", OpenRouterChecked: "2026-12-16", BedrockModelID: "maker.o", Endpoint: EndpointConverse,
			Context: 1000, Profiles: map[Geo]string{GeoUS: "us.maker.o"}}, "openrouter_checked without openrouter"},
		{"bedrock fields without bedrock", Fallback{Name: "O", OpenRouter: "maker/o", OpenRouterChecked: "2026-12-16", Context: 1000,
			Profiles: map[Geo]string{GeoUS: "us.maker.o"}}, "they need bedrock_model_id"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := errors.Join(tc.f.validate("m")...)
			switch {
			case tc.wantErr == "" && err != nil:
				t.Fatalf("validate: %v", err)
			case tc.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tc.wantErr)):
				t.Fatalf("validate = %v, want an error with %q", err, tc.wantErr)
			}
		})
	}
	c := &Catalog{Fallbacks: map[string]Fallback{"b": bedrock, "o": {OpenRouter: "maker/o"}}}
	if got := c.OnOpenRouter(); !reflect.DeepEqual(got, []string{"o"}) {
		t.Errorf("OnOpenRouter = %q, want [o]", got)
	}
	if !bedrock.OnBedrock() || bedrock.OnOpenRouter() {
		t.Error("a Bedrock-only model reports the wrong providers")
	}
}

// A Strata model's args are the image's settings: the context is one of them.
func TestStrataSettings(t *testing.T) {
	m := Model{ID: "packed", Engine: EngineStrata, Args: []string{"MODEL=UD-IQ4_XS", "KV=int8"}}
	if m.EngineTitle() != "Strata" || m.ContextArg() != "CONTEXT" || !m.LocalFiles() {
		t.Errorf("engine %q, context arg %q, local files %v", m.EngineTitle(), m.ContextArg(), m.LocalFiles())
	}
	got := m.WithContext(262144)
	if want := []string{"MODEL=UD-IQ4_XS", "KV=int8", "CONTEXT=262144"}; !reflect.DeepEqual(got.Args, want) {
		t.Errorf("WithContext(262144).Args = %q, want %q", got.Args, want)
	}
	got = got.WithContext(1048576)
	if want := []string{"MODEL=UD-IQ4_XS", "KV=int8", "CONTEXT=1048576"}; !reflect.DeepEqual(got.Args, want) {
		t.Errorf("a second WithContext: Args = %q, want %q", got.Args, want)
	}
	if got.Context != 1048576 || got.MaxOutput != 32768 {
		t.Errorf("context %d, max_output %d", got.Context, got.MaxOutput)
	}
	if v, ok := m.Setting("MODEL"); !ok || v != "UD-IQ4_XS" {
		t.Errorf("Setting(MODEL) = %q, %v", v, ok)
	}
	if !slices.Equal(m.Args, []string{"MODEL=UD-IQ4_XS", "KV=int8"}) {
		t.Errorf("WithContext changed the model's own args: %q", m.Args)
	}
	if (Model{Engine: EngineVLLM}).LocalFiles() {
		t.Error("vLLM reads its weights from S3, not the instance's disk")
	}
}
