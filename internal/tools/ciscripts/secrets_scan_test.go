package ciscripts

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const scanScript = "../../../.github/scripts/secrets-scan.sh"

// leakMarker stands for a secret; it is added only in a merge's
// resolution, which plain git log -p never shows.
const leakMarker = "FAKE-LEAK-ONLY-IN-MERGE"

// fakeGitleaks records its arguments and the commits its --log-opts name, as
// git log lists them. Like gitleaks it splits --log-opts on spaces and reads
// git log -p -U0 with them, and exits 1 when that patch holds $FAKE_LEAK;
// otherwise it exits with $FAKE_CODE.
const fakeGitleaks = `#!/usr/bin/env bash
printf '%s\n' "$@" >"$FAKE_DIR/args"
opts=
for a in "$@"; do
  case "$a" in
    --log-opts=*) opts=${a#--log-opts=} ;;
  esac
done
if [ -n "$opts" ]; then
  # shellcheck disable=SC2086 # split like gitleaks does
  # --no-patch last: --remerge-diff implies a patch.
  git log --format=%H $opts --no-patch >"$FAKE_DIR/scanned" || exit 3
  # shellcheck disable=SC2086
  if [ -n "${FAKE_LEAK:-}" ] && git log -p -U0 $opts | grep -qF -- "$FAKE_LEAK"; then exit 1; fi
fi
exit "${FAKE_CODE:-0}"
`

// history is a repository where main has base and then main2; other (a
// branch with a flagged commit) and pr both start at base; fetched is a
// commit only a remote-tracking ref names, like a branch the CI checkout
// fetched but never checked out; main then merges side in merge, whose
// resolution alone adds leakMarker; update is a pull request branch (from
// base, with its own commit upd) that merges that main, as GitHub's Update
// branch does, so its merge brings main's leakMarker in but adds nothing.
type history struct {
	dir                                          string
	base, main2, other, pr, fetched, side, merge string
	upd, update                                  string
}

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "commit.gpgsign=false", "-c", "user.name=t", "-c", "user.email=t@example.invalid"}, args...)...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func commitFile(t *testing.T, dir, name string) string {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(name+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	git(t, dir, "add", name)
	git(t, dir, "commit", "-q", "-m", name)
	return git(t, dir, "rev-parse", "HEAD")
}

func newHistory(t *testing.T) history {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	h := history{dir: t.TempDir()}
	git(t, h.dir, "init", "-q", "-b", "main")
	h.base = commitFile(t, h.dir, "base")
	git(t, h.dir, "checkout", "-q", "-b", "other")
	h.other = commitFile(t, h.dir, "other-fake-key")
	git(t, h.dir, "checkout", "-q", "-b", "pr", h.base)
	h.pr = commitFile(t, h.dir, "pr")
	git(t, h.dir, "checkout", "-q", "-b", "fetched", h.base)
	h.fetched = commitFile(t, h.dir, "fetched")
	git(t, h.dir, "update-ref", "refs/remotes/origin/fetched", h.fetched)
	git(t, h.dir, "checkout", "-q", "main")
	git(t, h.dir, "branch", "-q", "-D", "fetched")
	h.main2 = commitFile(t, h.dir, "main2")
	h.side, h.merge = evilMerge(t, h.dir)
	h.upd, h.update = updateBranch(t, h)
	return h
}

// updateBranch makes a pull request branch that merges main cleanly. It
// checks that -m would show main's leakMarker in the branch's merge and
// --remerge-diff does not, so the update case proves the script uses
// remerge semantics.
func updateBranch(t *testing.T, h history) (upd, update string) {
	t.Helper()
	git(t, h.dir, "checkout", "-q", "-b", "update", h.base)
	upd = commitFile(t, h.dir, "upd")
	git(t, h.dir, "merge", "-q", "--no-ff", "-m", "update branch", "main")
	update = git(t, h.dir, "rev-parse", "HEAD")
	git(t, h.dir, "checkout", "-q", "main")
	rng := h.merge + ".." + update
	if !strings.Contains(git(t, h.dir, "log", "-p", "-U0", "-m", rng), leakMarker) {
		t.Fatal("-m does not show main's leakMarker in the update merge; the update case proves nothing")
	}
	if strings.Contains(git(t, h.dir, "log", "-p", "-U0", "--remerge-diff", rng), leakMarker) {
		t.Fatal("--remerge-diff shows main's leakMarker in the update merge")
	}
	return upd, update
}

// evilMerge merges a side branch into main and adds leakMarker in the merge
// commit alone, as a conflict resolution would; it checks that plain
// git log -p misses it, so the merge cases prove the script diffs merges.
func evilMerge(t *testing.T, dir string) (side, merge string) {
	t.Helper()
	git(t, dir, "checkout", "-q", "-b", "side")
	side = commitFile(t, dir, "side")
	git(t, dir, "checkout", "-q", "main")
	git(t, dir, "merge", "-q", "--no-ff", "--no-commit", "side")
	if err := os.WriteFile(filepath.Join(dir, "resolved"), []byte(leakMarker+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	git(t, dir, "add", "resolved")
	git(t, dir, "commit", "-q", "-m", "merge side")
	merge = git(t, dir, "rev-parse", "HEAD")
	git(t, dir, "branch", "-q", "-D", "side")
	if strings.Contains(git(t, dir, "log", "-p", "-U0", "--all"), leakMarker) {
		t.Fatal("plain git log -p shows the merge resolution; the merge cases prove nothing")
	}
	return side, merge
}

// Protection (#513): the required secrets check scans a pull request's own
// commits only, so a flagged commit on another fetched branch never fails
// it, while a secret the pull request adds still does; a push scans main's
// history; the weekly run (schedule or dispatch, #524) scans every ref,
// remote-tracking ones included, and fails on a finding; every mode sees a
// secret added only in a merge's resolution, while a pull request that
// merges main never reports main's secret as its own (--remerge-diff, never
// -m, which is #513 again); any SHA that is
// empty, malformed, option-like or not in the clone, and any other event,
// fails with 2 before gitleaks runs, so the check never passes on an empty,
// invalid or attacker-chosen SHA.
func TestSecretsScanRange(t *testing.T) {
	h := newHistory(t)
	gitleaks := filepath.Join(fakes(t, map[string]string{"gitleaks": fakeGitleaks}), "gitleaks")
	unknown := strings.Repeat("ab", 20)
	onMain := []string{h.base, h.main2, h.side, h.merge}
	all := append([]string{h.other, h.pr, h.fetched, h.upd, h.update}, onMain...)
	leak := map[string]string{"FAKE_LEAK": leakMarker}
	tests := []struct {
		name      string
		env       map[string]string
		code      int
		scanned   []string // commits gitleaks must scan, exactly
		wantError string
	}{
		{"pr scans only its commits", map[string]string{"EVENT_NAME": "pull_request", "BASE_SHA": h.main2, "HEAD_SHA": h.pr}, 0, []string{h.pr}, ""},
		{"pr on an older base", map[string]string{"EVENT_NAME": "pull_request", "BASE_SHA": h.base, "HEAD_SHA": h.pr}, 0, []string{h.pr}, ""},
		{"secret in the pr fails", map[string]string{"EVENT_NAME": "pull_request", "BASE_SHA": h.main2, "HEAD_SHA": h.pr, "FAKE_CODE": "1"}, 1, []string{h.pr}, ""},
		{"push scans main history", map[string]string{"EVENT_NAME": "push"}, 0, onMain, ""},
		{"secret on main fails the push", map[string]string{"EVENT_NAME": "push", "FAKE_CODE": "1"}, 1, onMain, ""},
		{"schedule scans every ref", map[string]string{"EVENT_NAME": "schedule"}, 0, all, ""},
		{"dispatch scans every ref", map[string]string{"EVENT_NAME": "workflow_dispatch"}, 0, all, ""},
		{"secret on any branch fails the weekly run", map[string]string{"EVENT_NAME": "schedule", "FAKE_CODE": "1"}, 1, all, ""},
		{"weekly ignores pull request shas", map[string]string{"EVENT_NAME": "schedule", "BASE_SHA": "--bad", "HEAD_SHA": h.pr}, 0, all, ""},
		{"merge resolution fails the pr", with(leak, "EVENT_NAME", "pull_request", "BASE_SHA", h.main2, "HEAD_SHA", h.merge), 1, []string{h.side, h.merge}, ""},
		{"merge resolution fails the push", with(leak, "EVENT_NAME", "push"), 1, onMain, ""},
		{"merge resolution fails the weekly run", with(leak, "EVENT_NAME", "schedule"), 1, all, ""},
		{"pr merging main with a secret passes", with(leak, "EVENT_NAME", "pull_request", "BASE_SHA", h.merge, "HEAD_SHA", h.update), 0, []string{h.upd, h.update}, ""},
		{"pr without the merge passes", with(leak, "EVENT_NAME", "pull_request", "BASE_SHA", h.main2, "HEAD_SHA", h.pr), 0, []string{h.pr}, ""},
		{"empty base", map[string]string{"EVENT_NAME": "pull_request", "HEAD_SHA": h.pr}, 2, nil, "BASE_SHA is not a full commit SHA"},
		{"empty head", map[string]string{"EVENT_NAME": "pull_request", "BASE_SHA": h.main2, "HEAD_SHA": ""}, 2, nil, "HEAD_SHA is not a full commit SHA"},
		{"short sha", map[string]string{"EVENT_NAME": "pull_request", "BASE_SHA": h.main2[:12], "HEAD_SHA": h.pr}, 2, nil, "BASE_SHA is not a full commit SHA"},
		{"option as sha", map[string]string{"EVENT_NAME": "pull_request", "BASE_SHA": "--all", "HEAD_SHA": h.pr}, 2, nil, "BASE_SHA is not a full commit SHA"},
		{"sha with a second line", map[string]string{"EVENT_NAME": "pull_request", "BASE_SHA": h.main2 + "\n--all", "HEAD_SHA": h.pr}, 2, nil, "BASE_SHA is not a full commit SHA"},
		{"uppercase sha", map[string]string{"EVENT_NAME": "pull_request", "BASE_SHA": strings.ToUpper(h.main2), "HEAD_SHA": h.pr}, 2, nil, "BASE_SHA is not a full commit SHA"},
		{"sha not in the clone", map[string]string{"EVENT_NAME": "pull_request", "BASE_SHA": h.main2, "HEAD_SHA": unknown}, 2, nil, "HEAD_SHA is not a commit in this clone"},
		{"no event", map[string]string{}, 2, nil, "unexpected event"},
		{"pull_request_target", map[string]string{"EVENT_NAME": "pull_request_target", "BASE_SHA": h.main2, "HEAD_SHA": h.pr}, 2, nil, "unexpected event"},
		{"no gitleaks", map[string]string{"EVENT_NAME": "push", "GITLEAKS": filepath.Join(h.dir, "missing")}, 2, nil, "GITLEAKS is not an executable file"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			env := map[string]string{"GITLEAKS": gitleaks, "FAKE_DIR": dir}
			for k, v := range tt.env {
				env[k] = v
			}
			r := runBash(t, scanScript, h.dir, t.TempDir(), env)
			if r.code != tt.code {
				t.Fatalf("exit %d, want %d\n%s", r.code, tt.code, r.out)
			}
			args, scanned := readIfExists(t, filepath.Join(dir, "args")), readIfExists(t, filepath.Join(dir, "scanned"))
			if tt.wantError != "" {
				checkRefused(t, r, args, tt.wantError, env)
				return
			}
			// Exact set: a pull request or push never scans other's flagged
			// commit. git log orders commits of the same second arbitrarily.
			got, want := strings.Fields(scanned), slices.Clone(tt.scanned)
			slices.Sort(got)
			slices.Sort(want)
			if !slices.Equal(got, want) {
				t.Errorf("scanned commits:\n%s\nwant:\n%s", got, want)
			}
			if !strings.Contains("\n"+args, "\n--log-opts=--remerge-diff ") {
				t.Errorf("gitleaks --log-opts miss --remerge-diff, so merge resolutions go unscanned:\n%s", args)
			}
			for _, a := range []string{"git", "--redact", "--exit-code", "1"} {
				if !strings.Contains("\n"+args, "\n"+a+"\n") {
					t.Errorf("gitleaks args miss %q:\n%s", a, args)
				}
			}
		})
	}
}

// checkRefused checks that a refused run never started gitleaks, said why
// and never echoed the bad value.
func checkRefused(t *testing.T, r result, args, want string, env map[string]string) {
	t.Helper()
	if args != "" {
		t.Errorf("gitleaks ran on a refused input: %s", args)
	}
	if !strings.Contains(r.out, want) {
		t.Errorf("output %q does not say %q", r.out, want)
	}
	for _, k := range []string{"BASE_SHA", "HEAD_SHA"} {
		if v := env[k]; v != "" && strings.Contains(r.out, v) {
			t.Errorf("output echoes %s", k)
		}
	}
}

// with returns a copy of base with the key, value pairs kv added.
func with(base map[string]string, kv ...string) map[string]string {
	m := make(map[string]string, len(base)+len(kv)/2)
	for k, v := range base {
		m[k] = v
	}
	for i := 0; i+1 < len(kv); i += 2 {
		m[kv[i]] = kv[i+1]
	}
	return m
}
