package buildinfo

import (
	"runtime"
	"runtime/debug"
	"testing"
)

func TestResolve(t *testing.T) {
	embedded := &debug.BuildInfo{
		GoVersion: "go1.99.0",
		Main:      debug.Module{Version: "v0.2.0"},
		Settings: []debug.BuildSetting{
			{Key: "vcs.revision", Value: "deadbeef"},
			{Key: "vcs.modified", Value: "false"},
		},
	}
	dirty := &debug.BuildInfo{
		Main: debug.Module{Version: "(devel)"},
		Settings: []debug.BuildSetting{
			{Key: "vcs.revision", Value: "cafe"},
			{Key: "vcs.modified", Value: "true"},
		},
	}
	goInstall := &debug.BuildInfo{
		GoVersion: "go1.99.0",
		Main:      debug.Module{Version: "v0.9.0", Sum: "h1:abc="},
	}
	goInstallNoSum := &debug.BuildInfo{Main: debug.Module{Version: "v0.9.0"}}
	devel := &debug.BuildInfo{Main: debug.Module{Version: "(devel)", Sum: "h1:ignored="}}
	tests := []struct {
		name      string
		ldVersion string
		ldCommit  string
		bi        *debug.BuildInfo
		want      Info
	}{
		{"ldflags win", "v0.1.0", "abc1234", embedded, Info{"v0.1.0", "abc1234", "go1.99.0"}},
		{"embedded fallback", "", "", embedded, Info{"v0.2.0", "deadbeef", "go1.99.0"}},
		{"devel and dirty", "", "", dirty, Info{"dev", "cafe-dirty", runtime.Version()}},
		{"no build info", "", "", nil, Info{"dev", "unknown", runtime.Version()}},
		{"partial ldflags", "v1.0.0", "", embedded, Info{"v1.0.0", "deadbeef", "go1.99.0"}},
		{"release over go install info", "v0.9.0", "abc1234", goInstall, Info{"v0.9.0", "abc1234", "go1.99.0"}},
		{"go install", "", "", goInstall, Info{"v0.9.0", "not embedded (go install, module h1:abc=)", "go1.99.0"}},
		{"go install without sum", "", "", goInstallNoSum, Info{"v0.9.0", "not embedded (go install)", runtime.Version()}},
		{"devel without revision", "", "", devel, Info{"dev", "unknown", runtime.Version()}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			read := func() (*debug.BuildInfo, bool) { return tt.bi, tt.bi != nil }
			got := resolve(tt.ldVersion, tt.ldCommit, read)
			if got != tt.want {
				t.Errorf("got %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestResolveWithoutRevision(t *testing.T) {
	tests := []struct {
		name     string
		settings []debug.BuildSetting
		want     string
	}{
		{"no vcs settings", nil, unknown},
		{"modified without revision", []debug.BuildSetting{{Key: "vcs.modified", Value: "true"}}, unknown},
		{"empty revision", []debug.BuildSetting{{Key: "vcs.revision", Value: ""}}, unknown},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			bi := &debug.BuildInfo{Settings: tt.settings}
			read := func() (*debug.BuildInfo, bool) { return bi, true }
			if got := resolve("", "", read).Commit; got != tt.want {
				t.Errorf("Commit = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestGetIsNeverEmpty(t *testing.T) {
	info := Get()
	tests := []struct {
		field string
		value string
	}{
		{"Version", info.Version},
		{"Commit", info.Commit},
		{"GoVersion", info.GoVersion},
	}
	for _, tt := range tests {
		t.Run(tt.field, func(t *testing.T) {
			if tt.value == "" {
				t.Errorf("Get().%s is empty", tt.field)
			}
		})
	}
}

// TestFromModuleProxy tells a go install build from the module proxy, which
// creep update leaves to go install, from a build of a checkout (ADR 0047).
func TestFromModuleProxy(t *testing.T) {
	tests := []struct {
		name string
		bi   *debug.BuildInfo
		ok   bool
		want bool
	}{
		{"module proxy", &debug.BuildInfo{Main: debug.Module{Version: "v0.11.0", Sum: "h1:abc="}}, true, true},
		{"checkout with a tag", &debug.BuildInfo{Main: debug.Module{Version: "v0.11.0"}}, true, false},
		{"devel", &debug.BuildInfo{Main: debug.Module{Version: "(devel)"}}, true, false},
		{"no build info", nil, false, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			read := func() (*debug.BuildInfo, bool) { return tt.bi, tt.ok }
			if got := fromModuleProxy(read); got != tt.want {
				t.Fatalf("fromModuleProxy = %v, want %v", got, tt.want)
			}
		})
	}
}
