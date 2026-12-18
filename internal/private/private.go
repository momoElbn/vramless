// Package private creates the directories and files that only their owner may
// read: the usage database, the config, the stack's state, the service's log.
//
// On macOS and Linux that is the mode, 0700 for a directory and 0600 for a file.
// Windows has no such modes: os.MkdirAll and os.WriteFile ignore them, and what
// is left is the access list the parent directory hands down. So there the
// directory gets a protected access list of its own, with one entry, the person
// running vramless, that everything created under it inherits (PLAN.md, Phase 11C).
package private

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// MkdirAll creates dir and any parents it needs, readable by its owner alone.
// A directory that exists already is left as it is: it may be the person's own
// home, and its access list is theirs to set.
func MkdirAll(dir string) error {
	dir = filepath.Clean(dir)
	// The topmost directory this call creates: on Windows its access list is
	// what the others below it inherit.
	top := ""
	for d := dir; ; d = filepath.Dir(d) {
		if _, err := os.Stat(d); err == nil {
			break
		} else if !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("private: %w", err)
		}
		top = d
		if filepath.Dir(d) == d {
			break
		}
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("private: %w", err)
	}
	if top == "" {
		return nil
	}
	if err := restrict(top, true); err != nil {
		return fmt.Errorf("private: restrict %s: %w", top, err)
	}
	return nil
}

// WriteFile writes data to path, readable by its owner alone, in a directory
// MkdirAll made (or the person's own, on Windows: a file made there inherits
// what the directory says, which is theirs already).
func WriteFile(path string, data []byte) error {
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return err
	}
	// The mode of an existing file is not changed by WriteFile.
	return restrict(path, false)
}

// Restrict makes an existing file or directory readable by its owner alone.
func Restrict(path string) error {
	info, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("private: %w", err)
	}
	if err := restrict(path, info.IsDir()); err != nil {
		return fmt.Errorf("private: restrict %s: %w", path, err)
	}
	return nil
}

// Check reports why path is readable by someone besides its owner, or nil.
func Check(path string) error { return check(path) }
