package buildinfo

import (
	"regexp"
	"runtime/debug"
	"strconv"
	"time"
)

// date is the commit time of the build in Unix seconds, set at link time
// like version and commit (-X .../buildinfo.date=1797328800): the release
// passes GoReleaser's CommitTimestamp and make build the HEAD commit time,
// so a reproducible build stays reproducible (#730).
var date string

// taggedVersion is a release tag: vMAJOR.MINOR.PATCH, or a release
// candidate of one. git describe output past a tag (v0.11.0-3-gabc), Go
// pseudo-versions, "-dirty" builds and "dev" are not.
var taggedVersion = regexp.MustCompile(`^v[0-9]+\.[0-9]+\.[0-9]+(-rc\.?[0-9]+)?$`)

// Built returns when the commit of the running build was made: the
// link-time date, else the vcs.time the Go toolchain embeds. ok is false
// when neither is known, as for go install from the module proxy.
func Built() (t time.Time, ok bool) {
	return builtAt(date, debug.ReadBuildInfo)
}

// Tagged reports whether version names a release tag.
func Tagged(version string) bool {
	return taggedVersion.MatchString(version)
}

func builtAt(ldDate string, read func() (*debug.BuildInfo, bool)) (time.Time, bool) {
	if secs, err := strconv.ParseInt(ldDate, 10, 64); err == nil && secs > 0 {
		return time.Unix(secs, 0).UTC(), true
	}
	bi, ok := read()
	if !ok || bi == nil {
		return time.Time{}, false
	}
	for _, s := range bi.Settings {
		if s.Key != "vcs.time" {
			continue
		}
		t, err := time.Parse(time.RFC3339, s.Value)
		if err != nil {
			return time.Time{}, false
		}
		return t.UTC(), true
	}
	return time.Time{}, false
}
