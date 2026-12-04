package presetslive

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Protection (v0.9.0 release pentest P1): confined-doctor runs the codex
// tools-on control as a throwaway user that cannot read the runner user's
// home or RUNNER_TEMP, from a copy outside them with an empty home, and
// keeps from the environment only the key and MODEL_CONFIG, by name, so
// the key is on no argv and nothing else of the step reaches the model's
// tool calls. If the user can read either directory, nothing runs.
func TestPresetsLiveConfinedDoctor(t *testing.T) {
	withKey := map[string]string{"TEST_KEY": fakeKey, "OTHER_SECRET": "s3cr3t-value"}
	tests := []struct {
		name   string
		env    map[string]string
		args   []string
		code   int
		want   string
		doctor int
	}{
		{"control fails on the canary", merge(withKey, "FAKE_RESULT", "tools"), []string{"confined-doctor", "tools-on", "TEST_KEY"}, 0, "creep doctor exited 3 (tools-on)", 2},
		{"control passes", merge(withKey, "FAKE_RESULT", "pass"), []string{"confined-doctor", "tools-on", "TEST_KEY"}, 1, "exited 0, want 3", 2},
		{"key leaks", merge(withKey, "FAKE_RESULT", "prefix"), []string{"confined-doctor", "pass", "TEST_KEY"}, 1, "holds part of the TEST_KEY value", 2},
		{"user can read the runner's files", merge(withKey, "FAKE_OTHER_READS", "1"), []string{"confined-doctor", "tools-on", "TEST_KEY"}, 1, "the tools-on control does not run", 0},
		{"no key skips", nil, []string{"confined-doctor", "tools-on", "TEST_KEY"}, 0, "::notice title=presets-live::TEST_KEY is not set", 0},
		{"key variable not a name", withKey, []string{"confined-doctor", "tools-on", "TEST_KEY,PATH"}, 1, "not an environment name", 0},
		{"missing argument", withKey, []string{"confined-doctor", "tools-on"}, 1, "usage", 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := runPresetsScript(t, tt.env, tt.args...)
			if r.code != tt.code || !strings.Contains(r.out, tt.want) {
				t.Fatalf("exit %d, want %d; output %q, want %q", r.code, tt.code, r.out, tt.want)
			}
			if n := strings.Count(r.log, "argv="); n != tt.doctor {
				t.Errorf("creep ran %d times, want %d", n, tt.doctor)
			}
			if keyPartIn(r.out) {
				t.Errorf("the key reached the output: %q", r.out)
			}
			checkSudoCalls(t, r.log, tt.doctor > 0)
			checkConfinedRuns(t, r.log)
			checkDoctorRuns(t, r.log)
		})
	}
}

// checkSudoCalls requires sudo to see no key on its argv, and a run to go
// through "sudo -u creep-control --preserve-env=TEST_KEY,MODEL_CONFIG" and
// remove its directory afterwards.
func checkSudoCalls(t *testing.T, log string, ran bool) {
	t.Helper()
	for _, line := range strings.Split(log, "\n") {
		if strings.HasPrefix(line, "sudo ") && keyPartIn(line) {
			t.Errorf("the key is on sudo's argv: %q", line)
		}
	}
	if !ran {
		if strings.Contains(log, "--preserve-env") {
			t.Errorf("doctor ran confined although it should not:\n%s", log)
		}
		return
	}
	for _, want := range []string{"sudo -u creep-control test -r ", "sudo -u creep-control --preserve-env=TEST_KEY,MODEL_CONFIG -- env HOME=/tmp/creep-control.", "sudo rm -rf -- /tmp/creep-control."} {
		if !strings.Contains(log, want) {
			t.Errorf("no sudo call %q:\n%s", want, log)
		}
	}
}

// checkConfinedRuns requires each confined creep run to have an empty home
// under its own directory and no variable of the step but the key and
// MODEL_CONFIG, and the directory to be gone.
func checkConfinedRuns(t *testing.T, log string) {
	t.Helper()
	for _, line := range strings.Split(log, "\n") {
		home, ok := strings.CutPrefix(line, "home=")
		if ok && !strings.HasPrefix(home, "/tmp/creep-control.") {
			t.Errorf("confined run with home %q", home)
		}
		if ok {
			if _, err := os.Stat(filepath.Dir(home)); err == nil {
				t.Errorf("the confined directory %s is still there", filepath.Dir(home))
			}
		}
		names, ok := strings.CutPrefix(line, "env=")
		if ok && (strings.Contains(names, "OTHER_SECRET") || strings.Contains(names, "GITHUB_PATH") || !strings.Contains(names, "TEST_KEY")) {
			t.Errorf("confined run environment %q, want only the key and MODEL_CONFIG of the step", names)
		}
	}
}
