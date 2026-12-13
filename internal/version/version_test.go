package version

import (
	"runtime"
	"runtime/debug"
	"strings"
	"testing"
)

func TestGet(t *testing.T) {
	tests := []struct {
		name      string
		ldflag    string
		buildInfo *debug.BuildInfo // nil: no build info available
		want      Info
	}{
		{
			name: "no build info",
			want: Info{Version: "dev"},
		},
		{
			name:      "devel build with VCS stamp",
			buildInfo: buildInfo("(devel)", "0123456789abcdef0123", "true"),
			want:      Info{Version: "dev", Commit: "0123456789abcdef0123", Modified: true},
		},
		{
			name:      "module version from go install",
			buildInfo: buildInfo("v0.2.0", "", ""),
			want:      Info{Version: "v0.2.0"},
		},
		{
			name:      "ldflags win over the module version",
			ldflag:    "v0.1.0",
			buildInfo: buildInfo("v0.0.0-20261213000000-0123456789ab", "0123456789ab", "false"),
			want:      Info{Version: "v0.1.0", Commit: "0123456789ab"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			stub(t, tt.ldflag, tt.buildInfo)
			got := Get()
			tt.want.GoVersion = runtime.Version()
			tt.want.Platform = runtime.GOOS + "/" + runtime.GOARCH
			if got != tt.want {
				t.Errorf("Get() = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestInfoString(t *testing.T) {
	tests := []struct {
		info Info
		want string
	}{
		{
			info: Info{Version: "v0.1.0", Commit: "0123456789abcdef", GoVersion: "go1.27.5", Platform: "linux/amd64"},
			want: "v0.1.0 (commit 0123456789ab, go1.27.5, linux/amd64)",
		},
		{
			info: Info{Version: "dev", Commit: "abc", Modified: true, GoVersion: "go1.27.5", Platform: "darwin/arm64"},
			want: "dev (commit abc-dirty, go1.27.5, darwin/arm64)",
		},
		{
			info: Info{Version: "dev", GoVersion: "go1.27.5", Platform: "darwin/arm64"},
			want: "dev (commit unknown, go1.27.5, darwin/arm64)",
		},
	}
	for _, tt := range tests {
		if got := tt.info.String(); got != tt.want {
			t.Errorf("String() = %q, want %q", got, tt.want)
		}
	}
}

// TestRealBuildInfo checks Get against the build info of the test binary
// itself, without stubs.
func TestRealBuildInfo(t *testing.T) {
	got := Get().String()
	if !strings.Contains(got, runtime.Version()) {
		t.Errorf("Get().String() = %q, want it to contain %q", got, runtime.Version())
	}
}

func buildInfo(mainVersion, revision, modified string) *debug.BuildInfo {
	bi := &debug.BuildInfo{Main: debug.Module{Path: "github.com/momoElbn/vramless", Version: mainVersion}}
	if revision != "" {
		bi.Settings = append(bi.Settings, debug.BuildSetting{Key: "vcs.revision", Value: revision})
	}
	if modified != "" {
		bi.Settings = append(bi.Settings, debug.BuildSetting{Key: "vcs.modified", Value: modified})
	}
	return bi
}

func stub(t *testing.T, ldflag string, bi *debug.BuildInfo) {
	t.Helper()
	oldVersion, oldRead := Version, readBuildInfo
	t.Cleanup(func() { Version, readBuildInfo = oldVersion, oldRead })
	Version = ldflag
	readBuildInfo = func() (*debug.BuildInfo, bool) { return bi, bi != nil }
}
