package vendortree

import "github.com/Ludocius/creep/internal/repofile"

const (
	// MaxIgnoreBytes bounds one ignore file. A larger one is not read, so
	// nothing is proven (CapIgnoreUnreadable): read as empty it could drop
	// a git negation (v0.6 release pentest).
	MaxIgnoreBytes = 256 << 10
	// The Max* caps below bound the ignore patterns one walk loads, over
	// every .gitignore and info/exclude together (v0.6 architecture,
	// tester and auditor reviews), by what matching costs
	// (repofile.IgnoreSize). Ignore is decided per directory, as in git:
	// each directory is matched once against the cursors its parent
	// stepped (repofile.IgnoreCursor), an ignored one decides everything
	// under it, and an entry costs one name match per live pattern
	// position and per unanchored pattern, whatever its depth (v0.6
	// auditor review). A literal name stops at its first differing byte;
	// the wildcard names of one ignore file read the entry name together,
	// once, as one Shift-And automaton (repofile.IgnoreSize.WildcardUnits,
	// #388), whatever the rule count or a class holds; a name that is not
	// ASCII is never matched (ignoredTree, TestNonASCIINamesNeverReachMatching).
	// One entry is thus bounded by
	// MaxIgnoreRules patterns, MaxIgnoreSegments live positions,
	// MaxIgnorePatternBytes of names compared byte by byte and
	// MaxIgnoreWildcardUnits/64 words per byte of the name over every
	// file (a file pays at least one word), no name longer than
	// MaxIgnoreNameBytes. Measured with patterns built to be slow (cli
	// BenchmarkWalkMaxIgnore, BenchmarkWalkLongNames and
	// BenchmarkWalkDeepChain; BenchmarkMatchLongNames without the walk; an
	// i7-10510U), per entry: 0.08 ms at the pattern cap, 0.03 ms at the
	// segment and byte caps, none measurable down a chain 1,000
	// directories deep, and at most 0.6 ms (1 ms on a loaded machine) for
	// 255-byte names at the wildcard cap: 0.01 ms of bracket classes,
	// 0.1 ms of star chunks or 2,047 rules of "*z", 0.15 ms of 128 files
	// of "*z", 0.2 to 0.56 ms of 64 files of two-word names, 0.58 ms of a
	// chain of 128 nested files of one anchored wildcard each (12 to 21 ms
	// before #388). The scan deadline still ends the walk. Real ignore
	// files hold tens to a few hundred short patterns; GitHub's
	// VisualStudio template is 1,792 units, so 8 Ki units fit it beside
	// dozens of per-package files, but past about 128 ignore files that
	// hold any wildcard (a word each) nothing is proven. A repository
	// past any cap proves nothing (CapExceeded), so every file is read
	// (fail safe) and every report names the cap.
	MaxIgnoreRules         = 2048
	MaxIgnoreSegments      = 8192
	MaxIgnorePatternBytes  = 64 << 10
	MaxIgnoreWildcardUnits = 8 << 10
	MaxIgnoreNameBytes     = 256
)

// The caps on ignore patterns a walk can go past, as CapExceeded names
// them.
const (
	CapIgnoreRules = "ignore_rules"
	CapIgnoreNames = "ignore_names"
	CapIgnoreBytes = "ignore_bytes"
	// CapIgnoreWildcardUnits is past MaxIgnoreWildcardUnits. The string
	// still says bytes, as before #388 counted units: it is the JSON v1
	// value of coverage.vendor_not_proven and does not change.
	CapIgnoreWildcardUnits = "ignore_wildcard_bytes"
	CapIgnoreNameBytes     = "ignore_name_bytes"
	// CapIgnoreUnsupported: a pattern creep cannot match exactly as git
	// does (repofile.IgnoreSize.Unsupported). Matching it as nothing could
	// lose a git negation and prove vendor git does not ignore, so nothing
	// is proven (v0.6 tester review).
	CapIgnoreUnsupported = "ignore_unsupported_pattern"
	// CapIgnoreUnreadable: an ignore file that exists but cannot be read
	// whole without following a link (over MaxIgnoreBytes, a link, a
	// junction, not a regular file or unreadable). Its patterns are
	// unknown, and git reads a large file whole and refuses a linked
	// .gitignore, so nothing is proven (v0.6 release pentest).
	CapIgnoreUnreadable = "ignore_file_unreadable"
)

// exceededCap names the first cap n goes past, "" for none.
func exceededCap(n repofile.IgnoreSize) string {
	switch {
	case n.Rules > MaxIgnoreRules:
		return CapIgnoreRules
	case n.Names > MaxIgnoreSegments:
		return CapIgnoreNames
	case n.Bytes > MaxIgnorePatternBytes:
		return CapIgnoreBytes
	case n.WildcardUnits > MaxIgnoreWildcardUnits:
		return CapIgnoreWildcardUnits
	case n.LongestName > MaxIgnoreNameBytes:
		return CapIgnoreNameBytes
	case n.Unsupported > 0:
		return CapIgnoreUnsupported
	}
	return ""
}
