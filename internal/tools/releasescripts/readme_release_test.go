package releasescripts

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

const readmeScript = "../../../.github/scripts/readme-release.sh"

func releaseNote(tag string) string {
	return "> **[`" + tag + "`](https://github.com/Ludocius/creep/releases/tag/" + tag + ") is released** (2026-12-15). New: ...\n"
}

// #686: a final tag fails the release run before the release environment's
// approval unless the tagged commit's README release note starts with the
// marker for that tag; a prerelease is not checked; a tag that is not a
// version fails without being printed, so a hostile ref name never reaches
// the log as a workflow command.
func TestReadmeReleaseNote(t *testing.T) {
	stale := "# creep\n\n> [!NOTE]\n" + releaseNote("v0.10.1")
	tests := []struct {
		name, tag, readme string // readme "-": no README file, "dir": a directory
		code              int
		want              string
	}{
		{name: "note announces the tag", tag: "v0.11.0", readme: "# creep\n\n> [!NOTE]\n" + releaseNote("v0.11.0"), want: "README.md announces v0.11.0"},
		{name: "CRLF README", tag: "v0.11.0", readme: strings.ReplaceAll("# creep\n> [!NOTE]\n"+releaseNote("v0.11.0"), "\n", "\r\n"), want: "announces v0.11.0"},
		{name: "stale note", tag: "v0.11.0", readme: stale, code: 1, want: "does not announce v0.11.0"},
		{name: "stale note names what to update", tag: "v0.11.0", readme: stale, code: 1, want: "  > **[`v0.11.0`](https://github.com/Ludocius/creep/releases/tag/v0.11.0) is released**\nand its milestone badge"},
		{name: "version is a prefix of the announced one", tag: "v0.1.1", readme: releaseNote("v0.1.10"), code: 1, want: "does not announce v0.1.1"},
		{name: "release candidate announced, not the final", tag: "v0.11.0", readme: releaseNote("v0.11.0-rc.1"), code: 1, want: "does not announce"},
		{name: "marker not at line start", tag: "v0.11.0", readme: "see " + releaseNote("v0.11.0"), code: 1, want: "does not announce"},
		{name: "link points to another tag", tag: "v0.11.0", readme: strings.Replace(releaseNote("v0.11.0"), "tag/v0.11.0", "tag/v0.10.1", 1), code: 1, want: "does not announce"},
		{name: "version only in prose", tag: "v0.11.0", readme: "v0.11.0 is released\n", code: 1, want: "does not announce"},
		{name: "no README", tag: "v0.11.0", readme: "-", code: 1, want: "does not announce"},
		{name: "README is a directory", tag: "v0.11.0", readme: "dir", code: 1, want: "does not announce"},
		{name: "rc skips a stale note", tag: "v0.11.0-rc.1", readme: stale, want: "v0.11.0-rc.1 is a prerelease"},
		{name: "rc skips a missing README", tag: "v0.11.0-rc.2", readme: "-", want: "is a prerelease"},
		{name: "no tag", tag: "", readme: stale, code: 2, want: "not vX.Y.Z"},
		{name: "no v", tag: "0.11.0", readme: releaseNote("0.11.0"), code: 2, want: "not vX.Y.Z"},
		{name: "leading zero", tag: "v0.011.0", readme: releaseNote("v0.011.0"), code: 2, want: "not vX.Y.Z"},
		{name: "workflow command in the tag", tag: "v1.0.0\n::warning::x", readme: stale, code: 2, want: "not vX.Y.Z"},
		{name: "shell in the prerelease", tag: "v1.0.0-$(id)", readme: stale, code: 2, want: "not vX.Y.Z"},
		{name: "awk escape in the tag", tag: `v1.0.0\n`, readme: stale, code: 2, want: "not vX.Y.Z"},
		{name: "trailing text", tag: "v1.0.0 extra", readme: releaseNote("v1.0.0"), code: 2, want: "not vX.Y.Z"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			readme := filepath.Join(t.TempDir(), "README.md")
			switch tt.readme {
			case "-":
			case "dir":
				if err := os.Mkdir(readme, 0o700); err != nil {
					t.Fatal(err)
				}
			default:
				mustWrite(t, readme, tt.readme)
			}
			r := runBash(t, readmeScript, noGH, "", nil, tt.tag, readme)
			if r.code != tt.code || !strings.Contains(r.out, tt.want) {
				t.Fatalf("exit %d, output %q; want exit %d and %q", r.code, r.out, tt.code, tt.want)
			}
			if r.calls != "" {
				t.Errorf("the guard called gh: %q", r.calls)
			}
			if tt.code == 2 && (strings.Contains(r.out, "::warning::") || strings.Contains(r.out, "$(id)")) {
				t.Errorf("a hostile tag reached the log: %q", r.out)
			}
		})
	}
}

// The committed README must pass the guard for the version it announces,
// so the marker in the script and the README's note cannot drift apart.
func TestCommittedReadmeAnnouncesItsVersion(t *testing.T) {
	readme := filepath.Join("..", "..", "..", "README.md")
	m := regexp.MustCompile("(?m)^> \\*\\*\\[`(v[0-9]+\\.[0-9]+\\.[0-9]+)`\\]").FindStringSubmatch(readRepo(t, "README.md"))
	if m == nil {
		t.Fatal("README.md has no release note line \"> **[`vX.Y.Z`](...) is released**\"")
	}
	if r := runBash(t, readmeScript, noGH, "", nil, m[1], readme); r.code != 0 {
		t.Fatalf("the guard refuses the committed README for %s: exit %d\n%s", m[1], r.code, r.out)
	}
}

// The ancestry job, which every release environment job needs, runs the
// guard on the pushed tag, so a stale README fails before any approval; the
// dry-run exercises it on every pull request that touches it.
func TestReleaseRunsReadmeGuard(t *testing.T) {
	workflow := readRepo(t, ".github/workflows/release.yml")
	start := strings.Index(workflow, "\n  ancestry:\n")
	end := strings.Index(workflow, "\n  bench-gate:\n")
	if start < 0 || end < start {
		t.Fatal("release.yml has no ancestry job before bench-gate")
	}
	if !strings.Contains(workflow[start:end], "        run: bash .github/scripts/readme-release.sh \"$GITHUB_REF_NAME\"\n") {
		t.Error("the ancestry job does not run readme-release.sh on the pushed tag")
	}
	for _, want := range []string{"      - .github/scripts/readme-release.sh\n", "bash .github/scripts/readme-release.sh v0.0.1-rc.1\n"} {
		if !strings.Contains(workflow, want) {
			t.Errorf("release.yml lacks %q", want)
		}
	}
}
