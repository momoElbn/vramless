// Package version reports the version of the vramless binaries.
//
// Release builds set Version with
//
//	-ldflags "-X github.com/momoElbn/vramless/internal/version.Version=v0.1.0"
//
// Other builds fall back to the module version and VCS revision that the Go
// toolchain records in the binary.
package version

import (
	"fmt"
	"regexp"
	"runtime"
	"runtime/debug"
)

// Version is the release version, set at link time. Empty means "not set".
var Version = ""

// ReadBuildInfo is replaced in tests.
var ReadBuildInfo = debug.ReadBuildInfo

// Info describes the running binary.
type Info struct {
	Version   string // release version, module version, or "dev"
	Commit    string // VCS revision, empty if unknown
	Modified  bool   // the working tree had uncommitted changes at build time
	GoVersion string
	Platform  string // GOOS/GOARCH
}

// Get returns the version information of the running binary.
func Get() Info {
	info := Info{
		Version:   Version,
		GoVersion: runtime.Version(),
		Platform:  runtime.GOOS + "/" + runtime.GOARCH,
	}
	bi, ok := ReadBuildInfo()
	if ok {
		if info.Version == "" && bi.Main.Version != "" && bi.Main.Version != "(devel)" {
			info.Version = bi.Main.Version
		}
		for _, s := range bi.Settings {
			switch s.Key {
			case "vcs.revision":
				info.Commit = s.Value
			case "vcs.modified":
				info.Modified = s.Value == "true"
			}
		}
	}
	if info.Version == "" {
		info.Version = "dev"
	}
	return info
}

// String returns what --version prints: a release is just its version, "v0.1.0".
// Any other build says what it was built from, such as
// "dev (commit 1a2b3c4d5e6f, go1.27.5, linux/amd64)", for a bug report.
func (i Info) String() string {
	if i.IsRelease() {
		return i.Version
	}
	commit := i.Commit
	if len(commit) > 12 {
		commit = commit[:12]
	}
	if commit == "" {
		commit = "unknown"
	}
	if i.Modified {
		commit += "-dirty"
	}
	return fmt.Sprintf("%s (commit %s, %s, %s)", i.Version, commit, i.GoVersion, i.Platform)
}

// pseudoVersion matches what the Go toolchain makes of a build between tags,
// such as v0.0.0-20261215161337-28921b9613f6+dirty.
var pseudoVersion = regexp.MustCompile(`[-.]\d{14}-[0-9a-f]{12}`)

// IsRelease reports whether this is a tagged release, not a development build
// or one made between tags.
func (i Info) IsRelease() bool {
	return i.Version != "dev" && !pseudoVersion.MatchString(i.Version)
}

// Short is the version for a headline: a release as it is, any other build as
// "dev" and the first seven characters of its commit, "+dirty" if the tree had
// uncommitted changes.
func (i Info) Short() string {
	if i.IsRelease() {
		return i.Version
	}
	out := "dev"
	if i.Commit != "" {
		out += " " + i.Commit[:min(len(i.Commit), 7)]
	}
	if i.Modified {
		out += "+dirty"
	}
	return out
}
