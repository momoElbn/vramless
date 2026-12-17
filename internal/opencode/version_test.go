package opencode

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestParseVersion(t *testing.T) {
	for in, want := range map[string]Version{
		"2.5.1\n":                  {2, 5, 1},
		"opencode v2.5.1":          {2, 5, 1},
		"opencode 1.14.0 (darwin)": {1, 14, 0},
	} {
		got, err := ParseVersion(in)
		if err != nil || got != want {
			t.Errorf("ParseVersion(%q) = %v, %v; want %v", in, got, err, want)
		}
	}
	if _, err := ParseVersion("no number here"); err == nil {
		t.Error("want an error when there is no version")
	}
}

func TestVersionCheck(t *testing.T) {
	if err := (Version{2, 5, 1}).Check(); err != nil {
		t.Errorf("2.5.1: %v", err)
	}
	for _, v := range []Version{{1, 9, 0}, {3, 0, 0}} {
		err := v.Check()
		if err == nil || !strings.Contains(err.Error(), v.String()) {
			t.Errorf("%v: err = %v, want a message naming the version", v, err)
		}
	}
}

func TestDetectVersion(t *testing.T) {
	look := func(string) (string, error) { return "/bin/opencode", nil }
	run := func(_ context.Context, name string, args ...string) ([]byte, error) {
		if name != "/bin/opencode" || len(args) != 1 || args[0] != "--version" {
			t.Errorf("ran %q %v", name, args)
		}
		return []byte("2.5.1\n"), nil
	}
	v, err := DetectVersion(context.Background(), look, run)
	if err != nil || v != (Version{2, 5, 1}) {
		t.Errorf("DetectVersion = %v, %v", v, err)
	}

	notFound := func(string) (string, error) { return "", errors.New("not found") }
	if _, err := DetectVersion(context.Background(), notFound, run); !errors.Is(err, ErrNotInstalled) {
		t.Errorf("not installed: err = %v", err)
	}

	failing := func(context.Context, string, ...string) ([]byte, error) { return []byte("boom"), errors.New("exit 1") }
	if _, err := DetectVersion(context.Background(), look, failing); err == nil || errors.Is(err, ErrNotInstalled) {
		t.Errorf("failing run: err = %v", err)
	}
}

func TestAgentModels(t *testing.T) {
	for v, want := range map[Version]bool{
		{2, 5, 1}: true, {2, 5, 2}: true, {2, 6, 0}: true,
		{2, 5, 0}: false, {2, 3, 2}: false, {1, 9, 9}: false, {3, 0, 0}: false,
	} {
		if got := v.AgentModels(); got != want {
			t.Errorf("%s.AgentModels() = %v, want %v", v, got, want)
		}
	}
}
