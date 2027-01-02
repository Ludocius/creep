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
func needsReviewIntro(review []Finding) string {
	n := len(review)
	count := fmt.Sprintf("%d sinks were", n)
	if n == 1 {
		count = "1 sink was"
	}
	return count + " read by the model without a verdict: check each by hand. " +
		"Not evaluated is never clean; cited lines are the ones the model pointed at, if any." + noRequestNote(review)
}

// noRequestNote says why code with no request handler, such as a library,
// gets many undecided sinks (#843); empty when none is in such code.
func noRequestNote(review []Finding) string {
	n := 0
	for _, f := range review {
		if f.NoRequest && f.Reason == ReasonInconclusive {
			n++
		}
	}
	if n == 0 {
		return ""
	}
	are := "are"
	if n == 1 {
		are = "is"
	}
	return fmt.Sprintf(" %d of them %s in code with no request handler creep could see, such as a library or a command-line tool: "+
		"whether an attacker controls the value depends on who calls it, and that code was not shown to the model. "+
		"Check that callers pass only values they trust.", n, are)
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

// trustedNote says how many sinks the model discarded in code with no
// request handler, and what it was told to trust there (ADR 0051): the
// discards to doubt first when somebody else supplies those values. Empty
// when there is none.
func trustedNote(findings []Finding) string {
	n := 0
	for _, f := range findings {
		if f.NoRequest && f.Status == StatusDiscarded {
			n++
		}
	}
	if n == 0 {
		return ""
	}
	count := fmt.Sprintf("%d sinks were", n)
	if n == 1 {
		count = "1 sink was"
	}
	return count + " discarded in code with no request handler creep could see. There the model was told to trust what the person who runs the program " +
		"supplies (options, arguments, environment variables) and the program's own package and settings. " +
		"If somebody else can supply those values, check the discarded sinks by hand."
}

// writeNeedsReview is the Markdown section; nothing when no finding needs
// review and none was discarded on trust.
func writeNeedsReview(w io.Writer, findings []Finding) {
	review, trusted := NeedsReview(findings), trustedNote(findings)
	if len(review) == 0 && trusted == "" {
		return
	}
	fmt.Fprint(w, "## Needs manual review\n\n")
	if trusted != "" {
		fmt.Fprintf(w, "%s\n\n", trusted)
	}
	if len(review) == 0 {
		return
	}
	fmt.Fprintf(w, "%s\n\n| ID | Class | Location | Reason | Cited lines |\n|---|---|---|---|---|\n", needsReviewIntro(review))
	for _, f := range review {
		fmt.Fprintf(w, "| %s | %s | %s | %s | %s |\n", codeSpan(f.ID), codeSpan(f.Class), codeSpan(locationText(f)),
			statusText(f.Reason), citedLines(f.Evidence))
	}
	fmt.Fprint(w, "\n")
}

// htmlNeedsReviewSection is the HTML section; empty, and so left out, when
// no finding needs review and none was discarded on trust.
func htmlNeedsReviewSection(findings []Finding) htmlSection {
	review, trusted := NeedsReview(findings), trustedNote(findings)
	if len(review) == 0 && trusted == "" {
		return htmlSection{}
	}
	s := htmlSection{Heading: "Needs manual review"}
	if trusted != "" {
		s.Before = append(s.Before, htmlPara{Text: trusted})
	}
	if len(review) == 0 {
		return s
	}
	s.Before = append(s.Before, htmlPara{Text: needsReviewIntro(review)})
	t := &htmlTable{Head: []string{"ID", "Class", "Location", "Reason", "Cited lines"}}
	for _, f := range review {
		t.Rows = append(t.Rows, []htmlCell{code(f.ID), code(f.Class), code(locationText(f)), enumCell(f.Reason), {Text: citedLines(f.Evidence)}})
	}
	s.Table = t
	return s
}
