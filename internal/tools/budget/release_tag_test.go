package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// releaseTagLines pin how the goreleaser step learns which tag it releases
// (#688): left to itself goreleaser picked v0.10.0-rc.1 on the commit both
// tags share, so the final tag tried to release the immutable rc again.
var releaseTagLines = []string{
	"          GORELEASER_CURRENT_TAG: ${{ github.ref_name }}\n",
	"          goreleaser release --clean\n",
}

func TestGoreleaserReleasesTheTriggeringTag(t *testing.T) {
	release := strings.ReplaceAll(readRepoFile(t, ".github/workflows/release.yml"), "\r\n", "\n")
	step := goreleaserStep(t, release)
	for _, line := range releaseTagLines {
		if !strings.Contains(step, line) {
			t.Errorf("goreleaser step lacks %q (#688)", strings.TrimSpace(line))
		}
	}
	if strings.Count(release, "goreleaser release --clean\n") != 1 {
		t.Error("release.yml publishes with goreleaser outside the pinned step")
	}
}

// TestGoreleaserPreviousTag runs the step's script against a real git
// history, with gh and goreleaser faked: the changelog starts at the latest
// published release only when it is a vX.Y.Z ancestor of the tagged commit.
func TestGoreleaserPreviousTag(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the release workflow runs on Linux runners; CI tests its scripts on Linux")
	}
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash not installed")
	}
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	script := stepRun(t, goreleaserStep(t, strings.ReplaceAll(readRepoFile(t, ".github/workflows/release.yml"), "\r\n", "\n")))
	repo := t.TempDir()
	git := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...) //nolint:gosec // G204: fixed test arguments
		cmd.Dir = repo
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	git("init", "-q")
	git("commit", "-q", "--allow-empty", "-m", "a")
	git("tag", "v0.9.0")
	git("checkout", "-q", "-b", "side")
	git("commit", "-q", "--allow-empty", "-m", "side")
	git("tag", "v0.9.9")
	git("checkout", "-q", "-")
	git("commit", "-q", "--allow-empty", "-m", "b")
	head := git("rev-parse", "HEAD")

	cases := []struct {
		name, latest, want string
		code               int
		warns              bool
	}{
		{"ancestor release", "v0.9.0", "v0.9.0", 0, false},
		{"no release yet", "", "", 0, true},
		{"release not an ancestor", "v0.9.9", "", 0, true},
		{"not a final tag", "v0.9.0-rc.1", "", 1, false},
		{"injected text", "v0.9.0;touch x", "", 1, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			bin, out := t.TempDir(), filepath.Join(t.TempDir(), "env")
			fakeGH := "#!/bin/sh\nprintf '%s' \"$FAKE_LATEST\"\n[ -n \"$FAKE_LATEST\" ]\n"
			fakeGoreleaser := "#!/bin/sh\nprintf 'current=%s previous=%s' \"$GORELEASER_CURRENT_TAG\" \"$GORELEASER_PREVIOUS_TAG\" > \"$OUT\"\n"
			for name, body := range map[string]string{"gh": fakeGH, "goreleaser": fakeGoreleaser} {
				if err := os.WriteFile(filepath.Join(bin, name), []byte(body), 0o700); err != nil { //nolint:gosec // G306: the fake must be executable
					t.Fatal(err)
				}
			}
			cmd := exec.Command(bash, "-e", "-c", script) //nolint:gosec // G204: the workflow step under test
			cmd.Dir = repo
			cmd.Env = []string{
				"PATH=" + bin + string(os.PathListSeparator) + os.Getenv("PATH"),
				"FAKE_LATEST=" + tc.latest, "OUT=" + out, "GITHUB_SHA=" + head,
				"GITHUB_REPOSITORY=o/r", "GORELEASER_CURRENT_TAG=v0.10.1",
			}
			msg, err := cmd.CombinedOutput()
			code := 0
			if exit, ok := err.(*exec.ExitError); ok {
				code = exit.ExitCode()
			} else if err != nil {
				t.Fatal(err)
			}
			if code != tc.code {
				t.Fatalf("exit %d, want %d\n%s", code, tc.code, msg)
			}
			if got := strings.Contains(string(msg), "::warning::"); got != tc.warns {
				t.Errorf("warning printed = %v, want %v\n%s", got, tc.warns, msg)
			}
			if tc.code != 0 {
				if _, err := os.Stat(out); err == nil {
					t.Error("goreleaser ran after a rejected previous tag")
				}
				return
			}
			got, err := os.ReadFile(out) //nolint:gosec // G304: the fake's own output
			if err != nil {
				t.Fatal(err)
			}
			if want := "current=v0.10.1 previous=" + tc.want; string(got) != want {
				t.Errorf("goreleaser saw %q, want %q", got, want)
			}
		})
	}
}

// goreleaserStep returns the release workflow's goreleaser step, from its
// name line to the next step.
func goreleaserStep(t *testing.T, release string) string {
	t.Helper()
	const name = "      - name: Build, sign and upload a draft release\n"
	start := strings.Index(release, name)
	if start < 0 {
		t.Fatal("release.yml has no goreleaser step")
	}
	rest := release[start+len(name):]
	if end := strings.Index(rest, "\n      - "); end >= 0 {
		rest = rest[:end+1]
	}
	return name + rest
}

// stepRun returns the step's `run: |` block with its YAML indent removed.
func stepRun(t *testing.T, step string) string {
	t.Helper()
	const marker = "        run: |\n"
	i := strings.Index(step, marker)
	if i < 0 {
		t.Fatal("goreleaser step has no run block")
	}
	var b strings.Builder
	for _, line := range strings.SplitAfter(step[i+len(marker):], "\n") {
		b.WriteString(strings.TrimPrefix(line, "          "))
	}
	return b.String()
}
