package releasescripts

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	repoCask     = "Casks/creep.rb"
	repoManifest = "bucket/creep.json"
	branchCreate = "api -X POST repos/Ludocius/creep/git/refs -f ref=refs/heads/packages/creep-"
	pullCreate   = "api -X POST repos/Ludocius/creep/pulls "
)

type failClosedCase struct {
	name       string
	tag, token string
	edit       func(t *testing.T, dist string)
	tap, bkt   string // the release main already holds: "" none, "same" this one
	taken      bool   // an earlier run left the branch
	code       int
	want       string
	commit     []string // the repository paths the one commit writes; nil: no branch, commit or pull request
	anyGH      bool     // whether gh may be called at all
}

func editFile(file, old, repl string) func(t *testing.T, dist string) {
	return func(t *testing.T, dist string) { replaceIn(t, filepath.Join(dist, file), old, repl) }
}

var failClosedCases = []failClosedCase{
	{name: "no token", tag: "v0.5.0", want: "no pull request moves"},
	{name: "prerelease", tag: "v0.5.0-rc1", token: "t", want: "is a prerelease"},
	{name: "not a release tag", tag: "v0.5", token: "t", code: 1, want: "is not a release tag"},
	{name: "first publish", tag: "v0.5.0", token: "t", anyGH: true, commit: []string{repoCask, repoManifest}},
	{name: "update compares versions, not text", tag: "v0.10.0", token: "t", tap: "v0.9.0", bkt: "v0.9.0", anyGH: true,
		commit: []string{repoCask, repoManifest}},
	{name: "main already holds one file", tag: "v0.5.0", token: "t", tap: "same", anyGH: true,
		want: "main already holds v0.5.0 in Casks/creep.rb", commit: []string{repoManifest}},
	{name: "main already holds both", tag: "v0.5.0", token: "t", tap: "same", bkt: "same", anyGH: true,
		want: "main already holds v0.5.0 in bucket/creep.json"},
	{name: "branch left by an earlier run", tag: "v0.5.0", token: "t", taken: true, code: 1, anyGH: true,
		want: "cannot create packages/creep-v0.5.0"},
	{name: "downgrade opens nothing", tag: "v0.5.0", token: "t", bkt: "v0.10.0", code: 1, anyGH: true,
		want: "refusing a downgrade"},
	{name: "same version, other bytes", tag: "v0.5.0", token: "t", tap: "edited", code: 1, anyGH: true,
		want: "already holds 0.5.0 with other content"},
	{name: "failed read of main is not a new file", tag: "v0.5.0", token: "t", tap: "error", code: 1, anyGH: true,
		want: "cannot read Casks/creep.rb on main"},
	{name: "unlisted pin", tag: "v0.5.0", token: "t", code: 1, want: "is not the canonical render_cask",
		edit: editFile("checksums.txt", sum("creep_0.5.0_darwin_amd64.tar.gz"), sum("other"))},
	{name: "sum of another archive", tag: "v0.5.0", token: "t", code: 1, want: "is not the canonical render_manifest",
		edit: editFile(scoopPath, sum("creep_0.5.0_windows_amd64.zip"), sum("creep_0.5.0_windows_arm64.zip"))},
	{name: "archive left unpinned", tag: "v0.5.0", token: "t", code: 1, want: "does not pin exactly",
		edit: editFile("checksums.txt", "\n", "\n"+sum("x")+"  creep_0.5.0_linux_riscv64.tar.gz\n")},
	{name: "url of another repository", tag: "v0.5.0", token: "t", code: 1, want: "is not the canonical",
		edit: editFile(caskPath, "Ludocius/creep/", "attacker/creep/")},
	{name: "url of the old organization", tag: "v0.5.0", token: "t", code: 1, want: "is not the canonical",
		edit: editFile(scoopPath, "Ludocius/creep/", "sneakercreepers/creep/")},
	{name: "url of another tag", tag: "v0.5.0", token: "t", code: 1, want: "is not the canonical",
		edit: editFile(scoopPath, "/download/v0.5.0/", "/download/v0.4.0/")},
	{name: "version is not the tag", tag: "v0.5.0", token: "t", code: 1, want: "is not at version 0.5.0",
		edit: editFile(caskPath, `version "0.5.0"`, `version "0.5.1"`)},
	{name: "manifest missing", tag: "v0.5.0", token: "t", code: 1, want: "was not generated",
		edit: func(t *testing.T, d string) { mustWrite(t, filepath.Join(d, scoopPath), "") }},
}

// Protection (ADR 0033, ADR 0040, v0.5 release review R2, R4, A1): the token
// step opens nothing without a token, for a prerelease, for a pin that is not
// exactly an archive of this release in checksums.txt, or for a downgrade;
// every refusal comes before any write, so main and its branches stay as they
// were. When it writes, it is one commit on a fresh branch off main's head,
// holding exactly the dist/ files main does not already hold, then one pull
// request; it never writes main itself.
func TestPackageReposFailsClosed(t *testing.T) {
	for _, tt := range failClosedCases {
		t.Run(tt.name, func(t *testing.T) {
			dist := t.TempDir()
			writeDist(t, dist, strings.SplitN(tt.tag, "-", 2)[0])
			if tt.edit != nil {
				tt.edit(t, dist)
			}
			r := runScript(t, scriptEnv(t, dist, tt), tt.tag, dist)
			if r.code != tt.code || !strings.Contains(r.out, tt.want) {
				t.Fatalf("exit %d, want %d with %q:\n%s", r.code, tt.code, tt.want, r.out)
			}
			if !tt.anyGH && r.calls != "" {
				t.Fatalf("gh was called before the checks passed:\n%s", r.calls)
			}
			checkWrites(t, r, tt, dist)
		})
	}
}

func scriptEnv(t *testing.T, dist string, tt failClosedCase) map[string]string {
	t.Helper()
	env := map[string]string{"PACKAGE_REPOS_TOKEN": tt.token, "PACKAGE_APP_SLUG": botSlug}
	if tt.tap != "" {
		env["FAKE_TAP"] = remote(t, dist, tt.tap, caskPath)
	}
	if tt.bkt != "" {
		env["FAKE_BUCKET"] = remote(t, dist, tt.bkt, scoopPath)
	}
	if tt.taken {
		env["FAKE_BRANCH_TAKEN"] = "1"
		env["FAKE_BRANCH_DIST"] = dist
	}
	return env
}

// checkWrites fails unless the script created the branch, committed exactly
// tt.commit with the dist/ bytes and opened the pull request, in that order,
// or wrote nothing at all when tt.commit is nil.
func checkWrites(t *testing.T, r run, tt failClosedCase, dist string) {
	t.Helper()
	branch := strings.Index(r.calls, branchCreate+tt.tag+" ")
	graphql := strings.Index(r.calls, "api graphql --input ")
	pull := strings.Index(r.calls, pullCreate)
	if tt.commit == nil {
		if graphql >= 0 || pull >= 0 || (branch >= 0 && !tt.taken) {
			t.Fatalf("wrote although it should not:\n%s", r.calls)
		}
		return
	}
	if branch < 0 || graphql < branch || pull < graphql || strings.Count(r.calls, "api graphql ") != 1 {
		t.Fatalf("want branch, one commit, pull request in that order:\n%s", r.calls)
	}
	if !strings.Contains(r.calls, "sha="+fakeHead) || !strings.Contains(r.commit, `"expectedHeadOid":"`+fakeHead+`"`) {
		t.Fatalf("branch or commit not based on main's head:\n%s\n%s", r.calls, r.commit)
	}
	if got := strings.Count(r.commit, `"path":"`); got != len(tt.commit) {
		t.Fatalf("commit writes %d files, want %v:\n%s", got, tt.commit, r.commit)
	}
	local := map[string]string{repoCask: caskPath, repoManifest: scoopPath}
	for _, p := range tt.commit {
		data, err := os.ReadFile(filepath.Join(dist, local[p])) //nolint:gosec // G304: files the test wrote
		if err != nil {
			t.Fatal(err)
		}
		want := `{"path":"` + p + `","contents":"` + base64.StdEncoding.EncodeToString(data) + `"}`
		if !strings.Contains(r.commit, want) {
			t.Errorf("commit lacks %s with the dist/ bytes:\n%s", p, r.commit)
		}
	}
}

// The PR dry-run checks a snapshot, whose version is not its tag: the
// check-only form takes both, calls no gh and still refuses a URL outside
// the tag's release.
func TestPackageReposCheckPins(t *testing.T) {
	tests := []struct {
		name, tag, version string
		code               int
		want               string
	}{
		{name: "matching tag and version", tag: "v0.5.0", version: "0.5.0", want: "pin the archives"},
		{name: "wrong tag", tag: "v0.4.0", version: "0.5.0", code: 1, want: "is not the canonical render_cask output for v0.4.0"},
		{name: "wrong version", tag: "v0.5.0", version: "0.5.1", code: 1, want: "is not at version 0.5.1"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dist := t.TempDir()
			writeDist(t, dist, "v0.5.0")
			r := runScript(t, nil, "--check-pins", tt.tag, tt.version, dist)
			if r.code != tt.code || !strings.Contains(r.out, tt.want) || r.calls != "" {
				t.Fatalf("exit %d, want %d with %q, gh calls %q:\n%s", r.code, tt.code, tt.want, r.calls, r.out)
			}
		})
	}
}
