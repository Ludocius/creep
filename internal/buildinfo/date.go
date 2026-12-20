package buildinfo

import (
	"runtime/debug"
	"strconv"
	"time"
)

// date is the commit time of the build in Unix seconds, set at link time
// like version and commit (-X .../buildinfo.date=1797328800): the release
// passes GoReleaser's CommitTimestamp and make build the HEAD commit time,
// so a reproducible build stays reproducible (#730).
var date string

// Built returns when the commit of the running build was made: the
// link-time date, else the vcs.time the Go toolchain embeds. ok is false
// when neither is known, as for go install from the module proxy.
func Built() (t time.Time, ok bool) {
	return builtAt(date, debug.ReadBuildInfo)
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
