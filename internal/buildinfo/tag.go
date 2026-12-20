package buildinfo

import "regexp"

// finalTag is vMAJOR.MINOR.PATCH: numbers without leading zeros, of at most
// 9 digits so that each fits a 32-bit int.
const finalTag = `v(?:0|[1-9][0-9]{0,8})\.(?:0|[1-9][0-9]{0,8})\.(?:0|[1-9][0-9]{0,8})`

// The release-tag grammar (#749). git describe output past a tag
// (v0.11.0-3-gabc), Go pseudo-versions, "-dirty" builds and "dev" match
// neither pattern. Candidates count from 1: creep update orders rc 0 as the
// final release, so -rc.0 is not a tag.
var (
	// taggedVersion also takes a candidate spelled -rcN, which a build may
	// be stamped with but release.yml never pushes.
	taggedVersion = regexp.MustCompile(`^` + finalTag + `(?:-rc\.?[1-9][0-9]{0,8})?$`)
	// pushedTag is a tag release.yml pushes: final, or a candidate -rc.N.
	pushedTag = regexp.MustCompile(`^` + finalTag + `(?:-rc\.[1-9][0-9]{0,8})?$`)
)

// Tagged reports whether version, what a build is stamped with, names a
// release or a release candidate.
func Tagged(version string) bool {
	return taggedVersion.MatchString(version)
}

// PushedTag reports whether tag is one the release workflow publishes: a
// subset of Tagged, without the -rcN spelling.
func PushedTag(tag string) bool {
	return pushedTag.MatchString(tag)
}
