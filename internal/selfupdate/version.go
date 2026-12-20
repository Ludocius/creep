package selfupdate

import (
	"regexp"
	"strconv"
)

// releaseTag is a final release tag, the only kind Run installs. The
// grammar belongs to buildinfo, which this package's row of the layer
// table does not list; the parity test in internal/tools/releaseverify
// (TestTagGrammarParity) fails when these two patterns and buildinfo's
// disagree (#749).
var releaseTag = regexp.MustCompile(`^v(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})$`)

// runningTag also accepts a release candidate, which a running build may
// be: exactly what buildinfo.Tagged accepts. Candidates count from 1, since
// version.rc 0 means final.
var runningTag = regexp.MustCompile(`^v(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})(?:-rc\.?([1-9][0-9]{0,8}))?$`)

// version is a parsed tag; rc is 0 for a final release.
type version struct {
	parts [3]int
	rc    int
}

func parseVersion(re *regexp.Regexp, tag string) (version, bool) {
	m := re.FindStringSubmatch(tag)
	if m == nil {
		return version{}, false
	}
	var v version
	for i := range 3 {
		v.parts[i], _ = strconv.Atoi(m[i+1]) // the pattern bounds each to 9 digits
	}
	if len(m) > 4 && m[4] != "" {
		v.rc, _ = strconv.Atoi(m[4])
	}
	return v, true
}

// newer reports whether a is a later release than b. A release candidate
// comes before its final release.
func (a version) newer(b version) bool {
	for i := range 3 {
		if a.parts[i] != b.parts[i] {
			return a.parts[i] > b.parts[i]
		}
	}
	switch {
	case a.rc == b.rc:
		return false
	case a.rc == 0:
		return true
	case b.rc == 0:
		return false
	}
	return a.rc > b.rc
}
