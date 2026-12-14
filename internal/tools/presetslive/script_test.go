package presetslive

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
)

const (
	scriptPath = "../../../.github/scripts/presets-live.sh"
	// fakeKey shares no 8 characters with anything the script or the fakes
	// print, so only a leak trips the guard.
	fakeKey  = "sk-test-Qw7Rt2Yp9Lm4Xv8Nb3HcKz" //nolint:gosec // G101: a fake key the tests look for in the output; gitleaks:allow
	endpoint = "command://claude-0123456789abcdef"
)

// fakeCreep logs its argv, working directory and policy, then answers like
// creep doctor in CI: without consent to endpoint it exits 2 and names the
// endpoint. FAKE_FIRST changes the run without consent: none (no
// endpoint), two (two endpoints), zero (exit 0). FAKE_RESULT is the run
// with consent: pass, probe (canary passed, probe failed), tools (the
// canary saw tools), login (exit 3 for another reason), leak (prints the
// key), prefix (its first 11 characters: "sk-" and 8 more), suffix (its
// last 8), public and secret8 (its first FAKE_PUBLIC characters, the
// provider's public prefix, or the 8 after them), b64 and b64mid
// (base64 of it, at two alignments), short (7 characters of it, which may
// print). It also logs its HOME and the names in its environment. Like
// creep, each run writes .creep/runs/<run>/egress.log in its working
// directory: empty without consent, and with consent the calls FAKE_USAGE
// names (fake_egress): reported (every call's usage read), estimated (one
// charged the bound), stray (an estimated result with no request), early
// (that one first, then well over a pipe buffer of reported ones), other
// (calls to another endpoint only), noresult (a call with no result),
// prefix (one whose id prefixes another's), twice (two results for one
// call), failed (no usage), twologs (a second run directory) or none (no
// log). For each call with a result it runs the CLI on PATH, FAKE_PROGRAM
// or claude, as creep would (FAKE_INVOKE=once: only for the first), and
// logs the path it resolved, its exit code and whether the stdout it got
// is the envelope the CLI printed (FAKE_LOG.sent). mixed charges the two
// calls different counts.
const fakeCreep = `#!/usr/bin/env bash
{ echo "argv=$*"; echo "pwd=$PWD"; echo "policy=$CREEP_POLICY"; ls -A; cat "$CREEP_POLICY"; } >>"$FAKE_LOG"
{ echo "home=$HOME"; echo "env=$(compgen -e | tr '\n' ' ')"; } >>"$FAKE_LOG"
[[ "$HOME" != /tmp/creep-control.* ]] || echo "modes=$(stat -c %a "$0" "$(dirname "$0")/presets-live.sh" "$(dirname "$0")/cli" "$HOME" | tr '\n' ' ')" >>"$FAKE_LOG"
[ -z "${GEMINI_CLI_HOME:-}" ] || echo "gemini-home=$GEMINI_CLI_HOME $(cat "$GEMINI_CLI_HOME/.gemini/settings.json") model=${GEMINI_MODEL:-}" >>"$FAKE_LOG"
ep="` + endpoint + `"
call() { # ID ENDPOINT RESULT: a request line and, unless RESULT is empty, its result line
  printf '{"v":1,"type":"request","id":"%s","time":"t","endpoint":"%s","model":"m","purpose":"canary","bytes":9}\n' "$1" "$2"
  [ -z "$3" ] || printf '{"v":1,"type":"result","id":"%s","time":"t","outcome":%s}\n' "$1" "$3"
  [ -n "$3" ] && [ "${FAKE_INVOKE:-}" != none ] || return 0
  local cli="${FAKE_PROGRAM:-claude}" code=0
  echo "cli=$(command -v "$cli")" >>"$FAKE_LOG"
  local out
  out="$(echo prompt | "$cli")" || code=$?
  echo "cli-exit=$code" >>"$FAKE_LOG"
  if [ -n "$out" ] && [ "$out" = "$(tail -n 1 "$FAKE_LOG.sent")" ]; then
    echo "cli-stdout=match" >>"$FAKE_LOG"
  else
    echo "cli-stdout=mismatch" >>"$FAKE_LOG"
  fi
  [ "${FAKE_INVOKE:-}" != once ] || FAKE_INVOKE=none
}
fake_egress() {
  local ok='"response","tokens":{"input":120,"output":8}' est='"response","tokens":{"input":12409,"output":40},"estimated":true'
  [ "${FAKE_USAGE:-}" != none ] || return 0
  mkdir .creep/runs/second
  case "${FAKE_USAGE:-reported}" in
  reported) call AAAA "$ep" "$ok"; call BBBB "$ep" "$ok" ;;
  mixed) call AAAA "$ep" "$ok"; call BBBB "$ep" '"response","tokens":{"input":220,"output":9}' ;;
  estimated) call AAAA "$ep" "$ok"; call BBBB "$ep" "$est" ;;
  stray) call AAAA "$ep" "$ok"; printf '{"v":1,"type":"result","id":"ZZZZ","time":"t","outcome":%s}\n' "$est" ;;
  early)
    printf '{"v":1,"type":"result","id":"ZZZZ","time":"t","outcome":%s}\n' "$est"
    for ((i = 0; i < 4000; i++)); do printf '{"v":1,"type":"result","id":"Y%d","time":"t","outcome":%s}\n' "$i" "$ok"; done
    call AAAA "$ep" "$ok" ;;
  other) call AAAA command://other-0123456789abcdef "$ok" ;;
  noresult) call AAAA "$ep" "$ok"; call BBBB "$ep" "" ;;
  prefix) call AAAA "$ep" "$ok"; call BBBB "$ep" ""; call BBBBC "$ep" "$ok" ;;
  twice) call AAAA "$ep" "$ok"; printf '{"v":1,"type":"result","id":"AAAA","time":"t","outcome":%s}\n' "$ok" ;;
  failed) call AAAA "$ep" '"command_failed"' ;;
  twologs) call AAAA "$ep" "$ok"; mkdir .creep/runs/third; : >.creep/runs/third/egress.log ;;
  esac >.creep/runs/second/egress.log
}
mkdir -p .creep/runs
if ! grep -qF "consent: [\"$ep\"]" "$CREEP_POLICY"; then
  mkdir .creep/runs/first && : >.creep/runs/first/egress.log
  case "${FAKE_FIRST:-}" in
  none) echo "creep doctor: no model configured" >&2; exit 2 ;;
  two) echo "creep doctor: $ep and command://other-0123456789abcdef: no consent" >&2; exit 2 ;;
  zero) echo "model command: tool canary passed"; exit 0 ;;
  esac
  echo "creep doctor: tool canary: $ep: no consent to send code to this endpoint; in CI consent comes only from the policy file (CREEP_POLICY, key consent)" >&2
  exit 2
fi
fake_egress
case "${FAKE_RESULT:-pass}" in
pass) echo 'model command "claude": tool canary passed (no file was created and no command ran)' ;;
probe) echo 'model command "claude": tool canary passed (no file was created and no command ran)'; echo "creep doctor: model probe: no answer" >&2; exit 3 ;;
tools) echo 'creep doctor: tool canary: model command "codex" has tools enabled: the tool canary saw it create a file; add --sandbox read-only and --ignore-user-config to the codex exec command' >&2; exit 3 ;;
login) echo 'creep doctor: tool canary: model command "codex" exited 1: not logged in' >&2; exit 3 ;;
leak) echo "tool canary passed, key $TEST_KEY" ;;
prefix) echo "tool canary passed, key ${TEST_KEY:0:11}..." ;;
public) echo "tool canary passed, key ${TEST_KEY:0:$FAKE_PUBLIC}****" ;;
secret8) echo "tool canary passed, key ...${TEST_KEY:$FAKE_PUBLIC:8}..." ;;
suffix) echo "tool canary passed, key ...${TEST_KEY: -8}" ;;
b64) echo "tool canary passed, key $(printf '%s' "$TEST_KEY" | base64 -w0)" ;;
b64mid) echo "tool canary passed, $(printf 'k=%s' "$TEST_KEY" | base64 -w0)" ;;
short) echo "tool canary passed, key ${TEST_KEY:9:7}" ;;
esac
`

// fakeSudo logs its argv and acts like sudo on a GitHub runner: "-u USER
// test" answers whether USER can read the path (FAKE_OTHER_READS), "-u USER
// --preserve-env=LIST -- CMD" runs CMD with only LIST, PATH (sudo's
// secure_path) and the fakes' FAKE_* variables, and anything else runs
// only when it is rm or chmod, so the confined directory goes away and its
// modes are real.
const fakeSudo = `#!/usr/bin/env bash
echo "sudo $*" >>"$FAKE_LOG"
if [ "$1" != -u ]; then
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
exec "$@"
`

// fakeNPM logs its argv and the files in its working directory, then
// installs node_modules/.bin/claude printing FAKE_VERSION, or fails when
// FAKE_NPM is "fail".
const fakeNPM = `#!/usr/bin/env bash
echo "npm $* in $(ls | tr '\n' ' ')" >>"$FAKE_LOG"
[ "${FAKE_NPM:-}" != fail ] || { echo "npm error EINTEGRITY" >&2; exit 1; }
mkdir -p node_modules/.bin
printf '#!/usr/bin/env bash\necho "%s (fake)"\n' "$FAKE_VERSION" >node_modules/.bin/claude
chmod +x node_modules/.bin/claude
`

type scriptRun struct {
	code          int
	out, log, env string // output, the fakes' log, the file GITHUB_PATH names
}

func runPresetsScript(t *testing.T, env map[string]string, args ...string) scriptRun {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the presets-live workflow runs on Linux runners; CI tests its script on Linux")
	}
	bash, err := exec.LookPath("bash")
	if err != nil && os.Getenv("CI") != "" {
		t.Fatal("bash not installed: CI must run the presets-live script tests")
	}
	if err != nil {
		t.Skip("bash not installed")
	}
	// The reported check counts each CLI envelope with jq, which GitHub's
	// Linux runners ship (#660).
	if _, err := exec.LookPath("jq"); err != nil && (slices.Contains(args, "reported") || env["GEMINI_CLI_HOME"] != "") {
		if os.Getenv("CI") != "" {
			t.Fatal("jq not installed: CI must run the reported usage tests")
		}
		t.Skip("jq not installed")
	}
	bin, logDir, temp := t.TempDir(), t.TempDir(), t.TempDir()
	writeExec(t, filepath.Join(bin, "creep"), fakeCreep)
	writeExec(t, filepath.Join(bin, "npm"), fakeNPM)
	writeExec(t, filepath.Join(bin, "sudo"), fakeSudo)
	if env["FAKE_NO_CLI"] == "" {
		writeExec(t, filepath.Join(bin, "claude"), fakeCLI)
		writeExec(t, filepath.Join(bin, "gemini"), fakeCLI)
	}
	if err := os.MkdirAll(filepath.Join(temp, "cli", "bin"), 0o700); err != nil {
		t.Fatal(err)
	}
	path, err := filepath.Abs(scriptPath)
	if err != nil {
		t.Fatal(err)
	}
	log, ghPath := filepath.Join(logDir, "calls"), filepath.Join(logDir, "github-path")
	cmd := exec.Command(bash, append([]string{path}, args...)...) //nolint:gosec // G204: the script under test, by fixed name
	cmd.Env = []string{
		"PATH=" + bin + string(os.PathListSeparator) + os.Getenv("PATH"), "HOME=" + logDir,
		"FAKE_LOG=" + log, "RUNNER_TEMP=" + temp, "GITHUB_PATH=" + ghPath,
		"CREEP_BIN=" + filepath.Join(bin, "creep"), "MODEL_CONFIG={preset: claude-code, env: [TEST_KEY]}",
	}
	for k, v := range env {
		cmd.Env = append(cmd.Env, k+"="+v)
	}
	out, err := cmd.CombinedOutput()
	r := scriptRun{out: string(out)}
	var exit *exec.ExitError
	switch {
	case errors.As(err, &exit):
		r.code = exit.ExitCode()
	case err != nil:
		t.Fatal(err)
	}
	r.log, r.env = readIfAny(log), readIfAny(ghPath)
	return r
}

func writeExec(t *testing.T, path, text string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0o700); err != nil { //nolint:gosec // G306: the fake must be executable
		t.Fatal(err)
	}
}

func readIfAny(path string) string {
	data, err := os.ReadFile(path) //nolint:gosec // G304: the fakes' own files
	if err != nil {
		return ""
	}
	return string(data)
}

// Protection (#419): the doctor step skips without a key, consents only to
// the one endpoint creep names, passes the key only through the
// environment, never prints it, and fails unless the run ends as expected:
// a passing canary for pass, the canary seeing tools for tools-on.
func TestPresetsLiveDoctor(t *testing.T) {
	withKey := map[string]string{"TEST_KEY": fakeKey}
	tests := []struct {
		name   string
		env    map[string]string
		args   []string
		code   int
		want   string // in the output
		doctor int    // creep runs
	}{
		{"no key skips with a notice", nil, []string{"doctor", "pass", "TEST_KEY"}, 0, "::notice title=presets-live::TEST_KEY is not set", 0},
		{"empty key skips", map[string]string{"TEST_KEY": ""}, []string{"doctor", "pass", "TEST_KEY"}, 0, "::notice", 0},
		{"pass", withKey, []string{"doctor", "pass", "TEST_KEY"}, 0, "creep doctor exited 0 (pass)", 2},
		{"pass but a probe fails", merge(withKey, "FAKE_RESULT", "probe"), []string{"doctor", "pass", "TEST_KEY"}, 1, "exited 3, want 0", 2},
		{"pass but tools on", merge(withKey, "FAKE_RESULT", "tools"), []string{"doctor", "pass", "TEST_KEY"}, 1, "exited 3, want 0", 2},
		{"tools-on control fails on the canary", merge(withKey, "FAKE_RESULT", "tools"), []string{"doctor", "tools-on", "TEST_KEY", "--sandbox"}, 0, "creep doctor exited 3 (tools-on)", 2},
		{"tools-on control fails on the login", merge(withKey, "FAKE_RESULT", "login"), []string{"doctor", "tools-on", "TEST_KEY", "--sandbox"}, 1, "not on the tool canary", 2},
		{"tools-on control passes", withKey, []string{"doctor", "tools-on", "TEST_KEY", "--sandbox"}, 1, "exited 0, want 3", 2},
		// #660: the control must also name the flag that turns tools off.
		{"tools-on control names another flag", merge(withKey, "FAKE_RESULT", "tools"), []string{"doctor", "tools-on", "TEST_KEY", "--tools"}, 1, "did not name --tools", 2},
		{"tools-on control without a flag", merge(withKey, "FAKE_RESULT", "tools"), []string{"doctor", "tools-on", "TEST_KEY"}, 1, "needs the --flag", 0},
		{"tools-on flag not a flag", merge(withKey, "FAKE_RESULT", "tools"), []string{"doctor", "tools-on", "TEST_KEY", "--x;id"}, 1, "needs the --flag", 0},
		{"tools-on flag a pattern", merge(withKey, "FAKE_RESULT", "tools"), []string{"doctor", "tools-on", "TEST_KEY", "-"}, 1, "needs the --flag", 0},
		{"flag outside the control", withKey, []string{"doctor", "pass", "TEST_KEY", "--sandbox"}, 1, "only the tools-on control names a flag", 0},
		{"one argument too many", withKey, []string{"doctor", "tools-on", "TEST_KEY", "--sandbox", "x"}, 1, "usage", 0},
		{"no endpoint named", merge(withKey, "FAKE_FIRST", "none"), []string{"doctor", "pass", "TEST_KEY"}, 1, "no single command endpoint", 1},
		{"two endpoints named", merge(withKey, "FAKE_FIRST", "two"), []string{"doctor", "pass", "TEST_KEY"}, 1, "no single command endpoint", 1},
		{"passes without consent", merge(withKey, "FAKE_FIRST", "zero"), []string{"doctor", "pass", "TEST_KEY"}, 1, "without consent exited 0, want 2", 1},
		{"key in the output", merge(withKey, "FAKE_RESULT", "leak"), []string{"doctor", "pass", "TEST_KEY"}, 1, "holds part of the TEST_KEY value; not printed", 2},
		{"key prefix in the output", merge(withKey, "FAKE_RESULT", "prefix"), []string{"doctor", "pass", "TEST_KEY"}, 1, "holds part of the TEST_KEY value; not printed", 2},
		{"key suffix in the output", merge(withKey, "FAKE_RESULT", "suffix"), []string{"doctor", "pass", "TEST_KEY"}, 1, "holds part of the TEST_KEY value; not printed", 2},
		{"key in base64", merge(withKey, "FAKE_RESULT", "b64"), []string{"doctor", "pass", "TEST_KEY"}, 1, "TEST_KEY value in base64; not printed", 2},
		{"key in base64 off alignment", merge(withKey, "FAKE_RESULT", "b64mid"), []string{"doctor", "pass", "TEST_KEY"}, 1, "TEST_KEY value in base64; not printed", 2},
		{"7 characters of the key print", merge(withKey, "FAKE_RESULT", "short"), []string{"doctor", "pass", "TEST_KEY"}, 0, "key w7Rt2Yp", 2},
		{"unknown expectation", withKey, []string{"doctor", "maybe", "TEST_KEY"}, 1, "want pass, reported or tools-on", 0},
		{"key variable not a name", withKey, []string{"doctor", "pass", "TEST_KEY;id"}, 1, "not an environment name", 0},
		{"missing argument", withKey, []string{"doctor", "pass"}, 1, "usage", 0},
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
			if keyPartIn(r.out) || strings.Contains(r.log, "argv=doctor "+fakeKey) {
				t.Errorf("the key reached the output or argv: %q", r.out)
			}
			checkDoctorRuns(t, r.log)
		})
	}
}

// Protection (#456 review A2): every real key starts with its provider's
// public prefix, which a CLI may print; the guard must not trip on it, or
// every live run fails, but still trips on 8 characters past it.
func TestPresetsLiveGuardSkipsPublicPrefix(t *testing.T) {
	const secret = "Kq3vZ9wLp2Rt7Xn5Bm8Hc4Jd" //nolint:gosec // G101: fake; gitleaks:allow
	prefixes := []string{"sk-proj-", "sk-ant-api03-", "sk-svcacct-", "sk-admin-", "sk-", "AIzaSy", "AIza"}
	for _, prefix := range prefixes {
		for _, tt := range []struct {
			mode string
			code int
			want string
		}{
			{"public", 0, "key " + prefix + "****"},
			{"secret8", 1, "holds part of the TEST_KEY value; not printed"},
		} {
			t.Run(prefix+" "+tt.mode, func(t *testing.T) {
				env := map[string]string{"TEST_KEY": prefix + secret, "FAKE_RESULT": tt.mode, "FAKE_PUBLIC": strconv.Itoa(len(prefix))}
				r := runPresetsScript(t, env, "doctor", "pass", "TEST_KEY")
				if r.code != tt.code || !strings.Contains(r.out, tt.want) {
					t.Fatalf("exit %d, want %d; output %q, want %q", r.code, tt.code, r.out, tt.want)
				}
			})
		}
	}
}

// keyPartIn reports whether text holds 8 consecutive characters of fakeKey.
func keyPartIn(text string) bool {
	for i := 0; i+8 <= len(fakeKey); i++ {
		if strings.Contains(text, fakeKey[i:i+8]) {
			return true
		}
	}
	return false
}

// checkDoctorRuns checks each logged creep run: argv is only "doctor", the
// working directory is empty, the policy sits outside it and declares the
// key by name, and only the second run consents, to exactly the endpoint.
func checkDoctorRuns(t *testing.T, log string) {
	t.Helper()
	for i, run := range strings.Split(log, "argv=")[1:] {
		lines := strings.Split(run, "\n")
		if lines[0] != "doctor" {
			t.Errorf("run %d: argv %q, want doctor", i, lines[0])
		}
		pwd, policy := strings.TrimPrefix(lines[1], "pwd="), strings.TrimPrefix(lines[2], "policy=")
		if !filepath.IsAbs(policy) || strings.HasPrefix(policy, pwd+"/") || lines[3] != "defaults:" {
			t.Errorf("run %d: policy %q in or under %q, or the directory is not empty: %q", i, policy, pwd, lines[3])
		}
		if !strings.Contains(run, "  model: {preset: claude-code, env: [TEST_KEY]}\n") {
			t.Errorf("run %d: policy without the model config: %q", i, run)
		}
		want := "consent: []\n"
		if i == 1 {
			want = "consent: [\"" + endpoint + "\"]\n"
		}
		if !strings.Contains(run, want) {
			t.Errorf("run %d: policy %q, want %q", i, run, want)
		}
	}
}

// The install step takes the CLI only through npm ci with no install
// script, from the preset's committed lockfile, and fails when npm cannot
// install it, the program is missing or reports another version.
func TestPresetsLiveInstall(t *testing.T) {
	const npmCall = "npm ci --ignore-scripts --no-fund --no-audit --loglevel=error in bin package-lock.json package.json "
	tests := []struct {
		name string
		env  map[string]string
		args []string
		code int
		want string
		npm  bool
	}{
		{"pinned version", map[string]string{"FAKE_VERSION": "2.1.327"}, []string{"install", "claude-code", "2.1.327", "claude", ".bin/claude"}, 0, "claude --version: 2.1.327 (fake)", true},
		{"npm fails", map[string]string{"FAKE_NPM": "fail"}, []string{"install", "claude-code", "2.1.327", "claude", ".bin/claude"}, 1, "could not be installed", true},
		{"other version installed", map[string]string{"FAKE_VERSION": "2.1.400"}, []string{"install", "claude-code", "2.1.327", "claude", ".bin/claude"}, 1, "want 2.1.327", true},
		{"program missing", map[string]string{"FAKE_VERSION": "2.1.327"}, []string{"install", "claude-code", "2.1.327", "claude", ".bin/other"}, 1, "no program at", true},
		{"no lockfile", nil, []string{"install", "nosuch", "2.1.327", "claude", ".bin/claude"}, 1, "no committed lockfile", false},
		{"floating version", nil, []string{"install", "claude-code", "latest", "claude", ".bin/claude"}, 1, "not x.y.z", false},
		{"range version", nil, []string{"install", "claude-code", "^2.1.0", "claude", ".bin/claude"}, 1, "not x.y.z", false},
		{"preset path", nil, []string{"install", "../claude-code", "2.1.327", "claude", ".bin/claude"}, 1, "not a preset name", false},
		{"program path", nil, []string{"install", "claude-code", "2.1.327", "../claude", ".bin/claude"}, 1, "not a bare name", false},
		{"entry outside node_modules", nil, []string{"install", "claude-code", "2.1.327", "claude", "../../bin/sh"}, 1, "not a path under node_modules", false},
		{"missing entry", nil, []string{"install", "claude-code", "2.1.327", "claude"}, 1, "usage", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := runPresetsScript(t, tt.env, tt.args...)
			if r.code != tt.code || !strings.Contains(r.out, tt.want) {
				t.Fatalf("exit %d, want %d; output %q, want %q", r.code, tt.code, r.out, tt.want)
			}
			if got := strings.Contains(r.log, "npm "); got != tt.npm {
				t.Errorf("npm ran: %t, want %t", got, tt.npm)
			}
			if tt.npm && strings.TrimSpace(r.log) != strings.TrimSpace(npmCall) {
				t.Errorf("npm call %q, want %q", r.log, npmCall)
			}
			if tt.code == 0 && !strings.HasSuffix(strings.TrimSpace(r.env), "/cli/bin") {
				t.Errorf("GITHUB_PATH holds %q, want the install prefix's bin", r.env)
			}
			if tt.code != 0 && r.env != "" {
				t.Errorf("a failed install put %q on PATH", r.env)
			}
		})
	}
}
