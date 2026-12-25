// Package config loads and saves the user configuration,
// ~/.vramless/config.yaml (PLAN.md, Contracts: Config).
package config

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/momoElbn/vramless/internal/catalog"
	"github.com/momoElbn/vramless/internal/private"
)

// Environment variables that override the file for one run. They are never
// saved.
const (
	EnvStack  = "VRAMLESS_STACK"  // selects the current stack
	EnvRegion = "VRAMLESS_REGION" // overrides the current stack's region
)

// DefaultStackName is the stack used when VRAMLESS_STACK is not set.
const DefaultStackName = "dev"

// FallbackOff disables the fallback backend.
const FallbackOff = "off"

// Mode is how a stack runs: one person, or a team sharing one GPU.
type Mode string

// Modes.
const (
	ModeSolo Mode = "solo"
	ModeTeam Mode = "team"
)

// ColdPolicy is what the gateway does with a request while the GPU is cold.
type ColdPolicy string

// Cold policies.
const (
	ColdFallback ColdPolicy = "fallback" // send it to the fallback backend
	ColdWait     ColdPolicy = "wait"     // queue it until the GPU is ready
	ColdError    ColdPolicy = "error"    // answer 503 with Retry-After
)

// Provider is where the catalog's frontier models are reached (docs/decisions.md,
// D20).
type Provider string

// Providers.
const (
	ProviderBedrock    Provider = "bedrock"    // the default: in the stack's own AWS account
	ProviderOpenRouter Provider = "openrouter" // one key for many models, billed by OpenRouter
)

// GPUMode says whether a stack has a GPU of its own.
type GPUMode string

// GPU modes. An empty value is GPUOn, so that a stack with a GPU keeps its
// config file as it was.
const (
	GPUOn  GPUMode = "on"
	GPUOff GPUMode = "off" // the fourth mode: frontier models only (Phase 10D)
)

// HybridOff turns hybrid mode off.
const HybridOff = "off"

// Regions are the AWS Regions Vramless offers and is tested against, the
// default first (Phase 11B). A stack whose config names another by hand still
// loads.
var Regions = []string{"ca-central-1", "us-east-1", "us-east-2", "us-west-2"}

// ErrStackNotFound is returned when the selected stack isn't in the file.
var ErrStackNotFound = errors.New("stack not found")

// Config is the whole file.
type Config struct {
	Stacks map[string]Stack `yaml:"stacks"`
	// APIs are the person's own OpenAI-compatible endpoints, by name. A
	// stack's fallback or hybrid may name one.
	APIs map[string]API `yaml:"apis,omitempty"`
}

// API is an OpenAI-compatible endpoint the person pays for. Its key is in
// SSM, never here.
type API struct {
	// BaseURL is its OpenAI base URL, https://…/v1.
	BaseURL string `yaml:"base_url"`
	// Model is the provider's name for the model.
	Model string `yaml:"model"`
	// Location is where the provider processes requests, as the person
	// states it.
	Location string `yaml:"location"`
	// Context and MaxOutput are the model's limits in tokens; zero when not
	// given.
	Context   int `yaml:"context,omitempty"`
	MaxOutput int `yaml:"max_output,omitempty"`
}

// Stack is one deployment: a region, a model and how the gateway treats it.
type Stack struct {
	Region string `yaml:"region"`
	Mode   Mode   `yaml:"mode"`
	// GPU is "off" for a stack with no GPU: its frontier model, the
	// fallback's name, answers everything, and nothing but the gateway and
	// the API key is made (D24). Empty or "on" is a stack with a GPU.
	GPU         GPUMode    `yaml:"gpu,omitempty"`
	Model       string     `yaml:"model"`
	IdleTimeout Duration   `yaml:"idle_timeout"`
	MaxUptime   Duration   `yaml:"max_uptime"`
	ColdPolicy  ColdPolicy `yaml:"cold_policy"`
	WaitTimeout Duration   `yaml:"wait_timeout"`
	Fallback    string     `yaml:"fallback"`
	// Provider is where the catalog's frontier models are reached. A stack
	// written before it existed has none in the file, and keeps Bedrock.
	Provider Provider `yaml:"provider"`
	// Backups are the catalog's frontier models that answer, through
	// Bedrock, when the fallback is busy (D22). None: the fallback alone,
	// retried for a short while.
	Backups []string `yaml:"backups,omitempty"`
	// Hybrid is the frontier model that answers opencode's plan agent, or
	// off (Phase 10B serves it).
	Hybrid  string          `yaml:"hybrid"`
	Routing catalog.Routing `yaml:"routing"`
	// Context and MaxOutput, on a stack with no GPU, are the token limits
	// opencode is told for its frontier model, in place of the catalog's. A
	// smaller context makes opencode compact a session sooner, which on a
	// model billed per token makes each request cheaper. Zero: the catalog's.
	// Both are needed when the catalog has no limit for the model. The gateway
	// doesn't enforce them: they are what opencode plans around.
	Context    int       `yaml:"context,omitempty"`
	MaxOutput  int       `yaml:"max_output,omitempty"`
	Gateway    Gateway   `yaml:"gateway"`
	Telemetry  Telemetry `yaml:"telemetry"`
	SessionGap Duration  `yaml:"session_gap"`
	// Team is this machine's copy of the member's identity on a Team-tier
	// stack (Phase 12): the generated user id, the chosen username and the
	// reserved context. The shared truth is the team's DynamoDB table; this
	// is cached so the gateway and opencode need no AWS call to start. It is
	// set by `vramless up --tier team` and `vramless team`, never hand-edited
	// to change membership.
	Team *Team `yaml:"team,omitempty"`
}

// Team is a member's identity on a Team-tier stack (Phase 12).
type Team struct {
	// User is the generated, immutable user id.
	User string `yaml:"user"`
	// Username is the display name the member chose.
	Username string `yaml:"username"`
	// Context is the reserved context in tokens (524288 or 1048576).
	Context int `yaml:"context"`
}

// NoGPU reports a frontier-only stack (gpu: off).
func (s Stack) NoGPU() bool { return s.GPU == GPUOff }

// IsTeam reports whether the stack is a Team-tier stack (Phase 12).
func (s Stack) IsTeam() bool { return s.Mode == ModeTeam }

// Gateway configures the local OpenAI-compatible gateway.
type Gateway struct {
	Listen string `yaml:"listen"`
}

// Telemetry configures tracing export. An empty endpoint turns it off.
type Telemetry struct {
	OTLPEndpoint string `yaml:"otlp_endpoint"`
}

// Defaults returns a stack with every value from the contract.
func Defaults() Stack {
	return Stack{
		Region:      "ca-central-1",
		Mode:        ModeSolo,
		Model:       "qwen4-35b",
		IdleTimeout: Duration(15 * time.Minute),
		MaxUptime:   Duration(12 * time.Hour),
		ColdPolicy:  ColdFallback,
		WaitTimeout: Duration(10 * time.Minute),
		Fallback:    "ergo",
		Provider:    ProviderBedrock,
		Hybrid:      HybridOff,
		Routing:     catalog.RoutingAuto,
		Gateway:     Gateway{Listen: "127.0.0.1:4141"},
		SessionGap:  Duration(30 * time.Minute),
	}
}

// DefaultPath returns ~/.vramless/config.yaml.
func DefaultPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("find home directory: %w", err)
	}
	return filepath.Join(home, ".vramless", "config.yaml"), nil
}

// Load reads the file at path. A missing or empty file gives one "dev"
// stack with the defaults. Keys missing from a stack take their defaults;
// unknown keys are errors.
func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		data = nil
	} else if err != nil {
		return nil, fmt.Errorf("read config: %w", err)
	}
	c, err := Parse(data)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return c, nil
}

// Configured reports whether the file at path has a stack called name: one a
// person set up (init, or an up that saved its flags). Load gives a missing
// file a default "dev" stack, which this says isn't one.
func Configured(path, name string) bool {
	data, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	var raw struct {
		Stacks map[string]any `yaml:"stacks"`
	}
	if yaml.Unmarshal(data, &raw) != nil {
		return false
	}
	_, ok := raw.Stacks[name]
	return ok
}

// Parse decodes and validates a config file's contents. See Load.
func Parse(data []byte) (*Config, error) {
	var c Config
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&c); err != nil && !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("parse config: %w", err)
	}
	if len(c.Stacks) == 0 {
		c.Stacks = map[string]Stack{DefaultStackName: Defaults()}
	}
	for name, s := range c.Stacks {
		// The file predates the provider key: its frontier models were on
		// Bedrock, and stay there until `vramless init` asks.
		setIfZero(&s.Provider, ProviderBedrock)
		s.fillDefaults()
		c.Stacks[name] = s
	}
	if err := c.Validate(); err != nil {
		return nil, err
	}
	return &c, nil
}

// Save validates c and writes it to path atomically, with mode 0600 in a
// directory with mode 0700.
func Save(path string, c *Config) error {
	if err := c.Validate(); err != nil {
		return err
	}
	var buf bytes.Buffer
	buf.WriteString("# Vramless configuration. Unknown keys are rejected; see PLAN.md, Contracts: Config.\n")
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(c); err != nil {
		return fmt.Errorf("encode config: %w", err)
	}
	if err := enc.Close(); err != nil {
		return fmt.Errorf("encode config: %w", err)
	}

	dir := filepath.Dir(path)
	if err := private.MkdirAll(dir); err != nil {
		return fmt.Errorf("create config directory: %w", err)
	}
	tmp, err := os.CreateTemp(dir, ".config-*.yaml") // created with mode 0600
	if err != nil {
		return fmt.Errorf("write config: %w", err)
	}
	defer os.Remove(tmp.Name()) // a no-op after the rename
	if _, err := tmp.Write(buf.Bytes()); err != nil {
		_ = tmp.Close() // report the earlier error
		return fmt.Errorf("write config: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close() // report the earlier error
		return fmt.Errorf("write config: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("write config: %w", err)
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return fmt.Errorf("write config: %w", err)
	}
	return nil
}

// Current returns the stack selected by VRAMLESS_STACK (default "dev"),
// with VRAMLESS_REGION applied. getenv is usually os.Getenv. The overrides
// change only the returned copy, never c.
func (c *Config) Current(getenv func(string) string) (string, Stack, error) {
	name := getenv(EnvStack)
	if name == "" {
		name = DefaultStackName
	}
	s, ok := c.Stacks[name]
	if !ok {
		return name, Stack{}, fmt.Errorf("%w: %q (the config has: %s)", ErrStackNotFound, name, strings.Join(c.stackNames(), ", "))
	}
	if r := getenv(EnvRegion); r != "" {
		if !regionRE.MatchString(r) {
			return name, Stack{}, fmt.Errorf("%s=%q is not an AWS region name", EnvRegion, r)
		}
		s.Region = r
	}
	return name, s, nil
}

// Validate checks every stack.
func (c *Config) Validate() error {
	var errs []error
	for _, name := range slices.Sorted(maps.Keys(c.APIs)) {
		if err := c.APIs[name].Validate(name); err != nil {
			errs = append(errs, err)
		}
	}
	for _, name := range c.stackNames() {
		if !stackNameRE.MatchString(name) {
			errs = append(errs, fmt.Errorf("stack name %q: use 1 to %d lowercase letters, digits or hyphens, starting with a letter (it goes into AWS resource names)", name, maxStackName))
			continue
		}
		s := c.Stacks[name]
		if err := s.Validate(); err != nil {
			errs = append(errs, fmt.Errorf("stack %q: %w", name, err))
		}
		_, fb := c.APIs[s.Fallback]
		_, hy := c.APIs[s.Hybrid]
		if s.Routing != catalog.RoutingAuto && s.Provider != ProviderBedrock && !fb && !hy && s.Fallback != FallbackOff {
			errs = append(errs, fmt.Errorf("stack %q: routing %s: routing picks a Bedrock inference profile, and the provider is %s; remove it, or set provider: bedrock", name, s.Routing, s.Provider))
		}
		if len(s.Backups) > 0 && (s.Provider != ProviderBedrock || fb || s.Fallback == FallbackOff) {
			errs = append(errs, fmt.Errorf("stack %q: backups answer through Bedrock when a catalog fallback is busy there; they need provider: bedrock and a catalog fallback, so remove them", name))
		}
	}
	return errors.Join(errs...)
}

// Validate checks one stack's values.
func (s Stack) Validate() error {
	var errs []error
	if !regionRE.MatchString(s.Region) {
		errs = append(errs, fmt.Errorf("region %q is not an AWS region name", s.Region))
	}
	if !slices.Contains([]Mode{ModeSolo, ModeTeam}, s.Mode) {
		errs = append(errs, fmt.Errorf("mode %q: want solo or team", s.Mode))
	}
	if !slices.Contains([]GPUMode{"", GPUOn, GPUOff}, s.GPU) {
		errs = append(errs, fmt.Errorf("gpu %q: want on or off", s.GPU))
	}
	if !nameRE.MatchString(s.Model) {
		errs = append(errs, fmt.Errorf("model %q is not a catalog model ID", s.Model))
	}
	for _, d := range []struct {
		key string
		v   Duration
	}{
		{"idle_timeout", s.IdleTimeout},
		{"max_uptime", s.MaxUptime},
		{"wait_timeout", s.WaitTimeout},
		{"session_gap", s.SessionGap},
	} {
		if d.v <= 0 {
			errs = append(errs, fmt.Errorf("%s %s: must be positive", d.key, d.v))
		}
	}
	if !slices.Contains([]ColdPolicy{ColdFallback, ColdWait, ColdError}, s.ColdPolicy) {
		errs = append(errs, fmt.Errorf("cold_policy %q: want fallback, wait or error", s.ColdPolicy))
	}
	if !nameRE.MatchString(s.Fallback) {
		errs = append(errs, fmt.Errorf("fallback %q is not a catalog fallback name or off", s.Fallback))
	}
	if !slices.Contains([]Provider{ProviderOpenRouter, ProviderBedrock}, s.Provider) {
		errs = append(errs, fmt.Errorf("provider %q: want openrouter or bedrock", s.Provider))
	}
	if !nameRE.MatchString(s.Hybrid) {
		errs = append(errs, fmt.Errorf("hybrid %q is not a frontier model's name or off", s.Hybrid))
	}
	seen := map[string]bool{s.Fallback: true}
	for _, b := range s.Backups {
		switch {
		case !nameRE.MatchString(b) || b == FallbackOff:
			errs = append(errs, fmt.Errorf("backups: %q is not a catalog fallback name", b))
		case seen[b]:
			errs = append(errs, fmt.Errorf("backups: %s is the fallback or listed twice", b))
		}
		seen[b] = true
	}
	if !slices.Contains(catalog.Routings, s.Routing) {
		errs = append(errs, fmt.Errorf("routing %q: want auto, country or global", s.Routing))
	}
	if s.ColdPolicy == ColdFallback && s.Fallback == FallbackOff {
		errs = append(errs, errors.New("cold_policy fallback needs a fallback; set fallback to a catalog fallback, or cold_policy to wait or error"))
	}
	switch {
	case s.Context < 0 || s.MaxOutput < 0:
		errs = append(errs, fmt.Errorf("context %d and max_output %d: they can't be negative", s.Context, s.MaxOutput))
	case s.MaxOutput > 0 && s.Context > 0 && s.MaxOutput >= s.Context:
		errs = append(errs, fmt.Errorf("max_output %d must be below context %d", s.MaxOutput, s.Context))
	case (s.Context > 0 || s.MaxOutput > 0) && !s.NoGPU():
		errs = append(errs, errors.New("context and max_output set the limits opencode is told for a frontier-only stack's model (gpu: off); with a GPU, the model's limits are its own"))
	}
	if s.NoGPU() {
		// Nothing to fall back from, and nothing to plan apart from.
		if s.Fallback == FallbackOff {
			errs = append(errs, errors.New("gpu off: the fallback names the frontier model that answers everything, so it can't be off"))
		}
		if s.Hybrid != HybridOff {
			errs = append(errs, errors.New("gpu off: hybrid mode splits work between a GPU and a frontier model; with no GPU, set hybrid to off"))
		}
	}
	if s.Team != nil {
		if s.Team.User == "" {
			errs = append(errs, errors.New("team.user is empty: run `vramless up --tier team` to join"))
		}
		if s.Team.Context != 524288 && s.Team.Context != 1048576 {
			errs = append(errs, fmt.Errorf("team.context %d: want 524288 (512K) or 1048576 (1M)", s.Team.Context))
		}
	}
	if err := validateListen(s.Gateway.Listen); err != nil {
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

// fillDefaults sets every empty value to its default. None of the defaulted
// values has a meaningful zero.
func (s *Stack) fillDefaults() {
	d := Defaults()
	setIfZero(&s.Region, d.Region)
	setIfZero(&s.Mode, d.Mode)
	setIfZero(&s.Model, d.Model)
	setIfZero(&s.IdleTimeout, d.IdleTimeout)
	setIfZero(&s.MaxUptime, d.MaxUptime)
	setIfZero(&s.ColdPolicy, d.ColdPolicy)
	setIfZero(&s.WaitTimeout, d.WaitTimeout)
	setIfZero(&s.Fallback, d.Fallback)
	setIfZero(&s.Provider, d.Provider)
	setIfZero(&s.Hybrid, d.Hybrid)
	setIfZero(&s.Routing, d.Routing)
	setIfZero(&s.Gateway.Listen, d.Gateway.Listen)
	setIfZero(&s.SessionGap, d.SessionGap)
}

func setIfZero[T comparable](p *T, def T) {
	var zero T
	if *p == zero {
		*p = def
	}
}

// Validate checks an API's values; name is its key under apis.
func (a API) Validate(name string) error {
	var errs []error
	add := func(format string, args ...any) {
		errs = append(errs, fmt.Errorf("apis.%s: "+format, append([]any{name}, args...)...))
	}
	if !nameRE.MatchString(name) || name == FallbackOff || name == HybridOff {
		add("use lowercase letters, digits, dots and hyphens for the name, and not off")
	}
	if err := CheckAPIURL(a.BaseURL); err != nil {
		add("%v", err)
	}
	if strings.TrimSpace(a.Model) == "" {
		add("model is missing: the provider's name for the model")
	}
	if strings.TrimSpace(a.Location) == "" {
		add("location is missing: where the provider processes requests")
	}
	if a.Context < 0 || a.MaxOutput < 0 || (a.MaxOutput > 0 && a.MaxOutput >= a.Context) {
		add("context %d and max_output %d: max_output must be below context", a.Context, a.MaxOutput)
	}
	return errors.Join(errs...)
}

// CheckAPIURL accepts an HTTPS base URL with a host and no credentials,
// query or fragment.
func CheckAPIURL(s string) error {
	u, err := url.Parse(strings.TrimSpace(s))
	switch {
	case err != nil:
		return fmt.Errorf("base_url %q: %w", s, err)
	case u.Scheme != "https":
		return fmt.Errorf("base_url %q: use https://; the key is sent with every request", s)
	case u.Host == "":
		return fmt.Errorf("base_url %q: no host", s)
	case u.User != nil || u.RawQuery != "" || u.Fragment != "":
		return fmt.Errorf("base_url %q: no credentials, query or fragment", s)
	}
	return nil
}

func (c *Config) stackNames() []string {
	names := make([]string, 0, len(c.Stacks))
	for name := range c.Stacks {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

func validateListen(addr string) error {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("gateway.listen %q: want host:port: %w", addr, err)
	}
	if host == "" {
		return fmt.Errorf("gateway.listen %q: give a host, such as 127.0.0.1", addr)
	}
	if p, err := strconv.Atoi(port); err != nil || p < 1 || p > 65535 {
		return fmt.Errorf("gateway.listen %q: port must be 1 to 65535", addr)
	}
	return nil
}

// maxStackName keeps names such as vramless-<stack>-<resource> inside AWS
// limits, including the 32-character ones (target groups, load balancers).
const maxStackName = 20

var (
	stackNameRE = regexp.MustCompile(`^[a-z][a-z0-9-]{0,` + strconv.Itoa(maxStackName-1) + `}$`)
	regionRE    = regexp.MustCompile(`^[a-z]{2}(-[a-z]+)+-[0-9]+$`)
	nameRE      = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]*$`)
)
