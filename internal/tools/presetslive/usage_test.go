package presetslive

import (
	"strings"
	"testing"
)

// Protection (#643): for a preset that names an output envelope the doctor
// step expects reported, and fails unless the consented run's one
// egress.log shows a call to the endpoint and the usage the CLI reported
// on each, never an estimate: a renamed or missing usage field, which the
// gateway charges the #488 bound, must fail the live check. pass and
// tools-on, for a CLI or HTTP model with no envelope, ignore the log.
func TestPresetsLiveReportedUsage(t *testing.T) {
	tests := []struct {
		name, expect, usage string
		code                int
		want                string // in the output
	}{
		{"every call reported", "reported", "reported", 0, "egress.log: 2 calls to " + endpoint + ", each with the usage the CLI reported"},
		{"one call estimated", "reported", "estimated", 1, "charged an estimate: the usage in the CLI's output was not read"},
		{"estimated result without its request", "reported", "stray", 1, "charged an estimate"},
		// A grep piped into grep -q would stop at the first line and fail
		// the pipe on SIGPIPE under pipefail, reading the match as none.
		{"estimated first in a long log", "reported", "early", 1, "charged an estimate"},
		{"calls to another endpoint only", "reported", "other", 1, "egress.log holds no call to " + endpoint},
		{"a call without a result", "reported", "noresult", 1, `want one result line for "id":"BBBB"`},
		{"result of a longer id", "reported", "prefix", 1, `want one result line for "id":"BBBB"`},
		{"two results for one call", "reported", "twice", 1, `want one result line for "id":"AAAA"`},
		{"a failed call", "reported", "failed", 1, `"id":"AAAA" has no reported usage`},
		{"no egress.log", "reported", "none", 1, "want one egress.log from the consented doctor run"},
		{"two run directories", "reported", "twologs", 1, "want one egress.log from the consented doctor run"},
		{"reported but a probe fails", "reported", "probe", 1, "exited 3, want 0"},
		{"no envelope: an estimate passes", "pass", "estimated", 0, "creep doctor exited 0 (pass)"},
		{"no envelope: no log passes", "pass", "none", 0, "creep doctor exited 0 (pass)"},
		{"tools-on control ignores the log", "tools-on", "estimated", 0, "creep doctor exited 3 (tools-on)"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := map[string]string{"TEST_KEY": fakeKey, "FAKE_USAGE": tt.usage}
			switch {
			case tt.expect == "tools-on":
				env["FAKE_RESULT"] = "tools"
			case tt.usage == "probe": // a reported log, but doctor exits 3
				env["FAKE_RESULT"], env["FAKE_USAGE"] = "probe", "reported"
			}
			r := runPresetsScript(t, env, "doctor", tt.expect, "TEST_KEY")
			if r.code != tt.code || !strings.Contains(r.out, tt.want) {
				t.Fatalf("exit %d, want %d; output %q, want %q", r.code, tt.code, r.out, tt.want)
			}
			if tt.expect != "reported" && strings.Contains(r.out, "egress.log") {
				t.Errorf("expect %s read egress.log: %q", tt.expect, r.out)
			}
			checkDoctorRuns(t, r.log)
		})
	}
}
