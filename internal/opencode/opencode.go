// Package opencode merges Vramless's provider block into opencode's config
// file: it finds the file, backs it up, adds the block and writes the file
// again. Running it twice changes nothing the second time.
//
// The block is the legacy `provider` shape (npm, options, models). The
// published schema (https://opencode.ai/config.json, opencode 2.x) still
// accepts it but marks it deprecated in favour of `providers`; see PLAN.md,
// Contracts: opencode provider block.
package opencode

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"time"
)

// ProviderID is the key of the block under "provider".
const ProviderID = "vramless"

// SchemaURL is added to a config file that Vramless creates.
const SchemaURL = "https://opencode.ai/config.json"

// EnvAPIKey is the environment variable the block reads the key from.
// The key itself is never written to the file.
const EnvAPIKey = "VRAMLESS_API_KEY" //nolint:gosec // G101: the variable's name, not a credential

// ErrHasComments is returned when the config file contains comments.
// Writing it again would drop them, so Vramless leaves it alone.
var ErrHasComments = errors.New("the config file has comments, which rewriting would drop")

// Provider describes what the block points at.
type Provider struct {
	BaseURL     string // the gateway's OpenAI base URL, ending in /v1
	Model       string // the name opencode sends: the catalog served_name or id
	DisplayName string // how opencode lists the model

	// The model's token limits, from the catalog; zero when unknown. Without
	// them opencode asks for 32000 output tokens, which a server with a small
	// context refuses, and it can't tell when a session is filling up.
	Context int
	Output  int

	// Hybrid is the hybrid model (Phase 10B), listed next to the GPU's
	// model for opencode's plan agent; nil when hybrid mode is off.
	Hybrid *Model
}

// Model is one more model the block lists.
type Model struct {
	ID          string // the name opencode sends, such as vramless/ergo
	DisplayName string // how opencode lists it
	Context     int    // its limits, as for Provider; zero when unknown
	Output      int
}

func modelEntry(name string, context, output int) map[string]any {
	m := map[string]any{"name": name}
	// opencode's schema wants both or neither.
	if context > 0 && output > 0 {
		m["limit"] = map[string]any{"context": context, "output": output}
	}
	return m
}

// Block returns the value of "provider"."vramless". It holds a reference to
// the key (`{env:VRAMLESS_API_KEY}`), never the key.
func (p Provider) Block() map[string]any {
	models := map[string]any{p.Model: modelEntry(p.DisplayName, p.Context, p.Output)}
	if h := p.Hybrid; h != nil {
		models[h.ID] = modelEntry(h.DisplayName, h.Context, h.Output)
	}
	return map[string]any{
		"name": "Vramless (your AWS)",
		"npm":  "@ai-sdk/openai-compatible",
		"options": map[string]any{
			"baseURL": p.BaseURL,
			"apiKey":  "{env:" + EnvAPIKey + "}",
		},
		"models": models,
	}
}

// JSON returns the block wrapped in {"provider": {"vramless": ...}}, indented,
// for a person to paste into a config file by hand.
func (p Provider) JSON() string {
	out, err := json.MarshalIndent(map[string]any{"provider": map[string]any{ProviderID: p.Block()}}, "", "  ")
	if err != nil {
		panic(fmt.Sprintf("opencode: marshal block: %v", err)) // only fixed types are marshalled
	}
	return string(out)
}

// GlobalPath returns the global config file: the existing opencode.json or
// opencode.jsonc under $XDG_CONFIG_HOME/opencode (default ~/.config/opencode;
// opencode uses that path on macOS too), or opencode.json there when neither
// exists.
func GlobalPath(getenv func(string) string, home string) string {
	base := getenv("XDG_CONFIG_HOME")
	if base == "" {
		base = filepath.Join(home, ".config")
	}
	return pick(filepath.Join(base, "opencode"))
}

// ProjectPath returns the project config file in dir: the existing
// opencode.json or opencode.jsonc, or opencode.json when neither exists.
func ProjectPath(dir string) string { return pick(dir) }

func pick(dir string) string {
	for _, name := range []string{"opencode.json", "opencode.jsonc"} {
		p := filepath.Join(dir, name)
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return filepath.Join(dir, "opencode.json")
}

// Merge returns the config file data with the block set under
// "provider"."vramless", and whether that changed anything. data may be empty
// (a new file). Other keys are kept; their order is not (keys come out
// sorted). It fails when the file isn't a JSON object, when "provider" isn't
// an object, and with ErrHasComments when the file has comments.
func Merge(data []byte, p Provider) (out []byte, changed bool, err error) {
	root := map[string]any{}
	if len(bytes.TrimSpace(data)) > 0 {
		v, hadComments, err := parseJSONC(data)
		if err != nil {
			return nil, false, err
		}
		if hadComments {
			return nil, false, ErrHasComments
		}
		var ok bool
		if root, ok = v.(map[string]any); !ok {
			return nil, false, errors.New("the config file is not a JSON object")
		}
	} else {
		root["$schema"] = SchemaURL
	}

	providers := map[string]any{}
	if cur, ok := root["provider"]; ok {
		if providers, ok = cur.(map[string]any); !ok {
			return nil, false, errors.New(`"provider" in the config file is not an object`)
		}
	}
	block := normalize(p.Block())
	if reflect.DeepEqual(providers[ProviderID], block) && len(bytes.TrimSpace(data)) > 0 {
		return data, false, nil
	}
	providers[ProviderID] = block
	root["provider"] = providers

	out, err = json.MarshalIndent(root, "", "  ")
	if err != nil {
		return nil, false, fmt.Errorf("encode config: %w", err)
	}
	return append(out, '\n'), true, nil
}

// normalize round-trips v through JSON so it compares equal to a parsed file.
func normalize(v map[string]any) map[string]any {
	b, err := json.Marshal(v)
	if err != nil {
		panic(fmt.Sprintf("opencode: marshal block: %v", err))
	}
	var out map[string]any
	if err := json.Unmarshal(b, &out); err != nil {
		panic(fmt.Sprintf("opencode: unmarshal block: %v", err))
	}
	return out
}

// Result says what Apply did.
type Result struct {
	Path    string // the config file
	Created bool   // the file didn't exist
	Changed bool   // the file was written
	Backup  string // the copy of the old file; empty when none was made
}

// Apply merges the block into the config file at path. An existing file is
// copied to <path>.vramless-backup-<time> before it is replaced, and a file
// that already has the block is left alone (no write, no backup). The new file
// is written atomically with the old file's mode, or 0644 when it is new.
func Apply(path string, p Provider, now time.Time) (Result, error) {
	res := Result{Path: path}
	info, err := os.Stat(path)
	perm := fs.FileMode(0o644)
	var data []byte
	switch {
	case errors.Is(err, fs.ErrNotExist):
		res.Created = true
	case err != nil:
		return res, fmt.Errorf("read %s: %w", path, err)
	default:
		perm = info.Mode().Perm()
		if data, err = os.ReadFile(path); err != nil {
			return res, fmt.Errorf("read %s: %w", path, err)
		}
	}

	out, changed, err := Merge(data, p)
	if err != nil {
		return res, fmt.Errorf("%s: %w", path, err)
	}
	if !changed {
		return res, nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil { //nolint:gosec // G301: opencode's own config directory
		return res, fmt.Errorf("create %s: %w", filepath.Dir(path), err)
	}
	if !res.Created {
		res.Backup = fmt.Sprintf("%s.vramless-backup-%s", path, now.UTC().Format("20060102T150405Z"))
		if err := writeFile(res.Backup, data, perm); err != nil {
			return res, fmt.Errorf("back up %s: %w", path, err)
		}
	}
	if err := writeFile(path, out, perm); err != nil {
		return res, fmt.Errorf("write %s: %w", path, err)
	}
	res.Changed = true
	return res, nil
}

// writeFile writes data to a temporary file next to path and renames it, so a
// crash never leaves half a file.
func writeFile(path string, data []byte, perm fs.FileMode) (err error) {
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = os.Remove(tmp.Name())
		}
	}()
	if _, err = tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err = tmp.Chmod(perm); err != nil {
		_ = tmp.Close()
		return err
	}
	if err = tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
