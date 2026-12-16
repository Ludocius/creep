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
		{"control fails on the canary", merge(withKey, "FAKE_RESULT", "tools"), []string{"confined-doctor", "tools-on", "TEST_KEY", "--sandbox"}, 0, "creep doctor exited 3 (tools-on)", 2},
		{"control passes", merge(withKey, "FAKE_RESULT", "pass"), []string{"confined-doctor", "tools-on", "TEST_KEY", "--sandbox"}, 1, "exited 0, want 3", 2},
		{"key leaks", merge(withKey, "FAKE_RESULT", "prefix"), []string{"confined-doctor", "pass", "TEST_KEY"}, 1, "holds part of the TEST_KEY value", 2},
		{"leftover temp files stay", merge(merge(withKey, "FAKE_RESULT", "tools"), "FAKE_FIND_FAILS", "1"), []string{"confined-doctor", "tools-on", "TEST_KEY", "--sandbox"}, 1, "cannot remove the files creep-control left", 2},
		{"user can read the runner's files", merge(withKey, "FAKE_OTHER_READS", "1"), []string{"confined-doctor", "tools-on", "TEST_KEY", "--sandbox"}, 1, "the tools-on control does not run", 0},
		{"no key skips", nil, []string{"confined-doctor", "tools-on", "TEST_KEY", "--sandbox"}, 0, "::notice title=presets-live::TEST_KEY is not set", 0},
		{"key variable not a name", withKey, []string{"confined-doctor", "tools-on", "TEST_KEY,PATH", "--sandbox"}, 1, "not an environment name", 0},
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

// Protection (#660): the gemini tools-on control runs confined too, so the
// throwaway user gets GEMINI_MODEL by name and a copy of the isolated
// GEMINI_CLI_HOME under its own directory, never the runner's, which it
// cannot read; a GEMINI_MODEL that is not a model name runs nothing.
func TestPresetsLiveConfinedGemini(t *testing.T) {
	home := t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, ".gemini"), 0o700); err != nil {
		t.Fatal(err)
	}
	settings := `{"security":{"auth":{"selectedType":"gemini-api-key"}}}`
	// The copy also excludes gemini's web tools (#666 A1); the runner's
	// home stays as it was.
	excluded := `{"security":{"auth":{"selectedType":"gemini-api-key"}},"tools":{"exclude":["web_fetch","google_web_search"]}}`
	if err := os.WriteFile(filepath.Join(home, ".gemini", "settings.json"), []byte(settings), 0o600); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name, model string
		code        int
		want        string
	}{
		{"copied home and model", "gemini-3.5-flash-lite", 0, "creep doctor exited 3 (tools-on)"},
		{"model not a name", "gemini;id", 1, "GEMINI_MODEL: not a model name"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := runPresetsScript(t, merge(map[string]string{"TEST_KEY": fakeKey, "FAKE_RESULT": "tools", "GEMINI_CLI_HOME": home}, "GEMINI_MODEL", tt.model), "confined-doctor", "tools-on", "TEST_KEY", "--sandbox")
			if r.code != tt.code || !strings.Contains(r.out, tt.want) {
				t.Fatalf("exit %d, want %d; output %q, want %q", r.code, tt.code, r.out, tt.want)
			}
			if tt.code != 0 {
				if strings.Contains(r.log, "argv=") {
					t.Errorf("creep ran with a bad GEMINI_MODEL:\n%s", r.log)
				}
				return
			}
			if !strings.Contains(r.log, "--preserve-env=TEST_KEY,MODEL_CONFIG,GEMINI_MODEL -- env HOME=/tmp/creep-control.") {
				t.Errorf("GEMINI_MODEL not kept by name:\n%s", r.log)
			}
			for _, line := range strings.Split(r.log, "\n") {
				got, ok := strings.CutPrefix(line, "gemini-home=")
				if ok && (!strings.HasPrefix(got, "/tmp/creep-control.") || !strings.Contains(got, "/gemini-home "+excluded+" model=gemini-3.5-flash-lite")) {
					t.Errorf("confined run with GEMINI_CLI_HOME %q, want the copy under its directory", got)
				}
			}
			if strings.Count(r.log, "gemini-home=") != 2 {
				t.Errorf("want both confined runs with the copied home:\n%s", r.log)
			}
			checkConfinedRuns(t, r.log)
		})
	}
}

// Protection (#684): the cleanup kills the throwaway user's processes until
// pgrep finds none, at most 5 passes, so a child forked during a kill does
// not outlive it; pkill or pgrep finding nothing (exit 1) is fine, an error
// (2 or 3) or a process surviving every pass fails the step, after the
// files are still removed.
func TestPresetsLiveConfinedKill(t *testing.T) {
	tests := []struct {
		name         string
		env          map[string]string
		code         int
		want         string
		pkill, pgrep int
	}{
		{"nothing left to kill", map[string]string{"FAKE_PKILL_EXIT": "1"}, 0, "creep doctor exited 3 (tools-on)", 1, 1},
		{"killed in one pass", nil, 0, "creep doctor exited 3 (tools-on)", 1, 1},
		{"child forked during the kill", map[string]string{"FAKE_PGREP_LIVE": "2"}, 0, "creep doctor exited 3 (tools-on)", 3, 3},
		{"survives every pass", map[string]string{"FAKE_PGREP_LIVE": "99"}, 1, "processes of creep-control survive 5 kills", 5, 5},
		{"pkill syntax error", map[string]string{"FAKE_PKILL_EXIT": "2"}, 1, "pkill -u creep-control exited 2", 1, 0},
		{"pkill fatal error", map[string]string{"FAKE_PKILL_EXIT": "3"}, 1, "pkill -u creep-control exited 3", 1, 0},
		{"pgrep syntax error", map[string]string{"FAKE_PGREP_EXIT": "2"}, 1, "pgrep -u creep-control exited 2", 1, 1},
		{"pgrep fatal error", map[string]string{"FAKE_PGREP_EXIT": "3"}, 1, "pgrep -u creep-control exited 3", 1, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := merge(map[string]string{"TEST_KEY": fakeKey, "FAKE_RESULT": "tools"}, "OTHER_SECRET", "s3cr3t-value")
			for k, v := range tt.env {
				env[k] = v
			}
			r := runPresetsScript(t, env, "confined-doctor", "tools-on", "TEST_KEY", "--sandbox")
			if r.code != tt.code || !strings.Contains(r.out, tt.want) {
				t.Fatalf("exit %d, want %d; output %q, want %q", r.code, tt.code, r.out, tt.want)
			}
			if tt.code != 0 && !strings.Contains(r.out, "cannot kill the processes of creep-control") {
				t.Errorf("a failed kill does not fail the step: %q", r.out)
			}
			if n := strings.Count(r.log, "sudo pkill -KILL -u creep-control"); n != tt.pkill {
				t.Errorf("pkill ran %d times, want %d:\n%s", n, tt.pkill, r.log)
			}
			if n := strings.Count(r.log, "sudo pgrep -u creep-control"); n != tt.pgrep {
				t.Errorf("pgrep ran %d times, want %d:\n%s", n, tt.pgrep, r.log)
			}
			// Every kill comes before the cleanup, which runs even when the
			// kill fails.
			rm := strings.Index(r.log, "sudo rm -rf -- /tmp/creep-control.")
			if rm < 0 || !strings.Contains(r.log[rm:], "sudo find /tmp /var/tmp /dev/shm") {
				t.Errorf("the cleanup did not run:\n%s", r.log)
			}
			if rm >= 0 && strings.Contains(r.log[rm:], "sudo pkill") {
				t.Errorf("a kill runs after the cleanup:\n%s", r.log)
			}
			checkConfinedRuns(t, r.log)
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
	for _, want := range []string{"sudo -u creep-control test -r ", "sudo -u creep-control --preserve-env=TEST_KEY,MODEL_CONFIG -- env HOME=/tmp/creep-control.", "sudo rm -rf -- /tmp/creep-control.",
		"sudo chown -R root:root /tmp/creep-control.", "/home /tmp/creep-control.",
		"sudo find /tmp /var/tmp /dev/shm -ignore_readdir_race -xdev -user creep-control -delete",
		"sudo pkill -KILL -u creep-control"} {
		if !strings.Contains(log, want) {
			t.Errorf("no sudo call %q:\n%s", want, log)
		}
	}
	// Auditor A6 on #672: no process of the user outlives the cleanup.
	if kill, rm := strings.Index(log, "sudo pkill -KILL -u creep-control"), strings.Index(log, "sudo rm -rf -- /tmp/creep-control."); kill > rm {
		t.Errorf("the user's processes are killed after the cleanup:\n%s", log)
	}
}

// checkConfinedRuns requires each confined creep run to have an empty home,
// TMPDIR and config directory under its own directory and no variable of the step but the key and
// MODEL_CONFIG, and the directory to be gone.
func checkConfinedRuns(t *testing.T, log string) {
	t.Helper()
	for _, line := range strings.Split(log, "\n") {
		// v0.10.0 release pentest P5: temp files go under its own
		// directory, removed with it.
		if tmp, ok := strings.CutPrefix(line, "tmpdir="); ok && (!strings.HasPrefix(tmp, "/tmp/creep-control.") || !strings.HasSuffix(tmp, "/tmp")) {
			t.Errorf("confined run with TMPDIR %q, want one under its own directory", tmp)
		}
		home, ok := strings.CutPrefix(line, "home=")
		if ok && !strings.HasPrefix(home, "/tmp/creep-control.") {
			t.Errorf("confined run with home %q", home)
		}
		if ok {
			if _, err := os.Stat(filepath.Dir(home)); err == nil {
				t.Errorf("the confined directory %s is still there", filepath.Dir(home))
			}
		}
		// The runner's XDG_CONFIG_HOME survives sudo; creep keeps its
		// state secret there, which the throwaway user cannot write (#660).
		// Each XDG base directory, unset or outside the confined home,
		// would let the CLI or creep reach the runner's (#667 T1).
		if xdg, ok := strings.CutPrefix(line, "xdg-outside="); ok {
			t.Errorf("confined run with %s outside its home", xdg)
		}
		config, ok := strings.CutPrefix(line, "config=")
		if ok && !strings.HasPrefix(config, "/tmp/creep-control.") {
			t.Errorf("confined run with config directory %q, want one under its own directory", config)
		}
		names, ok := strings.CutPrefix(line, "env=")
		if ok && (strings.Contains(names, "OTHER_SECRET") || strings.Contains(names, "GITHUB_PATH") || !strings.Contains(names, "TEST_KEY")) {
			t.Errorf("confined run environment %q, want only the key and MODEL_CONFIG of the step", names)
		}
	}
}

// fakeSudo logs its argv and acts like sudo on a GitHub runner: "-u USER
// test" answers whether USER can read the path (FAKE_OTHER_READS), "-u USER
// --preserve-env=LIST -- CMD" runs CMD with only LIST, PATH (sudo's
// secure_path), the fakes' FAKE_* variables and the runner user's
// XDG_CONFIG_HOME, which GitHub's runners keep through sudo (#660, run
// 49420540503), and anything else runs
// only when it is rm or chmod, so the confined directory goes away and its
// modes are real; find fails when FAKE_FIND_FAILS is set, pkill exits
// FAKE_PKILL_EXIT, and pgrep exits FAKE_PGREP_EXIT when set, else finds a
// process on its first FAKE_PGREP_LIVE calls and none after (#684).
const fakeSudo = `#!/usr/bin/env bash
echo "sudo $*" >>"$FAKE_LOG"
if [ "$1" != -u ]; then
  [ "$1" != find ] || [ -z "${FAKE_FIND_FAILS:-}" ] || exit 1
  [ "$1" != pkill ] || exit "${FAKE_PKILL_EXIT:-0}"
  if [ "$1" = pgrep ]; then
    [ -z "${FAKE_PGREP_EXIT:-}" ] || exit "$FAKE_PGREP_EXIT"
    [ "$(grep -c '^sudo pgrep ' "$FAKE_LOG")" -le "${FAKE_PGREP_LIVE:-0}" ] && exit 0
    exit 1
  fi
  [ "$1" != rm ] && [ "$1" != chmod ] || exec "$@"
  exit 0
fi
shift 2
if [ "$1" = test ]; then [ -n "${FAKE_OTHER_READS:-}" ]; exit; fi
keep=",${1#--preserve-env=},PATH,"
shift 2
for name in $(compgen -e); do
  case "$keep" in *",$name,"*) continue ;; esac
  case "$name" in FAKE_*) continue ;; esac
  unset "$name"
done
export XDG_CONFIG_HOME=/home/runner/.config
exec "$@"
`
