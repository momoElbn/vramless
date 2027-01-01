package opencode

import (
	"context"
	"fmt"
	"os/exec"
	"regexp"
	"strconv"
	"strings"

	"github.com/momoElbn/vramless/internal/noconsole"
)

// SupportedMajor is the opencode major version whose config schema the block
// was checked against: the published schema (https://opencode.ai/config.json)
// of opencode 2.x accepts the legacy `provider` shape. A different major
// version may have changed it, so Configure refuses to guess.
const SupportedMajor = 2

// AgentModelsSince is the first opencode version hybrid mode was checked
// with (2026-12-16): opencode 2.5.1 resolves `agent.plan.model`, set in
// OPENCODE_CONFIG_CONTENT, to the hybrid model of the block. The published
// schema (https://opencode.ai/config.json) has `model` in every agent's
// config; it marks `agent` deprecated in favour of `agents`, like `provider`,
// and still accepts it.
var AgentModelsSince = Version{2, 5, 1}

// AgentModels reports whether this opencode was checked to give an agent
// its own model. An older one gets the GPU's model for every agent.
func (v Version) AgentModels() bool {
	return v.Major == AgentModelsSince.Major && (v.Minor > AgentModelsSince.Minor ||
		v.Minor == AgentModelsSince.Minor && v.Patch >= AgentModelsSince.Patch)
}

var versionRE = regexp.MustCompile(`(\d+)\.(\d+)\.(\d+)`)

// Version is an opencode version.
type Version struct{ Major, Minor, Patch int }

func (v Version) String() string { return fmt.Sprintf("%d.%d.%d", v.Major, v.Minor, v.Patch) }

// ParseVersion extracts the first x.y.z from the output of `opencode --version`.
func ParseVersion(out string) (Version, error) {
	m := versionRE.FindStringSubmatch(out)
	if m == nil {
		return Version{}, fmt.Errorf("no version number in %q", strings.TrimSpace(out))
	}
	n := func(s string) int { v, _ := strconv.Atoi(s); return v } // digits only: can't fail
	return Version{n(m[1]), n(m[2]), n(m[3])}, nil
}

// Check returns an error when the version's config schema may differ from the
// block's.
func (v Version) Check() error {
	if v.Major != SupportedMajor {
		return fmt.Errorf("opencode %s: Vramless writes the config schema of opencode %d.x and can't tell whether it is valid for this version", v, SupportedMajor)
	}
	return nil
}

// RunFunc runs a program and returns its combined output; Exec in the binary.
type RunFunc func(ctx context.Context, name string, args ...string) ([]byte, error)

// Exec runs the program with os/exec.
func Exec(ctx context.Context, name string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	noconsole.Hide(cmd)
	return cmd.CombinedOutput()
}

// ErrNotInstalled is returned by DetectVersion when opencode isn't on PATH.
var ErrNotInstalled = fmt.Errorf("opencode is not on PATH")

// DetectVersion runs `opencode --version`. look is exec.LookPath in the binary.
func DetectVersion(ctx context.Context, look func(string) (string, error), run RunFunc) (Version, error) {
	path, err := look("opencode")
	if err != nil {
		return Version{}, ErrNotInstalled
	}
	out, err := run(ctx, path, "--version")
	if err != nil {
		return Version{}, fmt.Errorf("run %s --version: %w (output: %q)", path, err, strings.TrimSpace(string(out)))
	}
	return ParseVersion(string(out))
}
