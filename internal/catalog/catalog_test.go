package catalog

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"testing/fstest"
)

// evalFiles holds the results file that makes testdata/valid.yaml's stable
// model valid.
var evalFiles = fstest.MapFS{
	"big-0123456789abcdef0123456789abcdef01234567-2026-12-13.json": {Data: []byte("{}")},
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
	if err := c.Validate(evalFiles); err != nil {
		t.Fatalf("Validate: %v", err)
	}

	if got := len(c.Models); got != 2 {
		t.Fatalf("%d models, want 2", got)
	}
	big, small := c.Models[0], c.Models[1]
	if !big.Enabled() || big.Status != StatusStable || big.FallbackName() != "sonnet" {
		t.Errorf("big = %+v: want enabled, stable, fallback sonnet", big)
	}
	wantArgs := []string{"--enable-prefix-caching", "--max-model-len", "auto"}
	if !reflect.DeepEqual(big.VLLMArgs, wantArgs) {
		t.Errorf("big.VLLMArgs = %q, want %q", big.VLLMArgs, wantArgs)
	}
	// Defaults, and "off" meaning no fallback.
	if small.Enabled() || small.Status != StatusCandidate || small.MaxConcurrency != 1 || small.FallbackName() != "" {
		t.Errorf("small = %+v: want not enabled, candidate, max_concurrency 1, no fallback", small)
	}

	f := c.Fallbacks["sonnet"]
	if f.Routing != RoutingGeo || f.Profiles[RoutingGeo] != "ca.example.model-1" || f.Endpoint != EndpointConverse {
		t.Errorf("fallback sonnet = %+v", f)
	}
	if f.PriceDate != "2026-12-13" {
		t.Errorf("price_date = %q, want the date as written", f.PriceDate)
	}
	if p := c.GPUProfiles["cpu"]; !reflect.DeepEqual(p.InstanceTypes, []string{"c7i.xlarge", "c6i.xlarge"}) || p.RootGB != 40 {
		t.Errorf("gpu profile cpu = %+v", p)
	}
}

func TestStableNeedsEvalResults(t *testing.T) {
	c, err := load(t, "testdata/valid.yaml")
	if err != nil {
		t.Fatal(err)
	}
	err = c.Validate(fstest.MapFS{"big-ffffffffffffffffffffffffffffffffffffffff-2026-12-13.json": {}})
	want := "status stable needs evals/results/big-0123456789abcdef0123456789abcdef01234567-*.json"
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("Validate without a matching eval file: err = %v, want %q", err, want)
	}
	// Without the eval files (an installed CLI), the evidence check is skipped.
	if err := c.Validate(nil); err != nil {
		t.Errorf("Validate(nil): %v", err)
	}
}

// Each fixture in testdata/invalid breaks exactly one rule.
func TestInvalidFixtures(t *testing.T) {
	want := map[string]string{
		// The four rules from the contract.
		"unpinned-revision":       `model "big": revision "main" is not pinned`,
		"unpinned-image":          `model "big": vllm_image "vllm/vllm-openai:latest" is not pinned`,
		"unknown-gpu-profile":     `model "small": gpu_profile "tpu" is not in gpu_profiles`,
		"unknown-fallback":        `model "big": fallback "opus" is not in fallbacks`,
		"stable-without-revision": `model "big": status stable needs a pinned revision`,
		// The shape of entries.
		"unknown-key":         "field max_concurency not found",
		"duplicate-id":        `model "big": listed twice`,
		"geo-without-profile": `fallback "sonnet": routing geo needs profiles.geo`,
		"price-without-date":  `fallback "sonnet": price_date ""`,
		"bad-status":          `model "big": status "beta"`,
		"bad-instance-type":   `gpu profile "gpu-96g": "g7e" is not an EC2 instance type`,
		"fallback-named-off":  `fallback "off": use lowercase`,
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
				err = c.Validate(evalFiles)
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
	if err := c.Validate(nil); err == nil || !strings.Contains(err.Error(), "has none") {
		t.Errorf("Validate(empty): err = %v, want one saying there are no models", err)
	}
}
