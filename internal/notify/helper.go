package notify

import (
	"embed"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// macosApp is the Vramless notification helper: a macOS app bundle with
// Vramless's own name and icon. osascript runs as Script Editor, so its
// notifications carry Script Editor's name; this helper is Vramless.
//
// The bundle is code-signed (ad hoc, identifier com.vramless.notify), and macOS
// refuses notifications from one that isn't. "all:" matters: without it embed
// skips _CodeSignature, and the installed copy would have no seal.
//
//go:embed all:macos/Vramless.app
var macosApp embed.FS

const helperName = "Vramless.app"

// installHelper copies the embedded helper to ~/.vramless/Vramless.app and
// returns its executable. It is only needed on macOS; a missing or
// unwritable home leaves the caller on osascript.
func installHelper() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(home, ".vramless", helperName)
	err = fs.WalkDir(macosApp, "macos/"+helperName, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel("macos/"+helperName, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dir, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o700)
		}
		if d.Name() == ".DS_Store" {
			return nil
		}
		data, err := macosApp.ReadFile(path)
		if err != nil {
			return err
		}
		if old, err := os.ReadFile(target); err == nil && string(old) == string(data) {
			return nil
		}
		mode := fs.FileMode(0o600)
		if filepath.Base(filepath.Dir(target)) == "MacOS" || d.Type().Perm()&0o111 != 0 {
			mode = 0o700
		}
		return writeAtomic(target, data, mode)
	})
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "Contents", "MacOS", "Vramless"), nil
}

// writeAtomic replaces target with data through a temporary file and a rename.
// Writing over a signed program in place can leave macOS with the old
// signature for the file, and it kills the program the next time it runs.
func writeAtomic(target string, data []byte, mode fs.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(target), ".vramless-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name()) // a no-op once renamed
	_, err = tmp.Write(data)
	if err == nil {
		err = tmp.Chmod(mode)
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	return os.Rename(tmp.Name(), target)
}

// HelperExecutable returns the Vramless notification helper's executable
// on macOS, installing it first. ErrUnavailable means the helper could
// not be installed; the caller falls back to osascript.
func HelperExecutable() (string, error) {
	path, err := installHelper()
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	if _, err := os.Stat(path); err != nil {
		return "", fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	return path, nil
}
