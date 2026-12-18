package private

import (
	"os"
	"path/filepath"
	"testing"
)

func TestMkdirAllMakesAnOwnerOnlyTree(t *testing.T) {
	root := filepath.Join(t.TempDir(), ".vramless")
	leaf := filepath.Join(root, "stacks", "dev")
	if err := MkdirAll(leaf); err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{root, leaf} {
		if err := Check(d); err != nil {
			t.Errorf("directory: %v", err)
		}
	}
	// What the directory's owner writes there afterwards is private too.
	file := filepath.Join(leaf, "state.json")
	if err := os.WriteFile(file, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Check(file); err != nil {
		t.Errorf("file made in it: %v", err)
	}
}

func TestMkdirAllLeavesAnExistingDirectoryAlone(t *testing.T) {
	dir := t.TempDir()
	before := Check(dir) // the temp directory's own state, whatever it is
	if err := MkdirAll(dir); err != nil {
		t.Fatal(err)
	}
	if after := Check(dir); (before == nil) != (after == nil) {
		t.Errorf("Check changed from %v to %v", before, after)
	}
}

func TestWriteFileAndRestrict(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "key")
	if err := WriteFile(path, []byte("secret")); err != nil {
		t.Fatal(err)
	}
	if err := Check(path); err != nil {
		t.Error(err)
	}
	// Rewriting a file keeps it private, and Restrict fixes one that is not.
	if err := os.Chmod(path, 0o666); err != nil { //nolint:gosec // G302: a file that is open to everyone, which Restrict must fix
		t.Fatal(err)
	}
	if err := Restrict(path); err != nil {
		t.Fatal(err)
	}
	if err := Check(path); err != nil {
		t.Error(err)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != "secret" {
		t.Errorf("read back %q, %v", got, err)
	}
}

func TestRestrictMissingFile(t *testing.T) {
	if err := Restrict(filepath.Join(t.TempDir(), "nope")); err == nil {
		t.Error("Restrict of a missing file succeeded")
	}
}
