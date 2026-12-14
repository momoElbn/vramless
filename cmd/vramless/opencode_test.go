package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/momoElbn/vramless/internal/opencode"
	"github.com/momoElbn/vramless/models"
)

// fakeOpencode is a machine for `vramless opencode`: a home and a project
// directory in temp dirs, and an opencode that prints version (not installed
// when version is "").
type fakeOpencode struct {
	home, cwd string
	version   string
	xdg       string
}

func newFakeOpencode(t *testing.T, version string) *fakeOpencode {
	t.Helper()
	return &fakeOpencode{home: isolate(t), cwd: t.TempDir(), version: version}
}

func (f *fakeOpencode) env() opencodeEnv {
	return opencodeEnv{
		getenv: func(k string) string {
			if k == "XDG_CONFIG_HOME" {
				return f.xdg
			}
			return os.Getenv(k)
		},
		home: func() (string, error) { return f.home, nil },
		cwd:  func() (string, error) { return f.cwd, nil },
		now:  func() time.Time { return time.Date(2026, 12, 13, 10, 30, 0, 0, time.UTC) },
		look: func(string) (string, error) {
			if f.version == "" {
				return "", errors.New("not found")
			}
			return "/fake/opencode", nil
		},
		run: func(context.Context, string, ...string) ([]byte, error) { return []byte(f.version + "\n"), nil },
	}
}

func (f *fakeOpencode) globalFile() string {
	return filepath.Join(f.home, ".config", "opencode", "opencode.json")
}

// configure runs `vramless opencode configure args...`.
func (f *fakeOpencode) configure(t *testing.T, args ...string) (stdout, stderr string, err error) {
	t.Helper()
	cmd := newOpencodeCmd(models.Load, f.env())
	var out, errOut bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&errOut)
	cmd.SetArgs(append([]string{"configure"}, args...))
	err = cmd.ExecuteContext(context.Background())
	return out.String(), errOut.String(), err
}

// provider returns provider.vramless of the JSON file at path.
func provider(t *testing.T, path string) map[string]any {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var root struct {
		Provider map[string]map[string]any `json:"provider"`
	}
	if err := json.Unmarshal(data, &root); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	p := root.Provider[opencode.ProviderID]
	if p == nil {
		t.Fatalf("%s has no vramless provider:\n%s", path, data)
	}
	return p
}

func TestOpencodeConfigureWritesTheContractBlock(t *testing.T) {
	f := newFakeOpencode(t, "2.5.1")
	stdout, stderr, err := f.configure(t)
	if err != nil {
		t.Fatalf("configure: %v", err)
	}
	if stderr != "" {
		t.Errorf("stderr = %q", stderr)
	}
	if !strings.Contains(stdout, "Created "+f.globalFile()) {
		t.Errorf("stdout = %q", stdout)
	}
	p := provider(t, f.globalFile())
	opts := p["options"].(map[string]any)
	if opts["baseURL"] != "http://127.0.0.1:4141/v1" {
		t.Errorf("baseURL = %v", opts["baseURL"])
	}
	if opts["apiKey"] != "{env:VRAMLESS_API_KEY}" {
		t.Errorf("apiKey = %v", opts["apiKey"])
	}
	if p["npm"] != "@ai-sdk/openai-compatible" {
		t.Errorf("npm = %v", p["npm"])
	}
	// The default stack's model, under its catalog served_name.
	if _, ok := p["models"].(map[string]any)["vramless/qwen4-35b"]; !ok {
		t.Errorf("models = %v", p["models"])
	}
	data, _ := os.ReadFile(f.globalFile())
	if strings.Contains(string(data), testKey) {
		t.Error("the API key was written to the file")
	}
}

func TestOpencodeConfigureUsesTheStackConfig(t *testing.T) {
	f := newFakeOpencode(t, "2.5.1")
	writeConfig(t, f.home, "stacks:\n  dev:\n    model: dev-tiny\n    gateway: { listen: \"0.0.0.0:5555\" }\n")
	if _, _, err := f.configure(t); err != nil {
		t.Fatal(err)
	}
	p := provider(t, f.globalFile())
	if got := p["options"].(map[string]any)["baseURL"]; got != "http://127.0.0.1:5555/v1" {
		t.Errorf("baseURL = %v (a wildcard address should become 127.0.0.1)", got)
	}
	// dev-tiny has no served_name: it is listed by its ID.
	m, ok := p["models"].(map[string]any)["dev-tiny"].(map[string]any)
	if !ok {
		t.Fatalf("models = %v", p["models"])
	}
	// Its limits come from the catalog.
	if limit, _ := m["limit"].(map[string]any); limit["context"] != float64(32768) || limit["output"] != float64(4096) {
		t.Errorf("limit = %v, want the catalog's", m["limit"])
	}
}

func TestOpencodeConfigureTwiceChangesNothing(t *testing.T) {
	f := newFakeOpencode(t, "2.5.1")
	if err := os.MkdirAll(filepath.Dir(f.globalFile()), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f.globalFile(), []byte(`{"theme":"opencode"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	stdout, _, err := f.configure(t)
	if err != nil || !strings.Contains(stdout, "Backup:") {
		t.Fatalf("first run: %v\n%s", err, stdout)
	}
	after1, _ := os.ReadFile(f.globalFile())

	stdout, _, err = f.configure(t)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stdout, "nothing to do") {
		t.Errorf("second run stdout = %q", stdout)
	}
	after2, _ := os.ReadFile(f.globalFile())
	if !bytes.Equal(after1, after2) {
		t.Error("the file changed on the second run")
	}
	entries, _ := os.ReadDir(filepath.Dir(f.globalFile()))
	if len(entries) != 2 {
		t.Errorf("%d files, want the config and one backup", len(entries))
	}
}

func TestOpencodeConfigureProject(t *testing.T) {
	f := newFakeOpencode(t, "2.5.1")
	if _, _, err := f.configure(t, "--project"); err != nil {
		t.Fatal(err)
	}
	provider(t, filepath.Join(f.cwd, "opencode.json"))
	if _, err := os.Stat(f.globalFile()); err == nil {
		t.Error("--project also wrote the global config")
	}
}

func TestOpencodeConfigureHonoursXDGConfigHome(t *testing.T) {
	f := newFakeOpencode(t, "2.5.1")
	f.xdg = t.TempDir()
	if _, _, err := f.configure(t); err != nil {
		t.Fatal(err)
	}
	provider(t, filepath.Join(f.xdg, "opencode", "opencode.json"))
}

func TestOpencodeConfigureWithoutOpencodeWarns(t *testing.T) {
	f := newFakeOpencode(t, "") // not installed
	_, stderr, err := f.configure(t)
	if err != nil {
		t.Fatalf("configure: %v", err)
	}
	if !strings.Contains(stderr, "not on PATH") {
		t.Errorf("stderr = %q, want a warning that the version wasn't checked", stderr)
	}
	provider(t, f.globalFile())
}

func TestOpencodeConfigureRefusesAnotherSchemaVersion(t *testing.T) {
	f := newFakeOpencode(t, "3.0.0")
	_, _, err := f.configure(t)
	if err == nil {
		t.Fatal("want an error for opencode 3.0.0")
	}
	for _, want := range []string{"3.0.0", "2.x", `"npm": "@ai-sdk/openai-compatible"`, `"apiKey": "{env:VRAMLESS_API_KEY}"`} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error lacks %q:\n%v", want, err)
		}
	}
	if _, err := os.Stat(f.globalFile()); err == nil {
		t.Error("the config was written anyway")
	}
}

func TestOpencodeConfigureFileWithCommentsPrintsTheBlock(t *testing.T) {
	f := newFakeOpencode(t, "2.5.1")
	path := filepath.Join(f.home, ".config", "opencode", "opencode.jsonc")
	orig := "{\n  // keep me\n  \"theme\": \"opencode\"\n}\n"
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(orig), 0o600); err != nil {
		t.Fatal(err)
	}
	_, _, err := f.configure(t)
	if !errors.Is(err, opencode.ErrHasComments) || !strings.Contains(err.Error(), `"baseURL": "http://127.0.0.1:4141/v1"`) {
		t.Fatalf("err = %v", err)
	}
	if got, _ := os.ReadFile(path); string(got) != orig {
		t.Errorf("the file with comments was changed:\n%s", got)
	}
}

func TestOpencodeConfigureNotesAMissingKey(t *testing.T) {
	f := newFakeOpencode(t, "2.5.1")
	t.Setenv(envAPIKey, "")
	stdout, _, err := f.configure(t)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stdout, envAPIKey+" is not set") {
		t.Errorf("stdout = %q", stdout)
	}
}

func TestOpencodeConfigureUnknownModel(t *testing.T) {
	f := newFakeOpencode(t, "2.5.1")
	writeConfig(t, f.home, "stacks:\n  dev:\n    model: nope\n")
	if _, _, err := f.configure(t); err == nil || !strings.Contains(err.Error(), "nope") {
		t.Errorf("err = %v", err)
	}
}

func TestGatewayBaseURL(t *testing.T) {
	for in, want := range map[string]string{
		"127.0.0.1:4141": "http://127.0.0.1:4141/v1",
		"localhost:4141": "http://localhost:4141/v1",
		":4141":          "http://127.0.0.1:4141/v1",
		"0.0.0.0:4141":   "http://127.0.0.1:4141/v1",
		"[::]:4141":      "http://127.0.0.1:4141/v1",
		"[::1]:4141":     "http://[::1]:4141/v1",
	} {
		if got := gatewayBaseURL(in); got != want {
			t.Errorf("gatewayBaseURL(%q) = %q, want %q", in, got, want)
		}
	}
}
