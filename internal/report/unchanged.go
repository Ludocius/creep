package report

import "fmt"

// Unchanged files (outside a --changed list, #26) can outnumber every other
// not-evaluated file by thousands, so every format but JSON counts them and
// lists the rest by path (#573, #828). JSON keeps each path.

// SplitUnchanged parts the not-evaluated entries a format lists one by one
// from the unchanged ones it only counts. Order is kept, and listed is
// never nil, so it encodes as an empty JSON array.
func SplitUnchanged(files []NotEvaluated) (listed []NotEvaluated, unchanged int) {
	listed = []NotEvaluated{}
	for _, f := range files {
		if f.Reason == SkipUnchanged {
			unchanged++
			continue
		}
		listed = append(listed, f)
	}
	return listed, unchanged
}

// UnchangedText is the one line that stands for n unchanged files, such as
// "unchanged: 999 files outside --changed", or "" for none. It holds a
// count only, never a path.
func UnchangedText(n int) string {
	if n == 0 {
		return ""
	}
	return fmt.Sprintf("%s: %s outside --changed", SkipUnchanged, plural(n, "file", "files"))
}

// unchangedNote is UnchangedText for a report file, which says where the
// paths are.
func unchangedNote(n int) string {
	if n == 0 {
		return ""
	}
	return UnchangedText(n) + "; only the JSON report lists their paths"
}

// ShownAs says how a format but JSON shows the not-evaluated entries:
// "listed", or "listed or counted" once unchanged ones are only counted.
func ShownAs(files []NotEvaluated) string {
	if _, unchanged := SplitUnchanged(files); unchanged > 0 {
		return "listed or counted"
	}
	return "listed"
}

// CountGaps counts the entries that are real gaps, not left out by design.
func CountGaps(files []NotEvaluated) int {
	n := 0
	for _, f := range files {
		if !f.Reason.ByDesign() {
			n++
		}
	}
	return n
}

// notEvaluatedSentence opens the Not evaluated section of Markdown and
// HTML. It counts the real gaps apart from what was left out by design, so
// a few files cut short never hide in a large count.
func notEvaluatedSentence(files []NotEvaluated) string {
	const warning = "; do not read this report as covering them."
	gaps, byDesign := CountGaps(files), ByDesignSummary(files)
	if gaps == 0 {
		return byDesign + warning
	}
	text := plural(gaps, "file was", "files were") + " not evaluated in full"
	if byDesign != "" {
		text += ", and " + byDesign
	}
	return text + warning
}

// sarifCoverage is Coverage in SARIF's run properties: not_evaluated lists
// every entry but the unchanged ones, which unchanged_files counts.
type sarifCoverage struct {
	Coverage
	UnchangedFiles int `json:"unchanged_files,omitempty"`
}

func sarifCoverageOf(c Coverage) sarifCoverage {
	out := sarifCoverage{Coverage: c}
	out.NotEvaluated, out.UnchangedFiles = SplitUnchanged(c.NotEvaluated)
	return out
}

// notEvaluatedNotifications is one SARIF notification per listed entry, at
// its path, then one that counts the unchanged files.
func notEvaluatedNotifications(files []NotEvaluated) []sarifNotification {
	listed, unchanged := SplitUnchanged(files)
	out := make([]sarifNotification, 0, len(listed)+1)
	for _, n := range listed {
		what := "file not evaluated: "
		if n.Reason == SkipVendorTree {
			what = "directory not walked: " // a whole tree listed once (ADR 0043)
		}
		out = append(out, sarifNotification{
			Descriptor: sarifDescriptor{ID: "creep/not-evaluated/" + string(n.Reason)},
			Level:      "warning",
			Message:    sarifMessage{Text: what + string(n.Reason)},
			Locations:  []sarifLocation{fileLocation(n.Path, 0)},
		})
	}
	if unchanged > 0 {
		out = append(out, sarifNotification{
			Descriptor: sarifDescriptor{ID: "creep/not-evaluated/" + string(SkipUnchanged)},
			Level:      "warning",
			Message:    sarifMessage{Text: "files not evaluated: " + unchangedNote(unchanged)},
		})
	}
	return out
}
