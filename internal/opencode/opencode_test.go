package opencode

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

var testProvider = Provider{
	BaseURL:     "http://127.0.0.1:4141/v1",
	Model:       "vramless/qwen4-35b",
	DisplayName: "qwen4-35b (Vramless)",
}

var fixedNow = time.Date(2026, 12, 13, 10, 30, 0, 0, time.UTC)

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func decode(t *testing.T, data []byte) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatalf("output is not JSON: %v\n%s", err, data)
	}
	return m
}

// vramlessBlock returns "provider"."vramless" of a decoded config.
func vramlessBlock(t *testing.T, root map[string]any) map[string]any {
	t.Helper()
	providers, ok := root["provider"].(map[string]any)
	if !ok {
		t.Fatalf("no provider object in %v", root)
	}
	block, ok := providers[ProviderID].(map[string]any)
	if !ok {
		t.Fatalf("no vramless block in %v", providers)
	}
	return block
}

// checkBlock verifies the block matches the PLAN.md contract.
func checkBlock(t *testing.T, block map[string]any) {
	t.Helper()
	if block["name"] != "Vramless (your AWS)" || block["npm"] != "@ai-sdk/openai-compatible" {
		t.Errorf("name/npm wrong: %v", block)
	}
	opts, _ := block["options"].(map[string]any)
	if opts["baseURL"] != testProvider.BaseURL {
		t.Errorf("baseURL = %v", opts["baseURL"])
	}
	if opts["apiKey"] != "{env:VRAMLESS_API_KEY}" {
		t.Errorf("apiKey = %v, want a reference to the environment variable", opts["apiKey"])
	}
	models, _ := block["models"].(map[string]any)
	if len(models) != 1 {
		t.Fatalf("models = %v", models)
	}
	m, _ := models[testProvider.Model].(map[string]any)
	if m["name"] != testProvider.DisplayName {
		t.Errorf("model entry = %v", models)
	}
}

func TestMergeEmpty(t *testing.T) {
	for name, in := range map[string][]byte{"no data": nil, "blank": []byte(" \n"), "empty object": fixture(t, "empty.json")} {
		t.Run(name, func(t *testing.T) {
			out, changed, err := Merge(in, testProvider)
			if err != nil || !changed {
				t.Fatalf("Merge = changed %v, err %v", changed, err)
			}
			root := decode(t, out)
			checkBlock(t, vramlessBlock(t, root))
			if len(in) == 0 || strings.TrimSpace(string(in)) == "" {
				if root["$schema"] != SchemaURL {
					t.Errorf("a new file should name the schema: %v", root["$schema"])
				}
			}
			if !strings.HasSuffix(string(out), "}\n") {
				t.Errorf("output should end with a newline: %q", out)
			}
		})
	}
}

func TestBlockTokenLimits(t *testing.T) {
	limit := func(p Provider) any {
		t.Helper()
		out, _, err := Merge(nil, p)
		if err != nil {
			t.Fatal(err)
		}
		models, _ := vramlessBlock(t, decode(t, out))["models"].(map[string]any)
		m, _ := models[p.Model].(map[string]any)
		return m["limit"]
	}

	p := testProvider
	p.Context, p.Output = 32768, 4096
	got, _ := limit(p).(map[string]any)
	if got["context"] != float64(32768) || got["output"] != float64(4096) {
		t.Errorf("limit = %v, want context 32768 and output 4096", got)
	}
	// opencode wants both or neither.
	for name, p := range map[string]Provider{"unknown": testProvider, "context only": {Model: "m", Context: 1}, "output only": {Model: "m", Output: 1}} {
		if got := limit(p); got != nil {
			t.Errorf("%s: limit = %v, want none", name, got)
		}
	}
}

// A file written before the catalog knew the model's limits gets them.
func TestMergeAddsLimitsToAnOlderBlock(t *testing.T) {
	p := testProvider
	p.Context, p.Output = 32768, 4096
	out, changed, err := Merge(fixture(t, "has_vramless.json"), p)
	if err != nil || !changed {
		t.Fatalf("Merge = changed %v, err %v", changed, err)
	}
	if _, changed, err := Merge(out, p); err != nil || changed {
		t.Errorf("second Merge = changed %v, err %v", changed, err)
	}
}

func TestMergeKeepsExistingProvidersAndKeys(t *testing.T) {
	out, changed, err := Merge(fixture(t, "existing_providers.json"), testProvider)
	if err != nil || !changed {
		t.Fatalf("Merge = changed %v, err %v", changed, err)
	}
	root := decode(t, out)
	checkBlock(t, vramlessBlock(t, root))
	if root["theme"] != "tokyonight" || root["model"] != "anthropic/claude-sonnet-5-5" {
		t.Errorf("other keys changed: %v", root)
	}
	ollama, _ := root["provider"].(map[string]any)["ollama"].(map[string]any)
	if ollama["name"] != "Ollama" {
		t.Errorf("the ollama provider was changed: %v", ollama)
	}
	if !reflectEqualJSON(t, fixture(t, "existing_providers.json"), out, "ollama") {
		t.Error("the ollama provider differs from the original")
	}
}

// reflectEqualJSON compares provider.<id> of two JSON documents.
func reflectEqualJSON(t *testing.T, a, b []byte, id string) bool {
	t.Helper()
	pa, _ := json.Marshal(decode(t, a)["provider"].(map[string]any)[id])
	pb, _ := json.Marshal(decode(t, b)["provider"].(map[string]any)[id])
	return string(pa) == string(pb)
}

func TestMergeAlreadyConfiguredChangesNothing(t *testing.T) {
	in := fixture(t, "has_vramless.json")
	out, changed, err := Merge(in, testProvider)
	if err != nil {
		t.Fatal(err)
	}
	if changed {
		t.Error("changed = true for a config that already has the block")
	}
	if string(out) != string(in) {
		t.Error("the data was rewritten")
	}
}

func TestMergeIsIdempotent(t *testing.T) {
	first, _, err := Merge(fixture(t, "existing_providers.json"), testProvider)
	if err != nil {
		t.Fatal(err)
	}
	second, changed, err := Merge(first, testProvider)
	if err != nil {
		t.Fatal(err)
	}
	if changed || string(second) != string(first) {
		t.Errorf("second Merge changed the data (changed=%v)", changed)
	}
}

func TestMergeReplacesAStaleBlock(t *testing.T) {
	out, changed, err := Merge(fixture(t, "stale_vramless.json"), testProvider)
	if err != nil || !changed {
		t.Fatalf("Merge = changed %v, err %v", changed, err)
	}
	checkBlock(t, vramlessBlock(t, decode(t, out)))
	if strings.Contains(string(out), "hunter2") {
		t.Error("the old key survived")
	}
}

func TestMergeNeverWritesAKey(t *testing.T) {
	t.Setenv(EnvAPIKey, "super-secret-key")
	out, _, err := Merge(nil, testProvider)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(out), "super-secret-key") {
		t.Errorf("the key was written:\n%s", out)
	}
}

func TestMergeJSONC(t *testing.T) {
	out, changed, err := Merge(fixture(t, "trailing_commas.jsonc"), testProvider)
	if err != nil || !changed {
		t.Fatalf("trailing commas: changed %v, err %v", changed, err)
	}
	root := decode(t, out)
	checkBlock(t, vramlessBlock(t, root))
	if root["theme"] != "opencode" {
		t.Errorf("theme lost: %v", root)
	}

	in := fixture(t, "with_comments.jsonc")
	if _, _, err := Merge(in, testProvider); !errors.Is(err, ErrHasComments) {
		t.Errorf("a file with comments: err = %v, want ErrHasComments", err)
	}
}

func TestMergeRejectsOtherShapes(t *testing.T) {
	for name, in := range map[string]string{
		"array":             `[1]`,
		"string":            `"x"`,
		"provider is array": `{"provider": []}`,
		"syntax error":      `{"theme": }`,
		"two values":        `{} {}`,
	} {
		t.Run(name, func(t *testing.T) {
			if _, _, err := Merge([]byte(in), testProvider); err == nil {
				t.Error("want an error")
			}
		})
	}
}

func TestStripJSONCKeepsStrings(t *testing.T) {
	in := `{"url": "http://x/y", "re": "a,}", "c": "/* not a comment */", "esc": "q\"//z",}`
	v, hadComments, err := parseJSONC([]byte(in))
	if err != nil {
		t.Fatal(err)
	}
	if hadComments {
		t.Error("comment markers inside strings were taken for comments")
	}
	m := v.(map[string]any)
	if m["url"] != "http://x/y" || m["re"] != "a,}" || m["c"] != "/* not a comment */" || m["esc"] != `q"//z` {
		t.Errorf("strings changed: %v", m)
	}
}

func TestApplyCreatesNewFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "opencode", "opencode.json") // directory doesn't exist yet
	res, err := Apply(path, testProvider, fixedNow)
	if err != nil {
		t.Fatal(err)
	}
	if !res.Created || !res.Changed || res.Backup != "" {
		t.Errorf("result = %+v", res)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	checkBlock(t, vramlessBlock(t, decode(t, data)))
}

func TestApplyBacksUpAndIsIdempotent(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "opencode.json")
	orig := fixture(t, "existing_providers.json")
	if err := os.WriteFile(path, orig, 0o600); err != nil {
		t.Fatal(err)
	}

	res, err := Apply(path, testProvider, fixedNow)
	if err != nil {
		t.Fatal(err)
	}
	if res.Created || !res.Changed {
		t.Fatalf("result = %+v", res)
	}
	if want := path + ".vramless-backup-20261213T103000Z"; res.Backup != want {
		t.Errorf("Backup = %q, want %q", res.Backup, want)
	}
	backup, err := os.ReadFile(res.Backup)
	if err != nil {
		t.Fatal(err)
	}
	if string(backup) != string(orig) {
		t.Error("the backup differs from the original file")
	}
	for _, p := range []string{path, res.Backup} {
		info, err := os.Stat(p)
		if err != nil {
			t.Fatal(err)
		}
		// Windows has no file modes: the new file takes its folder's access list.
		if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
			t.Errorf("%s mode = %v, want the original 0600", p, info.Mode().Perm())
		}
	}
	checkBlock(t, vramlessBlock(t, decode(t, mustRead(t, path))))

	// A second run: nothing written, no second backup.
	before := mustRead(t, path)
	res2, err := Apply(path, testProvider, fixedNow.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if res2.Changed || res2.Backup != "" || res2.Created {
		t.Errorf("second result = %+v", res2)
	}
	if string(mustRead(t, path)) != string(before) {
		t.Error("the file changed on the second run")
	}
	if n := countFiles(t, dir); n != 2 {
		t.Errorf("%d files in the directory, want the config and one backup", n)
	}
}

func TestApplyLeavesAFileWithCommentsAlone(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "opencode.jsonc")
	orig := fixture(t, "with_comments.jsonc")
	if err := os.WriteFile(path, orig, 0o644); err != nil { //nolint:gosec // G306: a test file
		t.Fatal(err)
	}
	_, err := Apply(path, testProvider, fixedNow)
	if !errors.Is(err, ErrHasComments) {
		t.Fatalf("err = %v, want ErrHasComments", err)
	}
	if string(mustRead(t, path)) != string(orig) {
		t.Error("the file was changed")
	}
	if n := countFiles(t, dir); n != 1 {
		t.Errorf("%d files in the directory, want only the original", n)
	}
}

func TestApplyFailureLeavesNoTempFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "opencode.json")
	if err := os.WriteFile(path, []byte(`{"provider": 3}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Apply(path, testProvider, fixedNow); err == nil {
		t.Fatal("want an error for a provider that isn't an object")
	}
	if n := countFiles(t, dir); n != 1 {
		t.Errorf("%d files in the directory, want only the original", n)
	}
}

func TestPaths(t *testing.T) {
	home := t.TempDir()
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

	if got, want := GlobalPath(env(nil), home), filepath.Join(home, ".config", "opencode", "opencode.json"); got != want {
		t.Errorf("default global path = %q, want %q", got, want)
	}
	xdg := t.TempDir()
	if got, want := GlobalPath(env(map[string]string{"XDG_CONFIG_HOME": xdg}), home), filepath.Join(xdg, "opencode", "opencode.json"); got != want {
		t.Errorf("XDG global path = %q, want %q", got, want)
	}

	// An existing opencode.jsonc is found; opencode.json wins when both exist.
	dir := t.TempDir()
	if got := ProjectPath(dir); got != filepath.Join(dir, "opencode.json") {
		t.Errorf("empty dir: %q", got)
	}
	if err := os.WriteFile(filepath.Join(dir, "opencode.jsonc"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := ProjectPath(dir); got != filepath.Join(dir, "opencode.jsonc") {
		t.Errorf("only .jsonc: %q", got)
	}
	if err := os.WriteFile(filepath.Join(dir, "opencode.json"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := ProjectPath(dir); got != filepath.Join(dir, "opencode.json") {
		t.Errorf("both: %q", got)
	}
}

func TestBlockJSON(t *testing.T) {
	root := decode(t, []byte(testProvider.JSON()))
	checkBlock(t, vramlessBlock(t, root))
}

func mustRead(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func countFiles(t *testing.T, dir string) int {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, e := range entries {
		if e.Type().IsRegular() || e.Type()&fs.ModeSymlink != 0 {
			n++
		}
	}
	return n
}

// In hybrid mode the block lists the hybrid model next to the GPU's, with
// its limits when it has both, and Merge replaces a block that had it.
func TestBlockWithHybrid(t *testing.T) {
	p := Provider{BaseURL: "http://127.0.0.1:4141/v1", Model: "vramless/qwen4-35b", DisplayName: "qwen4-35b (Vramless)",
		Hybrid: &Model{ID: "vramless/ergo", DisplayName: "ergo via Bedrock (Vramless)", Context: 1000, Output: 100}}
	models := p.Block()["models"].(map[string]any)
	h, ok := models["vramless/ergo"].(map[string]any)
	if len(models) != 2 || !ok || h["name"] != "ergo via Bedrock (Vramless)" {
		t.Fatalf("models = %v", models)
	}
	if lim, ok := h["limit"].(map[string]any); !ok || lim["context"] != 1000 || lim["output"] != 100 {
		t.Errorf("hybrid limit = %v", h["limit"])
	}
	if _, ok := models["vramless/qwen4-35b"].(map[string]any)["limit"]; ok {
		t.Error("a model without limits got one")
	}

	withHybrid, _, err := Merge(nil, p)
	if err != nil {
		t.Fatal(err)
	}
	p.Hybrid = nil
	out, changed, err := Merge(withHybrid, p)
	if err != nil || !changed || strings.Contains(string(out), "vramless/ergo") {
		t.Errorf("turning hybrid off: changed %v, err %v:\n%s", changed, err, out)
	}
}
