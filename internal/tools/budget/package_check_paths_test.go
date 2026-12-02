package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// stepScript returns the run: | block of the package-check.yml step whose
// header line is marker, unindented.
func stepScript(t *testing.T, check, marker string) string {
	t.Helper()
	_, rest, ok := strings.Cut(check, marker)
	if !ok {
		t.Fatalf("package-check.yml has no step %q", marker)
	}
	_, rest, ok = strings.Cut(rest, "        run: |\n")
	if !ok {
		t.Fatalf("step %q has no run block", marker)
	}
	var lines []string
	for _, line := range strings.Split(rest, "\n") {
		if line != "" && !strings.HasPrefix(line, "          ") {
			break
		}
		lines = append(lines, strings.TrimPrefix(line, "          "))
	}
	return strings.Join(lines, "\n")
}

// gitRepo makes a repository holding base, then a merge-like commit that
// adds added, and returns its directory.
func gitRepo(t *testing.T, added string) string {
	t.Helper()
	dir := t.TempDir()
	run := func(args ...string) {
		cmd := exec.Command("git", args...) //nolint:gosec // G204: fixed git commands in a temp repository
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	write := func(name string) {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("x\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	run("init", "-q")
	for _, f := range []string{"Casks/creep.rb", "bucket/creep.json", "cmd/creep/main.go"} {
		write(f)
	}
	run("add", ".")
	run("-c", "user.name=t", "-c", "user.email=t@invalid", "commit", "-q", "-m", "base")
	write(added)
	run("add", ".")
	run("-c", "user.name=t", "-c", "user.email=t@invalid", "commit", "-q", "-m", "change")
	return dir
}

// Protection (v0.7 review, tester): the path filter and the extra-file
// refusal of package-check.yml, run as the workflow runs them, see a
// non-ASCII path (which git quotes unless names are NUL-separated) and an
// external brew command without .rb, and leave creep's own Go code alone.
func TestPackageCheckWatchesWhatBrewAndScoopRead(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the workflow runs on Linux runners; CI runs this on Linux")
	}
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	check := strings.ReplaceAll(readRepoFile(t, ".github/workflows/package-check.yml"), "\r\n", "\n")
	diff := stepScript(t, check, "id: diff\n")
	extra := stepScript(t, check, "- name: Nothing else brew or scoop read\n")
	tests := []struct {
		added          string
		watched, extra bool
	}{
		{"Casks/créep.rb", true, true},
		{"bucket/créep-nightly.json", true, true},
		{"cmd/brew-creep", true, true},
		{"cmd/creep.rb", true, true},
		{"crèep.rb", true, true},
		{"tap_migrations.json", true, true},
		{"cmd/creep/other.go", false, false},
		{"docs/é.md", false, false},
	}
	for _, tt := range tests {
		t.Run(tt.added, func(t *testing.T) {
			dir := gitRepo(t, tt.added)
			out := filepath.Join(dir, ".github-output")
			if got := runStep(t, dir, diff, out) == nil && strings.Contains(readFile(t, out), "manifests=true"); got != tt.watched {
				t.Errorf("path filter watches %q: %v, want %v", tt.added, got, tt.watched)
			}
			if got := runStep(t, dir, extra, out) != nil; got != tt.extra {
				t.Errorf("extra-file step refuses %q: %v, want %v", tt.added, got, tt.extra)
			}
		})
	}
}

func runStep(t *testing.T, dir, script, output string) error {
	t.Helper()
	cmd := exec.Command("bash", "-e", "-c", script) //nolint:gosec // G204: a step of the repository's own workflow
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GITHUB_EVENT_NAME=pull_request", "GITHUB_OUTPUT="+output)
	return cmd.Run()
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path) //nolint:gosec // G304: a file the test's step wrote
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
