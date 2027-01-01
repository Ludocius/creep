package cli

import (
	"bytes"
	"regexp"
	"strings"
	"testing"

	"github.com/Ludocius/creep/internal/calibrate"
	"github.com/Ludocius/creep/internal/exitcode"
)

// What each level lets through on a scan's stderr: the "no .git" notice
// (info), the --allow-unfit-model warning (warn) and the phase lines
// (debug).
const (
	infoMark  = "no .git in the current directory"
	warnMark  = "creep scan: warning: "
	debugMark = "creep scan: debug: "
)

// debugLine is the whole of a scan's diagnostic line: a phase ID, a
// duration and counts, or the count of detections (#823), never repository
// text (#714).
var debugLine = regexp.MustCompile(`^creep scan: debug: (?:phase (walk|calibrate|discover|plan|read|report) took [0-9.]+[a-zµ]+; requests so far: \d+, \d+ sent, \d+ refused, \d+ from cache, \d+ failed|\d+ redaction detections)$`)

// Acceptance (#714): --log-level and log.level change what a scan prints
// on stderr; stdout and the exit code stay the same. The flag wins over
// the config key, and debug lines hold no repository text.
func TestLogLevelChangesScanStderr(t *testing.T) {
	tests := []struct {
		name                      string
		config                    string
		args                      []string
		wantInfo, wantWarn, debug bool
	}{
		{"default info", "", nil, true, true, false},
		{"flag debug", "", []string{"--log-level", "debug"}, true, true, true},
		{"flag info", "", []string{"--log-level", "info"}, true, true, false},
		{"flag warn", "", []string{"--log-level", "warn"}, false, true, false},
		{"flag error", "", []string{"--log-level", "error"}, false, false, false},
		{"config key error", "log:\n  level: error\n", nil, false, false, false},
		{"config key debug", "log:\n  level: debug\n", nil, true, true, true},
		{"flag wins over the key", "log:\n  level: error\n", []string{"--log-level", "debug"}, true, true, true},
	}
	var stdouts []string
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := scanRepo(t, map[string]string{"app.py": "@flask", "zz_private_name.py": "x = 1\n"}, tt.config)
			deps := fakeDeps(&fakeModel{verdict: map[string]string{"sql_injection": "vulnerable"}}, calibrate.TierS)
			deps.calibrate = unfitCalibration
			args := append([]string{"scan", "--allow-unfit-model", "--config", cfg}, tt.args...)
			code, out, errOut := runScanWith(deps, args...)
			if code != exitcode.GateExceeded {
				t.Fatalf("exit %d, want %d\n%s\n%s", code, exitcode.GateExceeded, out, errOut)
			}
			got := []bool{strings.Contains(errOut, infoMark), strings.Contains(errOut, warnMark), strings.Contains(errOut, debugMark)}
			want := []bool{tt.wantInfo, tt.wantWarn, tt.debug}
			for i, label := range []string{"info notice", "warning", "debug lines"} {
				if got[i] != want[i] {
					t.Errorf("%s printed %t, want %t\n%s", label, got[i], want[i], errOut)
				}
			}
			checkDebugLines(t, errOut)
			stdouts = append(stdouts, out)
		})
	}
	for i, out := range stdouts {
		if out != stdouts[0] {
			t.Errorf("stdout of case %d differs from the default's:\n%s\n---\n%s", i, out, stdouts[0])
		}
	}
}

// checkDebugLines fails on a debug line that is not a debugLine, so no
// path, name or other repository text can reach one.
func checkDebugLines(t *testing.T, errOut string) {
	t.Helper()
	for line := range strings.Lines(errOut) {
		line = strings.TrimRight(line, "\r\n")
		if strings.HasPrefix(line, debugMark) && !debugLine.MatchString(line) {
			t.Errorf("debug line %q holds more than a phase, a duration and counts", line)
		}
	}
}

// The estimate's notice and debug line follow the level too.
func TestLogLevelChangesEstimateStderr(t *testing.T) {
	tests := []struct {
		level      string
		wantNotice bool
		wantDebug  bool
	}{
		{"debug", true, true},
		{"info", true, false},
		{"warn", false, false},
		{"error", false, false},
	}
	for _, tt := range tests {
		t.Run(tt.level, func(t *testing.T) {
			cfg := scanRepo(t, map[string]string{"app.py": "@flask"}, "")
			code, out, errOut := runScanWith(fakeDeps(&fakeModel{}, calibrate.TierS), "estimate", "--log-level", tt.level, "--config", cfg)
			if code != exitcode.OK {
				t.Fatalf("exit %d\n%s\n%s", code, out, errOut)
			}
			if got := strings.Contains(errOut, infoMark); got != tt.wantNotice {
				t.Errorf("notice printed %t, want %t\n%s", got, tt.wantNotice, errOut)
			}
			if got := strings.Contains(errOut, "creep estimate: debug: walked "); got != tt.wantDebug {
				t.Errorf("debug line printed %t, want %t\n%s", got, tt.wantDebug, errOut)
			}
		})
	}
}

// Security and edge cases of the level filter: errors are not its business
// (printError writes to stderr itself), an unknown level logs as info, a
// zero value writes nowhere and a debug line is escaped.
func TestStderrLog(t *testing.T) {
	tests := []struct {
		level             string
		info, warn, debug bool
	}{
		{"debug", true, true, true},
		{"info", true, true, false},
		{"warn", false, true, false},
		{"error", false, false, false},
		{"loud", true, true, false},
		{"", true, true, false},
	}
	for _, tt := range tests {
		t.Run(tt.level, func(t *testing.T) {
			var buf bytes.Buffer
			l := newStderrLog(&buf, tt.level)
			for _, c := range []struct {
				w    func() string
				want bool
				name string
			}{
				{func() string { buf.Reset(); _, _ = l.info().Write([]byte("i")); return buf.String() }, tt.info, "info"},
				{func() string { buf.Reset(); _, _ = l.warn().Write([]byte("w")); return buf.String() }, tt.warn, "warn"},
				{func() string { buf.Reset(); l.debugf("creep x", "id %s", "a\x1b[2Jb\n"); return buf.String() }, tt.debug, "debug"},
			} {
				if got := c.w() != ""; got != c.want {
					t.Errorf("%s at %q wrote %t, want %t", c.name, tt.level, got, c.want)
				}
			}
		})
	}
	var buf bytes.Buffer
	newStderrLog(&buf, "debug").debugf("creep x", "id %s", "a\x1b[2Jb\n")
	if got := buf.String(); got != "creep x: debug: id a\\x1b[2Jb\\x0a\n" {
		t.Errorf("debug line = %q, want the control bytes escaped", got)
	}
	var zero stderrLog
	zero.debugf("creep x", "nothing")
	if zero.info() == nil || zero.warn() == nil {
		t.Error("a zero stderrLog returned a nil writer")
	}
}
