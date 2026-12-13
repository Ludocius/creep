package ciscripts

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const driftScript = "../../../.github/scripts/settings-drift.sh"

// fakeDriftGH answers the drift script's reads as an admin of a repository
// whose settings match their files. An environment listed in FAKE_NULL has
// a null deployment branch policy, so its policies list answers 404 as
// GitHub does (#499); FAKE_ENV_FAIL fails that environment's read and
// FAKE_POLICY_FAIL that environment's policies read. Every call is logged.
const fakeDriftGH = `#!/usr/bin/env bash
echo "$*" >>"$GH_LOG"
has() { case " $2 " in *" $1 "*) return 0 ;; esac; return 1; }
notfound() { echo "gh: Not Found (HTTP 404)" >&2; exit 1; }
args="$*"
case "$args" in
"api repos/o/r --jq .permissions.admin") echo true ;;
"api --paginate repos/o/r/rulesets --jq "*) echo "1 main" ;;
"api repos/o/r/actions/permissions --jq .allowed_actions") echo selected ;;
"api repos/o/r/environments/"*"/deployment-branch-policies --jq "*|"api --paginate repos/o/r/environments/"*"/deployment-branch-policies --jq "*)
  env="${args#*environments/}"; env="${env%%/*}"
  if has "$env" "${FAKE_NULL:-}" || has "$env" "${FAKE_POLICY_FAIL:-}"; then notfound; fi
  case "$args" in *length*) echo 1 ;; esac ;;
"api repos/o/r/environments/"*)
  env="${args#*environments/}"; env="${env%% *}"
  if has "$env" "${FAKE_ENV_FAIL:-}"; then notfound; fi
  case "$args" in
  *"custom_branch_policies == true"*) if has "$env" "${FAKE_NULL:-}"; then echo false; else echo true; fi ;;
  *) echo '{}' ;;
  esac ;;
"api repos/o/r/"*) echo '{}' ;;
*) echo "unexpected call: $*" >&2; exit 2 ;;
esac
`

// fakeGo stands in for go env and go build: the built settingsdrift tool
// finds no drift, so only the script's own reports count.
const fakeGo = `#!/usr/bin/env bash
case "$1" in
env) echo "" ;;
build) printf '#!/usr/bin/env bash\nexit 0\n' >"$3"; chmod +x "$3" ;;
*) exit 2 ;;
esac
`

// TestSettingsDriftFreshEnvironment (#499): an environment whose live
// deployment branch policy is null is drift (exit 1) that make rulesets then
// applies, and its policies list, which GitHub answers with 404, is never
// read; any other failed read still exits 2, so the check never passes on one.
func TestSettingsDriftFreshEnvironment(t *testing.T) {
	tests := []struct {
		name      string
		env       map[string]string
		code      int
		want      []string
		notCalled string
	}{
		{"all configured", nil, 0, []string{"no drift"}, ""},
		{"github-pages null", map[string]string{"FAKE_NULL": "github-pages"}, 1,
			[]string{"drift environment github-pages: no custom deployment branch policies"}, "environments/github-pages/deployment-branch-policies"},
		{"every main-only environment null", map[string]string{"FAKE_NULL": "bench-cloud presets-live github-pages"}, 1,
			[]string{"drift environment bench-cloud:", "drift environment presets-live:", "drift environment github-pages:"}, "/deployment-branch-policies --jq .branch_policies[] | select(.name != \"main\""},
		{"policies read fails", map[string]string{"FAKE_POLICY_FAIL": "presets-live"}, 2, []string{"cannot read presets-live deployment policies"}, ""},
		{"environment read fails", map[string]string{"FAKE_ENV_FAIL": "bench-cloud"}, 2, []string{"cannot read environments/bench-cloud"}, ""},
		{"release policies read fails", map[string]string{"FAKE_POLICY_FAIL": "release"}, 2, []string{"cannot read release deployment policies"}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := t.TempDir()
			if err := os.MkdirAll(filepath.Join(repo, ".github", "rulesets"), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(repo, ".github", "rulesets", "main.json"), []byte("{}\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			log := filepath.Join(t.TempDir(), "gh-calls")
			env := map[string]string{"GH_LOG": log}
			for k, v := range tt.env {
				env[k] = v
			}
			bin := fakes(t, map[string]string{"gh": fakeDriftGH, "go": fakeGo})
			r := runBash(t, driftScript, repo, bin, env, "o/r")
			if r.code != tt.code {
				t.Fatalf("exit %d, want %d\n%s", r.code, tt.code, r.out)
			}
			for _, w := range tt.want {
				if !strings.Contains(r.out, w) {
					t.Errorf("output misses %q:\n%s", w, r.out)
				}
			}
			if strings.Contains(r.out, "unexpected call") {
				t.Errorf("unexpected gh call:\n%s", r.out)
			}
			calls := readIfExists(t, log)
			if tt.notCalled != "" && strings.Contains(calls, tt.notCalled) {
				t.Errorf("read %q, which GitHub answers 404 for a null policy:\n%s", tt.notCalled, calls)
			}
		})
	}
}
