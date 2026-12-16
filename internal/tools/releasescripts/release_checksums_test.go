package releasescripts

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

const checksumsScript = "../../../.github/scripts/release-checksums.sh"

// fakeChecksumsGH answers the release read with FAKE_API ("fail" is a failed
// read) and writes FAKE_BODY as checksums.txt into the --dir of a download;
// FAKE_DOWNLOAD=fail writes part of it and fails, as a cut connection would.
const fakeChecksumsGH = `#!/usr/bin/env bash
printf '%s\n' "$*" >> "$GH_LOG"
case "$1" in
api)
  if [ "$FAKE_API" = fail ]; then echo "gh: Server Error (HTTP 502)" >&2; exit 1; fi
  printf '%s\n' "$FAKE_API"
  ;;
release)
  dir=""
  while [ $# -gt 0 ]; do
    if [ "$1" = --dir ]; then dir="$2"; fi
    shift
  done
  if [ "$FAKE_DOWNLOAD" = fail ]; then
    printf '%s' "${FAKE_BODY:0:5}" > "$dir/checksums.txt"
    echo "gh: connection reset" >&2
    exit 1
  fi
  printf '%s' "$FAKE_BODY" > "$dir/checksums.txt"
  ;;
esac
`

// checksumsBody is the published file; a digest of anything else mismatches.
const checksumsBody = "abc  creep_0.11.0_linux_amd64.tar.gz\n"

func digestOf(body string) string {
	sum := sha256.Sum256([]byte(body))
	return "sha256:" + hex.EncodeToString(sum[:])
}

// apiCall is the one release read; downloadCall the download after it.
const (
	apiCall = `api repos/Ludocius/creep/releases/tags/v0.11.0 --jq "\(.immutable) \([.assets[] | select(.name == "checksums.txt")] | ` +
		`if length == 1 then (.[0].digest // "none") else "none" end)"` + "\n"
	downloadCall = "release download v0.11.0 --repo Ludocius/creep --dir %s --pattern checksums.txt\n"
)

// Protection (v0.11 release pentest P1): package-repos reads the App key
// next to the checksums.txt it pins the cask and the Scoop manifest to, and
// cosign is kept off that runner, so the file must be the one package-verify
// checked: the release must be immutable and the download must match the
// asset digest GitHub reports. A mutable release, a missing, malformed or
// mismatched digest, a failed read and a failed download (even one that
// wrote part of the file) fail before the mint and leave no checksums.txt
// behind; bad arguments fail before any read.
func TestReleaseChecksumsFailsClosed(t *testing.T) {
	good := "true " + digestOf(checksumsBody)
	tests := []struct {
		name, tag, repo, api string
		noDir, failDownload  bool
		code                 int
		want                 string
		download             bool
	}{
		{name: "immutable and matching", api: good, want: "matches the immutable release", download: true},
		{name: "mutable release", api: "false " + digestOf(checksumsBody), code: 1, want: "is not immutable"},
		{name: "release without the flag", api: "null " + digestOf(checksumsBody), code: 1, want: "is not immutable"},
		{name: "no checksums asset or two", api: "true none", code: 1, want: "no sha256 digest"},
		{name: "digest of another algorithm", api: "true sha512:" + strings.Repeat("a", 128), code: 1, want: "no sha256 digest"},
		{name: "uppercase digest", api: "true sha256:" + strings.Repeat("A", 64), code: 1, want: "no sha256 digest"},
		{name: "digest with a trailing word", api: good + " x", code: 1, want: "no sha256 digest"},
		{name: "file swapped after verify", api: "true " + digestOf("other"), code: 1, want: "does not match the digest", download: true},
		{name: "failed read", api: "fail", code: 1, want: "could not read release"},
		{name: "failed download leaves no part", api: good, failDownload: true, code: 1, want: "could not download checksums.txt", download: true},
		{name: "prerelease tag", tag: "v0.11.0-rc.1", code: 2, want: "final vX.Y.Z"},
		{name: "tag with a path", tag: "v0.11.0/../x", code: 2, want: "final vX.Y.Z"},
		{name: "no target directory", noDir: true, code: 2, want: "existing directory"},
		{name: "repository not owner/name", repo: "Ludocius/creep/../x", code: 2, want: "GITHUB_REPOSITORY"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tag, repo, dir := "v0.11.0", "Ludocius/creep", t.TempDir()
			if tt.tag != "" {
				tag = tt.tag
			}
			if tt.repo != "" {
				repo = tt.repo
			}
			file := filepath.Join(dir, "checksums.txt")
			mustWrite(t, file, "stale\n")
			target := dir
			if tt.noDir {
				target = filepath.Join(dir, "missing")
			}
			env := map[string]string{"FAKE_API": tt.api, "FAKE_BODY": checksumsBody, "GITHUB_REPOSITORY": repo}
			if tt.failDownload {
				env["FAKE_DOWNLOAD"] = "fail"
			}
			r := runBash(t, checksumsScript, fakeChecksumsGH, "", env, tag, target)
			if r.code != tt.code || !strings.Contains(r.out, tt.want) {
				t.Fatalf("exit %d, output %q; want exit %d and %q", r.code, r.out, tt.code, tt.want)
			}
			checkChecksumsCalls(t, r.calls, tt.code, tt.api, tt.download, dir)
			data, err := os.ReadFile(file) //nolint:gosec // G304: a file under t.TempDir()
			switch {
			case tt.code == 0 && string(data) != checksumsBody:
				t.Errorf("checksums.txt = %q, want the published file", data)
			case tt.code == 1 && err == nil:
				t.Errorf("a refused run left checksums.txt: %q", data)
			}
		})
	}
}

// checkChecksumsCalls holds the script to one release read, made only after
// the arguments passed, and a download only after the read passed.
func checkChecksumsCalls(t *testing.T, calls string, code int, api string, download bool, dir string) {
	t.Helper()
	want := ""
	if code != 2 {
		want = apiCall
	}
	if download {
		want += strings.Replace(downloadCall, "%s", dir, 1)
	}
	if calls != want {
		t.Errorf("gh calls (read %q)\n%s\nwant\n%s", api, calls, want)
	}
}

// releasePathExempt are scripts release.yml runs that its pull_request paths
// may leave out, each with its reason.
var releasePathExempt = map[string]string{
	".github/scripts/bench-latest.sh": "bench-gate runs only on a tag push and reads main's nightly bench, never the pull request's",
}

// A pull request that changes a script the release runs must start the
// release dry-run, so the script is checked before a tag needs it (v0.11
// tester T2): every .github/scripts/*.sh release.yml names is in its
// pull_request paths, and a script dropped from them fails.
func TestReleaseScriptsTriggerDryRun(t *testing.T) {
	workflow := readRepo(t, ".github/workflows/release.yml")
	tests := []struct {
		name, workflow, want string
	}{
		{"committed workflow", workflow, ""},
		{"release-checksums.sh dropped", strings.Replace(workflow, "      - .github/scripts/release-checksums.sh\n", "", 1), ".github/scripts/release-checksums.sh"},
		{"wait-job.sh dropped", strings.Replace(workflow, "      - .github/scripts/wait-job.sh\n", "", 1), ".github/scripts/wait-job.sh"},
		{"no paths block", strings.Replace(workflow, "  pull_request:\n    paths:\n", "  pull_request:\n", 1), "no pull_request paths block"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := strings.Join(untriggeredScripts(tt.workflow), ", "); got != tt.want {
				t.Errorf("scripts outside pull_request.paths = %q, want %q", got, tt.want)
			}
		})
	}
}

var releaseScriptRef = regexp.MustCompile(`\.github/scripts/[a-z0-9-]+\.sh`)

// untriggeredScripts returns the scripts workflow runs that its
// pull_request paths block does not list and releasePathExempt does not
// excuse.
func untriggeredScripts(workflow string) []string {
	start := strings.Index(workflow, "  pull_request:\n    paths:\n")
	end := strings.Index(workflow, "  workflow_dispatch:\n")
	if start < 0 || end < start {
		return []string{"no pull_request paths block"}
	}
	paths := workflow[start:end]
	var missing []string
	for _, s := range releaseScriptRef.FindAllString(workflow[end:], -1) {
		_, exempt := releasePathExempt[s]
		if exempt || strings.Contains(paths, "      - "+s+"\n") || slices.Contains(missing, s) {
			continue
		}
		missing = append(missing, s)
	}
	return missing
}
