package cli

import (
	"strings"
	"testing"
	"time"

	"github.com/Ludocius/creep/internal/calibrate"
	"github.com/Ludocius/creep/internal/exitcode"
)

// noticeNow is the injected clock: no test of the notice reads the wall
// clock (#730).
var noticeNow = time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)

func stamp(version string, age time.Duration, dated bool) func() buildStamp {
	return func() buildStamp { return buildStamp{version: version, built: noticeNow.Add(-age), dated: dated} }
}

func TestStaleNotice(t *testing.T) {
	day := 24 * time.Hour
	tests := []struct {
		name  string
		build buildStamp
		want  string // a substring; "" means no notice
	}{
		{"fresh release", buildStamp{"v0.11.0", noticeNow.Add(-10 * day), true}, ""},
		{"exactly the threshold", buildStamp{"v0.11.0", noticeNow.Add(-staleAfter), true}, ""},
		{"one second past the threshold", buildStamp{"v0.11.0", noticeNow.Add(-staleAfter - time.Second), true}, "creep v0.11.0 is 60 days old; newer releases may exist: " + releasesURL},
		{"stale release", buildStamp{"v0.9.0", noticeNow.Add(-120 * day), true}, "creep v0.9.0 is 120 days old"},
		{"fresh release candidate", buildStamp{"v0.12.0-rc.1", noticeNow.Add(-day), true}, ""},
		{"build date in the future (clock skew)", buildStamp{"v0.11.0", noticeNow.Add(30 * day), true}, ""},
		{"dev build, even fresh", buildStamp{"dev", noticeNow, true}, "creep dev is not a tagged release"},
		{"git describe past a tag", buildStamp{"v0.11.0-3-gabc1234", noticeNow, true}, "not a tagged release"},
		{"dirty build", buildStamp{"v0.11.0-dirty", noticeNow, true}, "not a tagged release"},
		{"pseudo-version", buildStamp{"v0.11.1-0.20261217101010-abcdefabcdef", noticeNow, false}, "not a tagged release"},
		{"go install of a tag has no date", buildStamp{"v0.9.0", time.Time{}, false}, "creep v0.9.0 carries no build date"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := staleNotice(tt.build, noticeNow)
			if tt.want == "" && got != "" {
				t.Fatalf("notice %q, want none", got)
			}
			if !strings.Contains(got, tt.want) {
				t.Fatalf("notice %q, want it to contain %q", got, tt.want)
			}
			if got != "" && !strings.HasSuffix(got, releasesURL) {
				t.Errorf("notice %q does not end with the releases URL", got)
			}
		})
	}
}

// Acceptance (#730): version prints the notice on stderr only, at info;
// --log-level warn and error hide it, and so does log.level in the user
// file (tester T1); a project file cannot, and a config that does not load
// never fails version. The exit code and stdout never change; the version
// text is escaped.
func TestStaleNoticeOnVersion(t *testing.T) {
	stale := stamp("v0.9.0", 120*24*time.Hour, true)
	tests := []struct {
		name          string
		build         func() buildStamp
		user, project string
		args          []string
		want          string // "" means no notice
	}{
		{"stale at the default level", stale, "", "", nil, "creep version: notice: creep v0.9.0 is 120 days old"},
		{"stale at debug", stale, "", "", []string{"--log-level", "debug"}, "creep version: notice: "},
		{"warn hides it", stale, "", "", []string{"--log-level", "warn"}, ""},
		{"error hides it", stale, "", "", []string{"--log-level", "error"}, ""},
		{"user log.level warn hides it", stale, "log:\n  level: warn\n", "", nil, ""},
		{"flag debug wins over the user file", stale, "log:\n  level: error\n", "", []string{"--log-level", "debug"}, "creep version: notice: "},
		{"project cannot quiet it", stale, "", "log:\n  level: error\n", nil, "creep version: notice: "},
		{"project louder keeps it", stale, "", "log:\n  level: debug\n", nil, "creep version: notice: "},
		{"unreadable user file falls back to the flag", stale, "log: [unclosed\n", "", nil, "creep version: notice: "},
		{"unreadable user file, flag warn", stale, "log: [unclosed\n", "", []string{"--log-level", "warn"}, ""},
		{"fresh release", stamp("v0.11.0", time.Hour, true), "", "", nil, ""},
		{"dev build", stamp("dev", 0, true), "", "", nil, "creep version: notice: creep dev is not a tagged release"},
		{"control characters escaped", stamp("v1\x1b[2Jx", 0, true), "", "", nil, "creep v1\\x1b[2Jx is not"},
		{"no stamp prints nothing", nil, "", "", nil, ""},
	}
	var stdouts []string
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			isolateUserConfig(t)
			if tt.user != "" {
				writeUserConfig(t, tt.user)
			}
			t.Chdir(t.TempDir())
			if tt.project != "" {
				mustWrite(t, "creep.yaml", tt.project)
			}
			deps := noModelDeps
			deps.build, deps.now = tt.build, func() time.Time { return noticeNow }
			code, out, errOut := runScanWith(deps, append([]string{"version"}, tt.args...)...)
			if code != exitcode.OK {
				t.Fatalf("exit %d, want 0\n%s", code, errOut)
			}
			checkNotice(t, errOut, tt.want)
			if strings.Contains(out, "notice") {
				t.Errorf("stdout carries the notice:\n%s", out)
			}
			stdouts = append(stdouts, out)
		})
	}
	for i, out := range stdouts {
		if out != stdouts[0] {
			t.Errorf("stdout of case %d differs:\n%s\n---\n%s", i, out, stdouts[0])
		}
	}
}

// Acceptance (#730): a scan prints the notice at info, a user-level
// log.level hides it, and the exit code is the gate's either way.
func TestStaleNoticeOnScan(t *testing.T) {
	tests := []struct {
		name   string
		config string
		args   []string
		want   string
	}{
		{"default level", "", nil, "creep scan: notice: creep v0.9.0 is 120 days old"},
		{"config key warn", "log:\n  level: warn\n", nil, ""},
		{"flag error", "", []string{"--log-level", "error"}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := scanRepo(t, map[string]string{"app.py": "@flask"}, tt.config)
			deps := fakeDeps(&fakeModel{verdict: map[string]string{"sql_injection": "vulnerable"}}, calibrate.TierS)
			deps.build, deps.now = stamp("v0.9.0", 120*24*time.Hour, true), func() time.Time { return noticeNow }
			args := append([]string{"scan", "--config", cfg}, tt.args...)
			code, out, errOut := runScanWith(deps, args...)
			if code != exitcode.GateExceeded {
				t.Fatalf("exit %d, want %d\n%s\n%s", code, exitcode.GateExceeded, out, errOut)
			}
			checkNotice(t, errOut, tt.want)
		})
	}
}

// Acceptance (#730, ADR 0001): doctor prints the notice before any config
// error, so a first run with no model sees it (tester T4); a repository's
// creep.yaml cannot hide it, even when its quieter log.level is refused;
// the user file and --log-level can.
func TestStaleNoticeOnDoctor(t *testing.T) {
	const model = "model:\n  contract: openai\n  endpoint: https://models.example.invalid/v1\n  name: test-model\n"
	tests := []struct {
		name, user, project string
		args                []string
		want, wantErr       string
	}{
		{"project quieter is refused, notice kept", model, "log:\n  level: error\n", nil, "creep doctor: notice: ", "cannot quiet"},
		{"project louder keeps it", model, "log:\n  level: debug\n", nil, "creep doctor: notice: ", "tests never connect"},
		{"no project file", model, "", nil, "creep doctor: notice: ", "tests never connect"},
		{"user log.level warn hides it", model + "log:\n  level: warn\n", "", nil, "", "tests never connect"},
		{"first run without a model", "", "", nil, "creep doctor: notice: ", "model"},
		{"first run, flag error hides it", "", "", []string{"--log-level", "error"}, "", "model"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			isolateUserConfig(t)
			if tt.user != "" {
				writeUserConfig(t, tt.user)
			}
			t.Chdir(t.TempDir())
			if tt.project != "" {
				mustWrite(t, "creep.yaml", tt.project)
			}
			deps := noModelDeps
			deps.build, deps.now = stamp("dev", 0, true), func() time.Time { return noticeNow }
			code, _, errOut := runScanWith(deps, append([]string{"doctor"}, tt.args...)...)
			if code != exitcode.ConfigError {
				t.Fatalf("exit %d, want %d\n%s", code, exitcode.ConfigError, errOut)
			}
			checkNotice(t, errOut, tt.want)
			if !strings.Contains(errOut, tt.wantErr) {
				t.Errorf("stderr lacks %q:\n%s", tt.wantErr, errOut)
			}
		})
	}
}

// Tester T3 (#730): an MCP scan never carries the notice into the log the
// client reads, whatever the server's deps hold.
func TestForMCPDropsStaleNotice(t *testing.T) {
	tests := []struct {
		name  string
		build func() buildStamp
	}{
		{"production stamp", currentBuild},
		{"stale stamp", stamp("v0.9.0", 120*24*time.Hour, true)},
		{"none", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := noModelDeps
			d.build = tt.build
			if d.forMCP().build != nil {
				t.Error("forMCP kept the staleness stamp")
			}
		})
	}
}

// checkNotice fails unless stderr holds want on one line, or no notice at
// all when want is "".
func checkNotice(t *testing.T, errOut, want string) {
	t.Helper()
	if want == "" {
		if strings.Contains(errOut, ": notice: ") {
			t.Errorf("notice printed, want none:\n%s", errOut)
		}
		return
	}
	if strings.Count(errOut, ": notice: ") != 1 || !strings.Contains(errOut, want) {
		t.Errorf("stderr wants one notice with %q:\n%s", want, errOut)
	}
	if strings.Contains(errOut, "\x1b") {
		t.Errorf("stderr carries a raw escape:\n%s", errOut)
	}
}
