package config

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/momoElbn/vramless/internal/private"
)

// contractYAML returns the config example from PLAN.md, Contracts: Config,
// so that the documented contract and the code can't drift apart.
func contractYAML(t *testing.T) []byte {
	t.Helper()
	plan, err := os.ReadFile("../../PLAN.md")
	if err != nil {
		t.Fatalf("read PLAN.md: %v", err)
	}
	_, section, ok := strings.Cut(string(plan), "### Config `~/.vramless/config.yaml`")
	if !ok {
		t.Fatal("PLAN.md has no Config contract section")
	}
	_, block, ok := strings.Cut(section, "```yaml\n")
	if !ok {
		t.Fatal("the Config contract has no yaml block")
	}
	block, _, _ = strings.Cut(block, "```")
	return []byte(block)
}

func TestContractExampleIsTheDefaults(t *testing.T) {
	c, err := Parse(contractYAML(t))
	if err != nil {
		t.Fatalf("Parse(contract example): %v", err)
	}
	want := &Config{Stacks: map[string]Stack{"dev": Defaults()}}
	if !reflect.DeepEqual(c, want) {
		t.Errorf("contract example = %+v\nwant the defaults %+v", c, want)
	}
}

func TestLoadMissingOrEmptyFile(t *testing.T) {
	dir := t.TempDir()
	empty := filepath.Join(dir, "empty.yaml")
	if err := os.WriteFile(empty, []byte("# nothing yet\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{filepath.Join(dir, "missing.yaml"), empty} {
		c, err := Load(path)
		if err != nil {
			t.Fatalf("Load(%s): %v", filepath.Base(path), err)
		}
		want := &Config{Stacks: map[string]Stack{DefaultStackName: Defaults()}}
		if !reflect.DeepEqual(c, want) {
			t.Errorf("Load(%s) = %+v, want one dev stack with defaults", filepath.Base(path), c)
		}
	}
}

func TestPartialStacksTakeDefaults(t *testing.T) {
	c, err := Parse([]byte(`
stacks:
  dev:
    idle_timeout: 5m
  prod:
    region: ca-west-1
    cold_policy: wait
    fallback: off
    gateway: { listen: 127.0.0.1:5151 }
`))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	dev := Defaults()
	dev.IdleTimeout = Duration(5 * time.Minute)
	prod := Defaults()
	prod.Region = "ca-west-1"
	prod.ColdPolicy = ColdWait
	prod.Fallback = FallbackOff
	prod.Gateway.Listen = "127.0.0.1:5151"
	// A stack without provider was written before it existed: it keeps Bedrock.
	dev.Provider, prod.Provider = ProviderBedrock, ProviderBedrock
	want := map[string]Stack{"dev": dev, "prod": prod}
	if !reflect.DeepEqual(c.Stacks, want) {
		t.Errorf("stacks = %+v\nwant %+v", c.Stacks, want)
	}
}

func TestRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "config.yaml")
	in := &Config{Stacks: map[string]Stack{"dev": Defaults(), "team-a": Defaults()}}
	s := in.Stacks["team-a"]
	s.Mode = ModeTeam
	s.MaxUptime = Duration(90 * time.Minute)
	s.ColdPolicy = ColdError
	s.Telemetry.OTLPEndpoint = "http://127.0.0.1:4317"
	in.Stacks["team-a"] = s

	if err := Save(path, in); err != nil {
		t.Fatalf("Save: %v", err)
	}
	out, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !reflect.DeepEqual(out, in) {
		t.Errorf("round trip changed the config:\n got %+v\nwant %+v", out, in)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"idle_timeout: 15m\n", "max_uptime: 1h30m\n", "listen: 127.0.0.1:4141\n"} {
		if !strings.Contains(string(data), want) {
			t.Errorf("saved file lacks %q:\n%s", want, data)
		}
	}
	for _, p := range []string{path, filepath.Dir(path)} {
		if err := private.Check(p); err != nil {
			t.Error(err)
		}
	}

	// Saving again gives the same bytes: maps are written in sorted order.
	if err := Save(path, out); err != nil {
		t.Fatalf("second Save: %v", err)
	}
	again, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(again) != string(data) {
		t.Errorf("second Save wrote different bytes:\n%s\nfirst:\n%s", again, data)
	}
}

func TestSaveRefusesInvalidConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	bad := Defaults()
	bad.Region = "Canada"
	if err := Save(path, &Config{Stacks: map[string]Stack{"dev": bad}}); err == nil {
		t.Fatal("Save of an invalid config: want an error, got nil")
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("Save of an invalid config left a file behind (stat: %v)", err)
	}
}

func TestCurrentAppliesEnvOverrides(t *testing.T) {
	prod := Defaults()
	prod.Region = "ca-west-1"
	c := &Config{Stacks: map[string]Stack{"dev": Defaults(), "prod": prod}}

	tests := []struct {
		name       string
		env        map[string]string
		wantStack  string
		wantRegion string
		wantErr    error
	}{
		{name: "defaults to dev", wantStack: "dev", wantRegion: "ca-central-1"},
		{name: "VRAMLESS_STACK selects", env: map[string]string{EnvStack: "prod"}, wantStack: "prod", wantRegion: "ca-west-1"},
		{name: "VRAMLESS_REGION overrides", env: map[string]string{EnvRegion: "us-east-2"}, wantStack: "dev", wantRegion: "us-east-2"},
		{name: "both", env: map[string]string{EnvStack: "prod", EnvRegion: "eu-west-2"}, wantStack: "prod", wantRegion: "eu-west-2"},
		{name: "unknown stack", env: map[string]string{EnvStack: "staging"}, wantErr: ErrStackNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			name, s, err := c.Current(func(k string) string { return tt.env[k] })
			if tt.wantErr != nil {
				if !errors.Is(err, tt.wantErr) {
					t.Fatalf("Current: err = %v, want %v", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("Current: %v", err)
			}
			if name != tt.wantStack || s.Region != tt.wantRegion {
				t.Errorf("Current = %s in %s, want %s in %s", name, s.Region, tt.wantStack, tt.wantRegion)
			}
		})
	}

	// The overrides never reach the config itself, so Save can't persist them.
	if c.Stacks["dev"].Region != "ca-central-1" || c.Stacks["prod"].Region != "ca-west-1" {
		t.Errorf("Current changed the config: %+v", c.Stacks)
	}
}

func TestCurrentRejectsBadRegionOverride(t *testing.T) {
	c := &Config{Stacks: map[string]Stack{"dev": Defaults()}}
	_, _, err := c.Current(func(k string) string {
		if k == EnvRegion {
			return "canada"
		}
		return ""
	})
	if err == nil || !strings.Contains(err.Error(), EnvRegion) {
		t.Errorf("Current with a bad VRAMLESS_REGION: err = %v, want one naming %s", err, EnvRegion)
	}
}

func TestParseRejects(t *testing.T) {
	tests := []struct {
		name, yaml, want string
	}{
		{"unknown key", "stacks:\n  dev:\n    idle_timout: 5m\n", "idle_timout"},
		{"duration without unit", "stacks:\n  dev:\n    idle_timeout: 900\n", "needs a unit"},
		{"bad duration", "stacks:\n  dev:\n    idle_timeout: soon\n", "invalid duration"},
		{"negative duration", "stacks:\n  dev:\n    wait_timeout: -1m\n", "wait_timeout -1m: must be positive"},
		{"bad mode", "stacks:\n  dev:\n    mode: swarm\n", `mode "swarm"`},
		{"cluster mode is gone", "stacks:\n  dev:\n    mode: cluster\n", `mode "cluster": want solo or team`},
		{"bad routing", "stacks:\n  dev:\n    routing: nearest\n", `routing "nearest": want auto, country or global`},
		{"bad cold policy", "stacks:\n  dev:\n    cold_policy: retry\n", `cold_policy "retry"`},
		{"fallback policy without fallback", "stacks:\n  dev:\n    fallback: off\n", "cold_policy fallback needs a fallback"},
		{"bad region", "stacks:\n  dev:\n    region: Canada\n", `region "Canada"`},
		{"listen without port", "stacks:\n  dev:\n    gateway: { listen: 127.0.0.1 }\n", "gateway.listen"},
		{"listen port out of range", "stacks:\n  dev:\n    gateway: { listen: '127.0.0.1:70000' }\n", "port must be"},
		{"listen without host", "stacks:\n  dev:\n    gateway: { listen: ':4141' }\n", "give a host"},
		{"bad model", "stacks:\n  dev:\n    model: Qwen 4\n", `model "Qwen 4"`},
		{"uppercase stack name", "stacks:\n  Dev: {}\n", `stack name "Dev"`},
		{"long stack name", "stacks:\n  a-very-long-stack-name-x: {}\n", "stack name"},
		{"not a mapping", "stacks: [dev]\n", "parse config"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Parse([]byte(tt.yaml))
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("Parse: err = %v, want one containing %q", err, tt.want)
			}
		})
	}
}

func TestDurationString(t *testing.T) {
	for d, want := range map[time.Duration]string{
		15 * time.Minute:                      "15m",
		12 * time.Hour:                        "12h",
		90 * time.Minute:                      "1h30m",
		45 * time.Second:                      "45s",
		time.Hour + 30*time.Second:            "1h0m30s",
		1500 * time.Millisecond:               "1.5s",
		0:                                     "0s",
		10*time.Minute + 500*time.Millisecond: "10m0.5s",
	} {
		if got := Duration(d).String(); got != want {
			t.Errorf("Duration(%v).String() = %q, want %q", d, got, want)
		}
	}
}

func TestDefaultPath(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home) // where Windows looks for it
	got, err := DefaultPath()
	if err != nil {
		t.Fatalf("DefaultPath: %v", err)
	}
	if want := filepath.Join(home, ".vramless", "config.yaml"); got != want {
		t.Errorf("DefaultPath() = %q, want %q", got, want)
	}
}

func TestProviderHybridAndAPIs(t *testing.T) {
	c, err := Parse([]byte(`
apis:
  my-qwen: { base_url: "https://api.example.com/v1", model: qwen4-max, location: Singapore, context: 262144, max_output: 32768 }
stacks:
  dev: { provider: openrouter, fallback: my-qwen, hybrid: sonnet }
`))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if s := c.Stacks["dev"]; s.Provider != ProviderOpenRouter || s.Fallback != "my-qwen" || s.Hybrid != "sonnet" {
		t.Errorf("dev = %+v", s)
	}
	if a := c.APIs["my-qwen"]; a.Model != "qwen4-max" || a.Context != 262144 {
		t.Errorf("apis = %+v", c.APIs)
	}
	for _, tc := range []struct{ name, yaml, want string }{
		{"provider", "stacks: { dev: { provider: groq } }", "want openrouter or bedrock"},
		{"hybrid", "stacks: { dev: { hybrid: Big Model } }", "hybrid"},
		{"routing without bedrock", "stacks: { dev: { provider: openrouter, routing: country } }", "routing picks a Bedrock inference profile"},
		{"plain http", `apis: { a: { base_url: "http://api.example.com/v1", model: m, location: x } }`, "use https://"},
		{"credentials", `apis: { a: { base_url: "https://u:p@api.example.com/v1", model: m, location: x } }`, "no credentials"},
		{"no model", `apis: { a: { base_url: "https://api.example.com/v1", location: x } }`, "model is missing"},
		{"no location", `apis: { a: { base_url: "https://api.example.com/v1", model: m } }`, "location is missing"},
		{"off", `apis: { "off": { base_url: "https://api.example.com/v1", model: m, location: x } }`, "not off"},
		{"backups through openrouter", "stacks: { dev: { provider: openrouter, backups: [glm-5] } }", "backups answer through Bedrock"},
		{"backups without a fallback", "stacks: { dev: { fallback: \"off\", cold_policy: wait, backups: [glm-5] } }", "backups answer through Bedrock"},
		{"backup twice", "stacks: { dev: { backups: [glm-5, glm-5] } }", "listed twice"},
		{"backup is the fallback", "stacks: { dev: { backups: [ergo] } }", "is the fallback"},
		{"backup off", "stacks: { dev: { backups: [\"off\"] } }", "not a catalog fallback name"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Parse([]byte(tc.yaml))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("Parse = %v, want an error with %q", err, tc.want)
			}
		})
	}
	// Backups round-trip, and a stack without them has none.
	c, err = Parse([]byte("stacks: { dev: { backups: [kimi-k2.5, glm-5] }, prod: {} }"))
	if err != nil {
		t.Fatal(err)
	}
	if got := c.Stacks["dev"].Backups; len(got) != 2 || got[0] != "kimi-k2.5" || got[1] != "glm-5" {
		t.Errorf("dev backups = %v", got)
	}
	if got := c.Stacks["prod"].Backups; got != nil {
		t.Errorf("prod backups = %v, want none", got)
	}
	// routing: country is fine with Bedrock.
	if _, err := Parse([]byte("stacks: { dev: { provider: bedrock, routing: country } }")); err != nil {
		t.Errorf("bedrock with routing country: %v", err)
	}
}

func TestConfigured(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	if Configured(path, "dev") {
		t.Error("a missing file has a stack")
	}
	if err := os.WriteFile(path, []byte("stacks:\n  work:\n    model: dev-tiny\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if !Configured(path, "work") || Configured(path, "dev") {
		t.Error("Configured doesn't follow the file's stacks")
	}
}

// gpu: off is a stack with a frontier model and nothing else (D24).
func TestGPUOff(t *testing.T) {
	c, err := Parse([]byte("stacks:\n  dev:\n    gpu: \"off\"\n    fallback: kimi-k3.1\n"))
	if err != nil {
		t.Fatal(err)
	}
	if s := c.Stacks["dev"]; !s.NoGPU() || s.Fallback != "kimi-k3.1" {
		t.Errorf("stack = %+v", s)
	}
	// A stack with a GPU has no gpu key in its file.
	d := Defaults()
	out := mustSave(t, &Config{Stacks: map[string]Stack{"dev": d}})
	if strings.Contains(out, "gpu:") {
		t.Errorf("a stack with a GPU wrote gpu:\n%s", out)
	}
	for name, tc := range map[string]struct{ yaml, want string }{
		"no frontier model": {"gpu: \"off\"\n    fallback: \"off\"", "can't be off"},
		"hybrid":            {"gpu: \"off\"\n    hybrid: ergo", "set hybrid to off"},
		"unknown value":     {"gpu: maybe", "want on or off"},
	} {
		if _, err := Parse([]byte("stacks:\n  dev:\n    " + tc.yaml + "\n")); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: err = %v, want %q", name, err, tc.want)
		}
	}
}

func mustSave(t *testing.T, c *Config) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := Save(path, c); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// context and max_output are what opencode is told for a frontier-only stack's
// model; a GPU stack's limits are its model's own.
func TestContextAndMaxOutputBelongToAFrontierOnlyStack(t *testing.T) {
	c, err := Parse([]byte("stacks:\n  dev:\n    gpu: \"off\"\n    fallback: kimi-k3.1\n    context: 200000\n    max_output: 32768\n"))
	if err != nil {
		t.Fatal(err)
	}
	if s := c.Stacks["dev"]; s.Context != 200000 || s.MaxOutput != 32768 {
		t.Errorf("stack = %+v", s)
	}
	if out := mustSave(t, c); !strings.Contains(out, "context: 200000") || !strings.Contains(out, "max_output: 32768") {
		t.Errorf("the limits weren't saved:\n%s", out)
	}
	// Left out when unset, so an existing file doesn't grow keys.
	if out := mustSave(t, &Config{Stacks: map[string]Stack{"dev": Defaults()}}); strings.Contains(out, "context:") || strings.Contains(out, "max_output:") {
		t.Errorf("a stack without limits wrote them:\n%s", out)
	}
	for name, tc := range map[string]struct{ yaml, want string }{
		"with a GPU":        {"context: 200000", "frontier-only stack's model"},
		"max_output alone":  {"max_output: 4096", "frontier-only stack's model"},
		"negative":          {"gpu: \"off\"\n    context: -1", "can't be negative"},
		"output above":      {"gpu: \"off\"\n    context: 1000\n    max_output: 1000", "must be below context"},
		"output over input": {"gpu: \"off\"\n    context: 1000\n    max_output: 2000", "must be below context"},
	} {
		if _, err := Parse([]byte("stacks:\n  dev:\n    " + tc.yaml + "\n")); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: err = %v, want %q", name, err, tc.want)
		}
	}
}
