package tf

import (
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/momoElbn/vramless/deploy/terraform/solo"
)

// Every variable the CLI sets must be an input of the module, and every
// required input must be one the CLI sets.
func TestVarsMatchTheModuleInputs(t *testing.T) {
	data, err := solo.Module.ReadFile("variables.tf")
	if err != nil {
		t.Fatal(err)
	}
	declared := map[string]bool{} // name -> has no default
	blocks := regexp.MustCompile(`(?m)^variable "([a-z0-9_]+)" \{`).FindAllSubmatchIndex(data, -1)
	for i, b := range blocks {
		end := len(data)
		if i+1 < len(blocks) {
			end = blocks[i+1][0]
		}
		body := string(data[b[0]:end])
		declared[string(data[b[2]:b[3]])] = !regexp.MustCompile(`(?m)^\s+default\s*=`).MatchString(body)
	}

	set := map[string]bool{}
	typ := reflect.TypeFor[Vars]()
	for i := range typ.NumField() {
		name, _, _ := strings.Cut(typ.Field(i).Tag.Get("json"), ",")
		set[name] = true
		if _, ok := declared[name]; !ok {
			t.Errorf("Vars sets %q, which the module doesn't declare", name)
		}
	}
	for name, required := range declared {
		if required && !set[name] {
			t.Errorf("the module requires %q, which Vars doesn't set", name)
		}
	}
}

func TestEmbeddedModuleIsComplete(t *testing.T) {
	for _, p := range []string{
		"versions.tf", "network.tf", "compute.tf", "user_data.sh.tftpl", ".terraform.lock.hcl",
		"files/vramless-engine.sh", "files/vramless-agent.service",
	} {
		if _, err := solo.Module.ReadFile(p); err != nil {
			t.Errorf("%s: %v", p, err)
		}
	}
	// Scripts run on Linux: a checkout with CRLF line endings must not ship.
	err := fs.WalkDir(solo.Module, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := solo.Module.ReadFile(path)
		if err == nil && strings.HasPrefix(path, "files/") && strings.Contains(string(data), "\r\n") {
			t.Errorf("%s has CRLF line endings", path)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestWriteModuleKeepsStateAndVariables(t *testing.T) {
	dir := t.TempDir()
	stale := filepath.Join(dir, "removed_in_this_release.tf")
	keep := []string{stateFile, varsFile, logFile, "gateway.log", "account"}
	for _, p := range append([]string{"removed_in_this_release.tf"}, keep...) {
		if err := os.WriteFile(filepath.Join(dir, p), []byte("{}"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := writeModule(dir, true); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(stale); err == nil {
		t.Error("an old release's .tf file is still there")
	}
	for _, p := range keep {
		if data, err := os.ReadFile(filepath.Join(dir, p)); err != nil || string(data) != "{}" {
			t.Errorf("%s: %q, %v", p, data, err)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "files", "vramless-engine.sh")); err != nil {
		t.Error(err)
	}
}

// The module has an empty S3 backend, which a remote state fills in at init.
// Without one the block is taken out, or init would ask for a bucket.
func TestWriteModuleTakesOutTheBackendWithoutARemote(t *testing.T) {
	for _, remote := range []bool{true, false} {
		dir := t.TempDir()
		if err := writeModule(dir, remote); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(filepath.Join(dir, "versions.tf"))
		if err != nil {
			t.Fatal(err)
		}
		if has := strings.Contains(string(data), backendBlock); has != remote {
			t.Errorf("remote = %v, but the S3 backend block is there: %v", remote, has)
		}
	}
}

func TestDeployed(t *testing.T) {
	dir := t.TempDir()
	v, hasState, err := Deployed(dir)
	if err != nil || hasState || v.Stack != "" {
		t.Fatalf("an empty directory: %+v, %v, %v", v, hasState, err)
	}
	// A plan alone is not a deployment.
	if err := os.WriteFile(filepath.Join(dir, planVarsFile), []byte(`{"stack":"dev"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if v, _, _ := Deployed(dir); v.Stack != "" {
		t.Errorf("read %+v from a plan that was never applied", v)
	}
	for name, content := range map[string]string{varsFile: `{"stack":"dev","region":"ca-central-1"}`, stateFile: `{}`} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	v, hasState, err = Deployed(dir)
	if err != nil || !hasState || v.Region != "ca-central-1" {
		t.Errorf("%+v, %v, %v", v, hasState, err)
	}
}

// The state is in S3 now: a stack is set up when its variables are recorded
// (Apply records them before it applies), or an old state file is still here.
func TestDeployedFromTheRecordedVariablesAlone(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(VarsPath(dir), []byte(`{"stack":"dev"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if v, hasState, err := Deployed(dir); err != nil || !hasState || v.Stack != "dev" {
		t.Errorf("variables only: %+v, %v, %v", v, hasState, err)
	}
	if err := os.Remove(VarsPath(dir)); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(LegacyStatePath(dir), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, hasState, err := Deployed(dir); err != nil || !hasState {
		t.Errorf("an old state file only: %v, %v", hasState, err)
	}
}

func TestStackDir(t *testing.T) {
	if got, want := StackDir("h", "dev"), filepath.Join("h", ".vramless", "stacks", "dev"); got != want {
		t.Errorf("StackDir = %s, want %s", got, want)
	}
	if got, want := BinDir("h"), filepath.Join("h", ".vramless", "bin"); got != want {
		t.Errorf("BinDir = %s, want %s", got, want)
	}
}
