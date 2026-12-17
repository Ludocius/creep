package buildinfo

import (
	"runtime/debug"
	"testing"
	"time"
)

func TestBuiltAt(t *testing.T) {
	vcsTime := func(v string) *debug.BuildInfo {
		return &debug.BuildInfo{Settings: []debug.BuildSetting{{Key: "vcs.revision", Value: "cafe"}, {Key: "vcs.time", Value: v}}}
	}
	release := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	commit := time.Date(2026, 11, 1, 8, 30, 0, 0, time.UTC)
	tests := []struct {
		name   string
		ldDate string
		bi     *debug.BuildInfo
		want   time.Time
		wantOK bool
	}{
		{"ldflags win over vcs.time", "1797328800", vcsTime("2026-11-01T08:30:00Z"), release, true},
		{"vcs.time fallback", "", vcsTime("2026-11-01T08:30:00Z"), commit, true},
		{"vcs.time with an offset is read as UTC", "", vcsTime("2026-11-01T10:30:00+02:00"), commit, true},
		{"malformed ldflags fall back", "2026-12-15", vcsTime("2026-11-01T08:30:00Z"), commit, true},
		{"zero ldflags fall back", "0", vcsTime("2026-11-01T08:30:00Z"), commit, true},
		{"negative ldflags fall back", "-5", nil, time.Time{}, false},
		{"malformed vcs.time is unknown", "", vcsTime("yesterday"), time.Time{}, false},
		{"go install from the proxy has no date", "", &debug.BuildInfo{Main: debug.Module{Version: "v0.9.0", Sum: "h1:x="}}, time.Time{}, false},
		{"no build info", "", nil, time.Time{}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			read := func() (*debug.BuildInfo, bool) { return tt.bi, tt.bi != nil }
			got, ok := builtAt(tt.ldDate, read)
			if ok != tt.wantOK || !got.Equal(tt.want) {
				t.Errorf("builtAt(%q) = %v, %t; want %v, %t", tt.ldDate, got, ok, tt.want, tt.wantOK)
			}
		})
	}
}

func TestTagged(t *testing.T) {
	tests := []struct {
		version string
		want    bool
	}{
		{"v0.11.0", true},
		{"v1.2.3", true},
		{"v0.11.0-rc.1", true},
		{"v0.11.0-rc1", true},
		{"dev", false},
		{"", false},
		{"0.11.0", false},
		{"v0.11.0-3-gabc1234", false},
		{"v0.11.0-dirty", false},
		{"v0.11.0-3-gabc1234-dirty", false},
		{"v0.11.1-0.20261217101010-abcdefabcdef", false},
		{"v0.11", false},
		{"v0.11.0\nv0.12.0", false},
		{"v0.11.0-rc.1 ", false},
	}
	for _, tt := range tests {
		t.Run(tt.version, func(t *testing.T) {
			if got := Tagged(tt.version); got != tt.want {
				t.Errorf("Tagged(%q) = %t, want %t", tt.version, got, tt.want)
			}
		})
	}
}
