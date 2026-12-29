package main

import (
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/Ludocius/creep/internal/buildinfo"
	"github.com/Ludocius/creep/internal/selfupdate"
)

// TestTagGrammarParity (#749) runs one table of tags through every reading
// of a release tag: buildinfo, which owns the grammar, creep update (its
// layer-table row does not list buildinfo, so it keeps its own patterns),
// this command, the release workflow's README guard and the release train's
// tag script. It fails when one drifts.
func TestTagGrammarParity(t *testing.T) {
	readme := readmeGuardPattern(t)
	train := trainTagPattern(t)
	tests := []struct {
		tag       string
		running   bool   // a build so stamped is a release build and may update itself
		installed bool   // creep update installs it
		pushed    bool   // releaseverify lets the workflow publish it
		readme    string // the README guard: "final", "prerelease" or "" (refused)
	}{
		{"v0.12.0", true, true, true, "final"},
		{"v0.0.0", true, true, true, "final"},
		{"v999999999.0.0", true, true, true, "final"},
		{"v0.12.0-rc.1", true, false, true, "prerelease"},
		{"v0.12.0-rc.12", true, false, true, "prerelease"},
		{"v0.12.0-rc1", true, false, false, "prerelease"},
		// Leading zeros.
		{"v00.12.0", false, false, false, ""},
		{"v01.2.3", false, false, false, ""},
		{"v1.02.3", false, false, false, ""},
		{"v1.2.03", false, false, false, ""},
		{"v01.2.3-rc.1", false, false, false, ""},
		// A zero or leading-zero candidate number: creep update would read 0
		// as the final release.
		{"v0.12.0-rc.0", false, false, false, "prerelease"},
		{"v0.12.0-rc0", false, false, false, "prerelease"},
		{"v0.12.0-rc.01", false, false, false, "prerelease"},
		{"v0.12.0-rc01", false, false, false, "prerelease"},
		// Past 9 digits; the README guard has no bound, releaseverify stops them.
		{"v1234567890.0.0", false, false, false, "final"},
		{"v0.1234567890.0", false, false, false, "final"},
		{"v0.0.1234567890", false, false, false, "final"},
		{"v0.12.0-rc.1234567890", false, false, false, "prerelease"},
		// git describe, dirty trees and pseudo-versions. The README guard
		// takes any -suffix as a prerelease, releaseverify stops them.
		{"v0.12.0-3-gabc1234", false, false, false, "prerelease"},
		{"v0.12.0-rc.1-3-gabc1234", false, false, false, "prerelease"},
		{"v0.12.0-dirty", false, false, false, "prerelease"},
		{"v0.12.0-rc.1-dirty", false, false, false, "prerelease"},
		{"v0.12.0-3-gabc1234-dirty", false, false, false, "prerelease"},
		{"v0.12.1-0.20261217101010-abcdefabcdef", false, false, false, "prerelease"},
		{"v0.0.0-20261217101010-abcdefabcdef", false, false, false, "prerelease"},
		// Not a version at all.
		{"", false, false, false, ""},
		{"dev", false, false, false, ""},
		{"0.12.0", false, false, false, ""},
		{"V0.12.0", false, false, false, ""},
		{"v0.12", false, false, false, ""},
		{"v0.12.0.1", false, false, false, ""},
		{"v0.12.0-rc.", false, false, false, "prerelease"},
		{"v0.12.0-rc.-1", false, false, false, "prerelease"},
		{"v0.12.0+meta", false, false, false, ""},
		{"v0.12.0\n", false, false, false, ""},
		{" v0.12.0", false, false, false, ""},
		{"v0.12.0/../v0.1.0", false, false, false, ""},
	}
	for _, tt := range tests {
		t.Run(tt.tag, func(t *testing.T) {
			check := func(reader string, got, want bool) {
				t.Helper()
				if got != want {
					t.Errorf("%s accepts %q = %t, want %t", reader, tt.tag, got, want)
				}
			}
			check("buildinfo.Tagged (staleness notice)", buildinfo.Tagged(tt.tag), tt.running)
			check("creep update, as the running build", selfupdate.Newer("v999999999.999999999.999999999", tt.tag), tt.running)
			check("creep update, as the latest release", selfupdate.Newer(tt.tag, "v0.0.0-rc.1"), tt.installed)
			check("buildinfo.PushedTag", buildinfo.PushedTag(tt.tag), tt.pushed)
			check("releaseverify", verifyAccepts(t, tt.tag), tt.pushed)
			if got := readmeReads(readme, tt.tag); got != tt.readme {
				t.Errorf("readme-release.sh reads %q as %q, want %q", tt.tag, got, tt.readme)
			}
			// The release train tags finals and their first candidate only.
			check("release-next.sh", train.MatchString(tt.tag), tt.pushed && (tt.installed || strings.HasSuffix(tt.tag, "-rc.1")))
			if tt.pushed && tt.installed != (tt.readme == "final") {
				t.Errorf("%q: the README guard and creep update disagree on a final release", tt.tag)
			}
		})
	}
}

// verifyAccepts reports whether run gets past the tag: with a missing
// checksums file it exits 1 on a tag it accepts and 2 on one it refuses.
func verifyAccepts(t *testing.T, tag string) bool {
	t.Helper()
	missing := filepath.Join(t.TempDir(), "none")
	code := run([]string{"-tag", tag, "-bundle", missing, missing}, nil, io.Discard, io.Discard)
	if code != 1 && code != 2 {
		t.Fatalf("run -tag %q = %d, want 1 or 2", tag, code)
	}
	return code == 1
}

// readmeGuardPattern is the tag pattern of readme-release.sh, plain ERE that
// Go reads the same way; releasescripts runs the script itself.
func readmeGuardPattern(t *testing.T) *regexp.Regexp {
	t.Helper()
	script, err := os.ReadFile("../../../.github/scripts/readme-release.sh")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`(?m)^semver='([^']+)'\r?$`).FindSubmatch(script)
	if m == nil || !strings.Contains(string(script), `if [[ "$tag" == *-* ]]; then`) {
		t.Fatal("readme-release.sh no longer spells its tag rule as semver='...' and *-*")
	}
	return regexp.MustCompile(string(m[1]))
}

// trainTagPattern is the tag pattern of release-next.sh, which prints the
// commands for the release train's tags (#775).
func trainTagPattern(t *testing.T) *regexp.Regexp {
	t.Helper()
	script, err := os.ReadFile("../../../.github/scripts/release-next.sh")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`(?m)^grammar='([^']+)'\r?$`).FindSubmatch(script)
	if m == nil || !strings.Contains(string(script), `[[ "$tag" =~ $grammar ]] || fail`) {
		t.Fatal("release-next.sh no longer checks its tag with grammar='...'")
	}
	return regexp.MustCompile(string(m[1]))
}

func readmeReads(semver *regexp.Regexp, tag string) string {
	switch {
	case !semver.MatchString(tag):
		return ""
	case strings.Contains(tag, "-"):
		return "prerelease"
	}
	return "final"
}
