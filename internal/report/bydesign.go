package report

import (
	"fmt"
	"strings"
)

// byDesignOrder fixes the order reasons are counted in, so every format
// prints the same summary for the same files.
var byDesignOrder = []SkipReason{SkipVendor, SkipVendorTree, SkipGenerated, SkipMinified, SkipNotCode, SkipBinary, SkipUnchanged}

// ByDesign reports whether a file listed with reason r was left out on
// purpose (ADR 0009): it stays listed, but it is not a gap that makes the
// run incomplete. An unchanged file is outside the scope the operator chose
// with --changed (#26); a not_code or binary file holds no text discovery
// could read (#366); a vendor_tree entry is a whole installed tree (ADR 0043). Every other reason is a gap.
func (r SkipReason) ByDesign() bool {
	switch r {
	case SkipVendor, SkipVendorTree, SkipGenerated, SkipMinified, SkipNotCode, SkipBinary, SkipUnchanged:
		return true
	}
	return false
}

// ByDesignSummary counts the entries left out by design, such as "3 files
// left out by design (vendor 2, generated 1)" or "2 files and 1 directory
// left out by design (vendor_tree 1, generated 2)", or returns "" when there is
// none. Every format prints it beside the class coverage, so a covered
// class never reads as covering those files (#213). It holds only counts
// and reason IDs, never a path.
func ByDesignSummary(files []NotEvaluated) string {
	counts := map[SkipReason]int{}
	var left []NotEvaluated
	for _, f := range files {
		if f.Reason.ByDesign() {
			counts[f.Reason]++
			left = append(left, f)
		}
	}
	if len(left) == 0 {
		return ""
	}
	parts := make([]string, 0, len(byDesignOrder))
	for _, r := range byDesignOrder {
		if counts[r] > 0 {
			parts = append(parts, fmt.Sprintf("%s %d", r, counts[r]))
		}
	}
	return fmt.Sprintf("%s left out by design (%s)", EntryCount(left), strings.Join(parts, ", "))
}

// EntryCount counts not-evaluated entries in words, such as "3 files",
// "1 file" or "2 files and 1 directory": a vendor_tree entry is a whole
// directory listed once (ADR 0043), so it is never counted as a file.
func EntryCount(entries []NotEvaluated) string {
	dirs := 0
	for _, e := range entries {
		if e.Reason == SkipVendorTree {
			dirs++
		}
	}
	files := len(entries) - dirs
	switch {
	case dirs == 0:
		return plural(files, "file", "files")
	case files == 0:
		return plural(dirs, "directory", "directories")
	}
	return plural(files, "file", "files") + " and " + plural(dirs, "directory", "directories")
}
