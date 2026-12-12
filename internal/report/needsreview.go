package report

import (
	"fmt"
	"io"
	"strings"
)

// The reasons of a not-evaluated finding the model read but did not decide:
// it answered inconclusive, or its answer was refused as invalid output.
// The scan sets them (internal/cli); the report only reads them.
const (
	ReasonInconclusive  = "inconclusive"
	ReasonInvalidOutput = "invalid_output"
)

// NeedsReview returns, in report order, the not-evaluated findings the
// model read without reaching a verdict. They are mixed with the run's
// other not-evaluated sinks in Findings; Markdown and HTML list them again
// on their own so a reviewer can check each by hand (#480).
func NeedsReview(findings []Finding) []Finding {
	var out []Finding
	for _, f := range findings {
		if f.Status == StatusNotEvaluated && (f.Reason == ReasonInconclusive || f.Reason == ReasonInvalidOutput) {
			out = append(out, f)
		}
	}
	return out
}

// needsReviewIntro says what the section holds and that it is no clean
// result; Markdown and HTML print the same sentence.
func needsReviewIntro(n int) string {
	count := fmt.Sprintf("%d sinks were", n)
	if n == 1 {
		count = "1 sink was"
	}
	return count + " read by the model without a verdict: check each by hand. " +
		"Not evaluated is never clean; cited lines are the ones the model pointed at, if any."
}

// citedLines prints evidence ranges as "7-9, 11"; "none" without any.
func citedLines(rs []LineRange) string {
	if len(rs) == 0 {
		return "none"
	}
	out := make([]string, len(rs))
	for i, r := range rs {
		out[i] = fmt.Sprintf("%d-%d", r.Start, r.End)
		if r.Start == r.End {
			out[i] = fmt.Sprint(r.Start)
		}
	}
	return strings.Join(out, ", ")
}

// writeNeedsReview is the Markdown section; nothing when no finding needs
// review.
func writeNeedsReview(w io.Writer, findings []Finding) {
	review := NeedsReview(findings)
	if len(review) == 0 {
		return
	}
	fmt.Fprintf(w, "## Needs manual review\n\n%s\n\n| ID | Class | Location | Reason | Cited lines |\n|---|---|---|---|---|\n", needsReviewIntro(len(review)))
	for _, f := range review {
		fmt.Fprintf(w, "| %s | %s | %s | %s | %s |\n", codeSpan(f.ID), codeSpan(f.Class), codeSpan(locationText(f)),
			statusText(f.Reason), citedLines(f.Evidence))
	}
	fmt.Fprint(w, "\n")
}

// htmlNeedsReviewSection is the HTML section; empty, and so left out, when
// no finding needs review.
func htmlNeedsReviewSection(findings []Finding) htmlSection {
	review := NeedsReview(findings)
	if len(review) == 0 {
		return htmlSection{}
	}
	t := &htmlTable{Head: []string{"ID", "Class", "Location", "Reason", "Cited lines"}}
	for _, f := range review {
		t.Rows = append(t.Rows, []htmlCell{code(f.ID), code(f.Class), code(locationText(f)), enumCell(f.Reason), {Text: citedLines(f.Evidence)}})
	}
	return htmlSection{Heading: "Needs manual review", Before: []htmlPara{{Text: needsReviewIntro(len(review))}}, Table: t}
}
