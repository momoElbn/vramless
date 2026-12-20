package notify_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/momoElbn/vramless/internal/notify"
)

func TestHelperInstallsTheVramlessApp(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	path, err := notify.HelperExecutable()
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(home, ".vramless", "Vramless.app", "Contents", "MacOS", "Vramless")
	if path != want {
		t.Fatalf("path = %q, want %q", path, want)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o700 { // Windows has no permission bits
		t.Fatalf("mode = %v", info.Mode().Perm())
	}
	if _, err := os.Stat(filepath.Join(home, ".vramless", "Vramless.app", "Contents", "Info.plist")); err != nil {
		t.Fatal(err)
	}
	// Calling it again is a no-op, not a reinstall.
	if _, err := notify.HelperExecutable(); err != nil {
		t.Fatal(err)
	}
}

func TestNewOnMacUsesTheHelper(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	n := notify.New("darwin", nil)
	if n == nil {
		t.Fatal("no notifier")
	}
}

// The bundle is only accepted by macOS with its seal: go:embed skips files
// that start with "_" unless the pattern says "all:", which once dropped it.
func TestHelperInstallsItsCodeSignature(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	if _, err := notify.HelperExecutable(); err != nil {
		t.Fatal(err)
	}
	seal := filepath.Join(home, ".vramless", "Vramless.app", "Contents", "_CodeSignature", "CodeResources")
	if _, err := os.Stat(seal); err != nil {
		t.Fatalf("the installed helper has no code signature seal: %v", err)
	}
}

// What is installed must verify as a signed app, or macOS shows nothing.
func TestInstalledHelperIsAValidSignedApp(t *testing.T) {
	codesign, err := exec.LookPath("codesign")
	if runtime.GOOS != "darwin" || err != nil {
		t.Skip("codesign is a macOS tool")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	if _, err := notify.HelperExecutable(); err != nil {
		t.Fatal(err)
	}
	app := filepath.Join(home, ".vramless", "Vramless.app")
	if out, err := exec.CommandContext(t.Context(), codesign, "--verify", "--deep", "--strict", app).CombinedOutput(); err != nil {
		t.Fatalf("codesign --verify: %v\n%s", err, out)
	}
	out, err := exec.CommandContext(t.Context(), codesign, "-dv", app).CombinedOutput()
	if err != nil || !strings.Contains(string(out), "Identifier=com.vramless.notify") {
		t.Fatalf("codesign -dv: %v\n%s", err, out)
	}
}

// A copy that was changed, or left by an older release, is replaced, and the
// replacement is a new file: writing over a signed program in place makes
// macOS kill it on the next run.
func TestHelperReinstallReplacesAChangedFileWithANewOne(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	path, err := notify.HelperExecutable()
	if err != nil {
		t.Fatal(err)
	}
	good, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("old and unsigned"), 0o600); err != nil {
		t.Fatal(err)
	}
	// A second name for the stale file: if the install writes over the file,
	// this name sees the new bytes; if it replaces the file, it keeps the old.
	// (os.SameFile can't tell on Windows: it reads the file's ID from the path
	// when it is called, not when the file was statted.)
	stale := path + ".stale"
	if err := os.Link(path, stale); err != nil {
		t.Skipf("no hard links here: %v", err)
	}
	if _, err := notify.HelperExecutable(); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(path); string(got) != string(good) {
		t.Fatal("the changed executable was not restored")
	}
	if got, _ := os.ReadFile(stale); string(got) != "old and unsigned" {
		t.Fatal("the executable was rewritten in place, not replaced")
	}
	if runtime.GOOS != "windows" {
		after, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if after.Mode().Perm() != 0o700 {
			t.Fatalf("mode = %v", after.Mode().Perm())
		}
	}
	if left, _ := filepath.Glob(filepath.Join(filepath.Dir(path), ".vramless-*")); len(left) != 0 {
		t.Fatalf("temporary files left behind: %v", left)
	}
}
