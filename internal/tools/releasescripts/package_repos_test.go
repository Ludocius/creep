package releasescripts

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
)

const (
	script    = "../../../.github/scripts/package-repos.sh"
	downloads = "https://github.com/Ludocius/creep/releases/download/"
	caskPath  = "homebrew/Casks/creep.rb"
	scoopPath = "scoop/creep.json"
)

// fakeHead is the commit the fake reports for main, fakeBranchHead the head
// of the branch an earlier run left (FAKE_BRANCH_SHA overrides it).
const (
	fakeHead       = "0123456789abcdef0123456789abcdef01234567"
	fakeBranchHead = "89abcdef0123456789abcdef0123456789abcdef"
)

// fakeGH logs every call and answers like the GitHub API. Contents: main
// holds Casks/creep.rb when FAKE_TAP names a file and bucket/creep.json when
// FAKE_BUCKET does; on the branch packages/creep-v0.5.0 it holds the files
// under FAKE_BRANCH_DIST, is FAKE_BRANCH_DIFF ahead of main and its head
// message is FAKE_BRANCH_MSG (default this run's), all read at the head
// fakeBranchHead; FAKE_PR is the open pull request's author, head
// repository, branch, head sha and base (default the App's, at that head);
// any other path is a 404 that, like the real gh (v0.5.0
// release run), prints the error body on stdout and exits 1; "error" in
// either variable fails the read with HTTP 502 instead. Creating the branch
// fails with 422 "Reference already exists" when FAKE_BRANCH_TAKEN is set,
// with 403 when it is "403". The GraphQL request body is appended
// to $GH_LOG.commit. The bot account's id is FAKE_BOT_ID (default 41898282),
// a new pull request is #7, the open one an earlier run left is
// FAKE_OPEN_PR, and labeling fails when FAKE_LABEL_FAILS is set.
const fakeGH = `#!/usr/bin/env bash
echo "$*" >> "$GH_LOG"
case "$*" in
*"api graphql "*)
  while [ "$1" != --input ]; do shift; done
  cat "$2" >> "$GH_LOG.commit"
  echo oid; exit 0 ;;
*"git/ref/heads/main"*) echo ` + fakeHead + `; exit 0 ;;
*"api users/creep-packages%5Bbot%5D --jq .id") echo "${FAKE_BOT_ID:-41898282}"; exit 0 ;;
*"-X POST repos/Ludocius/creep/git/refs "*)
  case "${FAKE_BRANCH_TAKEN:-}" in
  "") exit 0 ;;
  403) echo "gh: Resource not accessible by integration (HTTP 403)" >&2; exit 1 ;;
  *) echo "gh: Reference already exists (HTTP 422)" >&2; exit 1 ;;
  esac ;;
*"api repos/Ludocius/creep/commits/packages/creep-v0.5.0 --jq .sha") echo "${FAKE_BRANCH_SHA:-` + fakeBranchHead + `}"; exit 0 ;;
*"api repos/Ludocius/creep/compare/main...` + fakeBranchHead + ` "*)
  echo "${FAKE_BRANCH_DIFF:-1 Casks/creep.rb bucket/creep.json}"; exit 0 ;;
*"api repos/Ludocius/creep/commits/` + fakeBranchHead + ` --jq .commit.message")
  printf '%s\n' "${FAKE_BRANCH_MSG:-chore(packages): creep v0.5.0

Signed-off-by: creep-packages[bot] <41898282+creep-packages[bot]@users.noreply.github.com>}"; exit 0 ;;
*"repos/Ludocius/creep/contents/Casks/creep.rb?ref=` + fakeBranchHead + `"*) cat "$FAKE_BRANCH_DIST/homebrew/Casks/creep.rb"; exit ;;
*"repos/Ludocius/creep/contents/bucket/creep.json?ref=` + fakeBranchHead + `"*) cat "$FAKE_BRANCH_DIST/scoop/creep.json"; exit ;;
*"-X POST repos/Ludocius/creep/pulls "*) echo 7; exit 0 ;;
*"api repos/Ludocius/creep/pulls?head=Ludocius:packages/creep-v0.5.0&base=main&state=open "*) echo "${FAKE_OPEN_PR:-}"; exit 0 ;;
*"api repos/Ludocius/creep/pulls/"[0-9]*" --jq "*)
  echo "${FAKE_PR:-creep-packages[bot] Ludocius/creep packages/creep-v0.5.0 ` + fakeBranchHead + ` main}"; exit 0 ;;
*"-X POST repos/Ludocius/creep/issues/"*"/labels "*)
  if [ -n "${FAKE_LABEL_FAILS:-}" ]; then echo "gh: Forbidden (HTTP 403)" >&2; exit 1; fi
  exit 0 ;;
*"repos/Ludocius/creep/contents/Casks/creep.rb?ref=main"*) f="${FAKE_TAP:-}" ;;
*"repos/Ludocius/creep/contents/bucket/creep.json?ref=main"*) f="${FAKE_BUCKET:-}" ;;
*) echo "unexpected call: $*" >&2; exit 2 ;;
esac
if [ -z "$f" ]; then
  echo '{"message":"Not Found","status":"404"}'
  echo "gh: Not Found (HTTP 404)" >&2
  exit 1
fi
if [ "$f" = error ]; then
  echo '{"message":"Server Error"}'
  echo "gh: Server Error (HTTP 502)" >&2
  exit 1
fi
cat "$f"
`

var archives = []string{"darwin_amd64.tar.gz", "darwin_arm64.tar.gz", "linux_amd64.tar.gz", "linux_arm64.tar.gz", "windows_amd64.zip", "windows_arm64.zip"}

func sum(name string) string {
	h := sha256.Sum256([]byte(name))
	return hex.EncodeToString(h[:])
}

var (
	committedVersion = regexp.MustCompile(`(?m)^  version "([^"]+)"$`)
	// committedCaskPin and committedScoopPin pair each sum of a committed
	// file with the platform of the archive it pins.
	committedCaskPin  = regexp.MustCompile(`sha256 "([0-9a-f]{64})"\n +url "[^"]*_([a-z]+_[a-z0-9]+\.tar\.gz)"`)
	committedScoopPin = regexp.MustCompile(`_(windows_[a-z0-9]+\.zip)",\n(?: +.*\n){3} +"hash": "([0-9a-f]{64})"`)
)

// committed reads the cask and the manifest this repository serves, which a
// real goreleaser release rendered, with their version and a map from each
// pinned platform archive to its sum.
func committed(t *testing.T) (cask, scoop, version string, pins map[string]string) {
	t.Helper()
	cask, scoop = readRepo(t, "Casks/creep.rb"), readRepo(t, "bucket/creep.json")
	m := committedVersion.FindStringSubmatch(cask)
	if m == nil {
		t.Fatal("Casks/creep.rb has no version line")
	}
	pins = map[string]string{}
	for _, p := range committedCaskPin.FindAllStringSubmatch(cask, -1) {
		pins[p[2]] = p[1]
	}
	for _, p := range committedScoopPin.FindAllStringSubmatch(scoop, -1) {
		pins[p[1]] = p[2]
	}
	if len(pins) != len(archives) {
		t.Fatalf("the committed files pin %v, want one sum for each of %v", pins, archives)
	}
	return cask, scoop, m[1], pins
}

func readRepo(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "..", path)) //nolint:gosec // G304: a fixed repository file
	if err != nil {
		t.Fatal(err)
	}
	return strings.ReplaceAll(string(data), "\r\n", "\n")
}

// writeDist writes what goreleaser renders for tag: checksums.txt, and the
// committed cask and manifest moved to tag's version with each archive's
// sum, so the script is held to the real goreleaser layout.
func writeDist(t *testing.T, dir, tag string) {
	t.Helper()
	version := strings.TrimPrefix(tag, "v")
	cask, scoop, old, pins := committed(t)
	cask = strings.Replace(cask, `version "`+old+`"`, `version "`+version+`"`, 1)
	scoop = strings.ReplaceAll(scoop, old, version)
	var sums strings.Builder
	for _, a := range archives {
		name := "creep_" + version + "_" + a
		fmt.Fprintf(&sums, "%s  %s\n", sum(name), name)
		cask = strings.Replace(cask, `"`+pins[a]+`"`, `"`+sum(name)+`"`, 1)
		scoop = strings.Replace(scoop, `"`+pins[a]+`"`, `"`+sum(name)+`"`, 1)
	}
	mustWrite(t, filepath.Join(dir, "checksums.txt"), sums.String())
	mustWrite(t, filepath.Join(dir, caskPath), cask)
	mustWrite(t, filepath.Join(dir, scoopPath), scoop)
}

func mustWrite(t *testing.T, path, data string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil { //nolint:gosec // G703: paths under t.TempDir()
		t.Fatal(err)
	}
}

func replaceIn(t *testing.T, path, old, repl string) {
	t.Helper()
	data, err := os.ReadFile(path) //nolint:gosec // G304: files the test wrote
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), old) {
		t.Fatalf("%s lacks %q", path, old)
	}
	mustWrite(t, path, strings.Replace(string(data), old, repl, 1))
}

// remote writes the file a repository already holds: the dist/ file of
// another release, the same file as dist/ when tag is "same", or that file
// with one more line when tag is "edited". "error" is no file: the fake gh
// then fails the read with HTTP 502.
func remote(t *testing.T, dist, tag, path string) string {
	t.Helper()
	dir := t.TempDir()
	if tag == "error" {
		return tag
	}
	if tag == "same" || tag == "edited" {
		data, err := os.ReadFile(filepath.Join(dist, path)) //nolint:gosec // G304: files the test wrote
		if err != nil {
			t.Fatal(err)
		}
		if tag == "edited" {
			data = append(data, "# edited\n"...)
		}
		mustWrite(t, filepath.Join(dir, path), string(data))
		return filepath.Join(dir, path)
	}
	writeDist(t, dir, tag)
	return filepath.Join(dir, path)
}

type run struct {
	code   int
	out    string
	calls  string
	commit string // the GraphQL createCommitOnBranch request, if any
	probe  string // the preflight's pull request probe body, if any
}

// runScript runs package-repos.sh under bash with the fake gh first on PATH.
func runScript(t *testing.T, env map[string]string, args ...string) run {
	t.Helper()
	return runBash(t, script, fakeGH, "", env, args...)
}

// runBash runs a release script under bash with fake as gh first on PATH and
// stdin as its standard input.
func runBash(t *testing.T, scriptPath, fake, stdin string, env map[string]string, args ...string) run {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the release workflow runs on Linux runners; CI tests its scripts on Linux")
	}
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash not installed")
	}
	bin, logDir := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "gh"), []byte(fake), 0o700); err != nil { //nolint:gosec // G306: the fake must be executable
		t.Fatal(err)
	}
	path, err := filepath.Abs(scriptPath)
	if err != nil {
		t.Fatal(err)
	}
	log := filepath.Join(logDir, "gh-calls")
	cmd := exec.Command(bash, append([]string{path}, args...)...) //nolint:gosec // G204: the script under test, by fixed name
	cmd.Stdin = strings.NewReader(stdin)
	cmd.Env = []string{"PATH=" + bin + string(os.PathListSeparator) + os.Getenv("PATH"), "HOME=" + logDir, "GH_LOG=" + log}
	for k, v := range env {
		cmd.Env = append(cmd.Env, k+"="+v)
	}
	out, err := cmd.CombinedOutput()
	r := run{out: string(out)}
	var exit *exec.ExitError
	switch {
	case errors.As(err, &exit):
		r.code = exit.ExitCode()
	case err != nil:
		t.Fatal(err)
	}
	if data, err := os.ReadFile(log); err == nil { //nolint:gosec // G304: the fake's own log
		r.calls = string(data)
	}
	if data, err := os.ReadFile(log + ".commit"); err == nil { //nolint:gosec // G304: the fake's own log
		r.commit = string(data)
	}
	if data, err := os.ReadFile(log + ".probe"); err == nil { //nolint:gosec // G304: the fake's own log
		r.probe = string(data)
	}
	return r
}
