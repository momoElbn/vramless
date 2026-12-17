// Package agent is vramless-agent, the program on the GPU instance (PLAN.md,
// Phase 7). It serves vLLM over TLS to the gateway, turns the instance off
// when nobody uses it, drains on a Spot interruption notice and mirrors the
// model's weights to S3 before vLLM starts.
package agent

import (
	"errors"
	"fmt"
	"path"
	"path/filepath"
	"strings"
	"time"
)

// Config is the agent's environment, /etc/vramless/agent.env (PLAN.md,
// Contracts: On the instance).
type Config struct {
	Stack         string
	Region        string
	Bucket        string
	Model         string // the served name, reported by /healthz
	ModelRepo     string // Hugging Face owner/name
	ModelRevision string // pinned commit SHA
	IdleTimeout   time.Duration
	MaxUptime     time.Duration
	LogGroup      string
	APIKeyParam   string
	CertParam     string
	WeightsReady  string // the file whose creation lets the engine start

	// Optional.
	ModelFiles []string // patterns of the repository's files to mirror; none means all
	ModelDir   string   // where to copy the files on the instance, for llama.cpp and Strata; empty for vLLM
	// EngineKeyFile holds the key the engine asks for (Strata), sent with
	// every request the agent makes to it. Empty: the engine takes none.
	EngineKeyFile string
}

// ConfigFromEnv reads the configuration through getenv. Every variable but
// VRAMLESS_MODEL_FILES, VRAMLESS_MODEL_DIR and VRAMLESS_ENGINE_KEY_FILE is
// required: the agent turns a paid instance off, so it guesses nothing.
func ConfigFromEnv(getenv func(string) string) (Config, error) {
	var errs []error
	str := func(name string) string {
		v := getenv(name)
		if v == "" {
			errs = append(errs, fmt.Errorf("%s is not set", name))
		}
		return v
	}
	duration := func(name string) time.Duration {
		v := str(name)
		if v == "" {
			return 0
		}
		d, err := time.ParseDuration(v)
		switch {
		case err != nil:
			errs = append(errs, fmt.Errorf("%s: %w", name, err))
		case d <= 0:
			errs = append(errs, fmt.Errorf("%s must be positive, not %q", name, v))
		}
		return d
	}
	c := Config{
		Stack:         str("VRAMLESS_STACK"),
		Region:        str("VRAMLESS_REGION"),
		Bucket:        str("VRAMLESS_BUCKET"),
		Model:         str("VRAMLESS_MODEL"),
		ModelRepo:     str("VRAMLESS_MODEL_REPO"),
		ModelRevision: str("VRAMLESS_MODEL_REVISION"),
		IdleTimeout:   duration("VRAMLESS_IDLE_TIMEOUT"),
		MaxUptime:     duration("VRAMLESS_MAX_UPTIME"),
		LogGroup:      str("VRAMLESS_LOG_GROUP"),
		APIKeyParam:   str("VRAMLESS_API_KEY_PARAM"),
		CertParam:     str("VRAMLESS_CERT_PARAM"),
		WeightsReady:  str("VRAMLESS_WEIGHTS_READY"),
	}
	for p := range strings.SplitSeq(getenv("VRAMLESS_MODEL_FILES"), ",") {
		if p = strings.TrimSpace(p); p == "" {
			continue
		}
		if _, err := path.Match(p, ""); err != nil {
			errs = append(errs, fmt.Errorf("VRAMLESS_MODEL_FILES: %q: %w", p, err))
		}
		c.ModelFiles = append(c.ModelFiles, p)
	}
	if c.ModelDir = getenv("VRAMLESS_MODEL_DIR"); c.ModelDir != "" && !filepath.IsAbs(c.ModelDir) {
		errs = append(errs, fmt.Errorf("VRAMLESS_MODEL_DIR must be an absolute path, not %q", c.ModelDir))
	}
	if c.EngineKeyFile = getenv("VRAMLESS_ENGINE_KEY_FILE"); c.EngineKeyFile != "" && !filepath.IsAbs(c.EngineKeyFile) {
		errs = append(errs, fmt.Errorf("VRAMLESS_ENGINE_KEY_FILE must be an absolute path, not %q", c.EngineKeyFile))
	}
	if len(errs) > 0 {
		return Config{}, fmt.Errorf("agent config: %w", errors.Join(errs...))
	}
	return c, nil
}
