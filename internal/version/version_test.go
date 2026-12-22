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
			want: "v0.1.0", // a release shows its version only, not the commit
		},
		{
			info: Info{Version: "v0.1.1-0.20261215161337-0123456789ab", Commit: "0123456789abcdef", GoVersion: "go1.27.5", Platform: "linux/amd64"},
			want: "v0.1.1-0.20261215161337-0123456789ab (commit 0123456789ab, go1.27.5, linux/amd64)",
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

// TestIsRelease is what `status` uses to tell a release from a development
// build: only a release knows whether the user upgraded.
func TestIsRelease(t *testing.T) {
	tests := []struct {
		version string
		want    bool
	}{
		{"v0.3.2", true},
		{"v1.0", true},
		{"v0.1.0-rc.1", true},
		{"v0.0.0-20261215161337-28921b9613f6", false},
		{"dev", false},
	}
	for _, tt := range tests {
		if got := (Info{Version: tt.version}).IsRelease(); got != tt.want {
			t.Errorf("IsRelease(%q) = %v, want %v", tt.version, got, tt.want)
		}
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
	oldVersion, oldRead := Version, ReadBuildInfo
	t.Cleanup(func() { Version, ReadBuildInfo = oldVersion, oldRead })
	Version = ldflag
	ReadBuildInfo = func() (*debug.BuildInfo, bool) { return bi, bi != nil }
}

func TestInfoShort(t *testing.T) {
	for _, tc := range []struct {
		info Info
		want string
	}{
		{Info{Version: "v0.1.0", Commit: "28921b9613f6"}, "v0.1.0"},
		{Info{Version: "v0.1.0-rc.1", Modified: true}, "v0.1.0-rc.1"},
		{Info{Version: "v0.0.0-20261215161337-28921b9613f6+dirty", Commit: "28921b9613f6", Modified: true}, "dev 28921b9+dirty"},
		{Info{Version: "v0.1.1-0.20261215161337-28921b9613f6", Commit: "28921b9613f6"}, "dev 28921b9"},
		{Info{Version: "dev"}, "dev"},
		{Info{Version: "dev", Commit: "abc"}, "dev abc"},
	} {
		if got := tc.info.Short(); got != tc.want {
			t.Errorf("%+v: Short() = %q, want %q", tc.info, got, tc.want)
		}
	}
}
