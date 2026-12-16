// Package config loads and saves the user configuration,
// ~/.vramless/config.yaml (PLAN.md, Contracts: Config).
package config

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/momoElbn/vramless/internal/catalog"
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

// ErrStackNotFound is returned when the selected stack isn't in the file.
var ErrStackNotFound = errors.New("stack not found")

// Config is the whole file.
type Config struct {
	Stacks map[string]Stack `yaml:"stacks"`
}

// Stack is one deployment: a region, a model and how the gateway treats it.
type Stack struct {
	Region      string          `yaml:"region"`
	Mode        Mode            `yaml:"mode"`
	Model       string          `yaml:"model"`
	IdleTimeout Duration        `yaml:"idle_timeout"`
	MaxUptime   Duration        `yaml:"max_uptime"`
	ColdPolicy  ColdPolicy      `yaml:"cold_policy"`
	WaitTimeout Duration        `yaml:"wait_timeout"`
	Fallback    string          `yaml:"fallback"`
	Routing     catalog.Routing `yaml:"routing"`
	Gateway     Gateway         `yaml:"gateway"`
	Telemetry   Telemetry       `yaml:"telemetry"`
	SessionGap  Duration        `yaml:"session_gap"`
}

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
		Fallback:    "kimi-k3.1",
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
	if err := os.MkdirAll(dir, 0o700); err != nil {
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
	for _, name := range c.stackNames() {
		if !stackNameRE.MatchString(name) {
			errs = append(errs, fmt.Errorf("stack name %q: use 1 to %d lowercase letters, digits or hyphens, starting with a letter (it goes into AWS resource names)", name, maxStackName))
			continue
		}
		if err := c.Stacks[name].Validate(); err != nil {
			errs = append(errs, fmt.Errorf("stack %q: %w", name, err))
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
	if !slices.Contains(catalog.Routings, s.Routing) {
		errs = append(errs, fmt.Errorf("routing %q: want auto, country or global", s.Routing))
	}
	if s.ColdPolicy == ColdFallback && s.Fallback == FallbackOff {
		errs = append(errs, errors.New("cold_policy fallback needs a fallback; set fallback to a catalog fallback, or cold_policy to wait or error"))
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
