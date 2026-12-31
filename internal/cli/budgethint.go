package cli

import (
	"fmt"
	"io"

	"github.com/Ludocius/creep/internal/config"
	"github.com/Ludocius/creep/internal/estimate"
	"github.com/Ludocius/creep/internal/report"
)

// printIncomplete prints the incomplete mark and, when the run stopped
// for its budget or the tier's step cap, what to change (#473).
func printIncomplete(w io.Writer, rep *report.Report, l estimate.Limits) {
	if !rep.Run.Incomplete {
		return
	}
	fmt.Fprintln(w, incompleteMark(rep))
	if hint := incompleteHint(rep.Run.Reason, l); hint != "" {
		fmt.Fprintln(w, hint)
	}
}

// incompleteHint names the settings behind a budget or step cap stop, with
// their values, and where to change them; "" for any other reason. The
// reason is matched against fixed IDs and never printed from here.
func incompleteHint(reason string, l estimate.Limits) string {
	switch reason {
	case reasonPlanBudget:
		hint := fmt.Sprintf("the run ran out of %s (%d), %s (%d) or %s (%d); creep estimate prints the values this repository needs. Raise them in your user file (~/.creep/config.yaml) or the policy (the repository's creep.yaml can only lower them), %s",
			config.KeyMaxCalls, l.MaxCalls, config.KeyMaxTokens, l.MaxTokens, config.KeyMaxSeconds, l.MaxSeconds, estimate.ScanLessAdvice)
		if note := l.ProjectNote([]string{config.KeyMaxCalls, config.KeyMaxTokens, config.KeyMaxSeconds}); note != "" {
			hint += "\n" + note
		}
		return hint
	case reasonStepCap:
		return "the tier's step cap stopped the plan, and no budget raises it: run creep from a subdirectory (its own creep.yaml applies), or scan with --changed"
	}
	return ""
}

// incompleteMark states the reason and counts the gaps apart from what was
// left out by design, which never makes a run incomplete (#209).
func incompleteMark(rep *report.Report) string {
	gaps, byDesign := gapCounts(rep)
	return fmt.Sprintf("INCOMPLETE RUN (reason %s): %d not evaluated or partial, %d left out by design; this is not a clean result",
		rep.Run.Reason, gaps, byDesign)
}

// gapCounts counts the gaps (files and sinks not evaluated, verdicts from
// partial slices) and what was left out by design (vendor, generated and
// minified files, tier S's low-risk skips).
func gapCounts(rep *report.Report) (gaps, byDesign int) {
	for _, g := range rep.Coverage.NotEvaluated {
		if g.Reason.ByDesign() {
			byDesign++
		} else {
			gaps++
		}
	}
	for _, f := range rep.Findings {
		switch {
		case findingGap(f) != "":
			gaps++
		case f.Status == report.StatusNotEvaluated:
			byDesign++
		}
	}
	return gaps, byDesign
}
