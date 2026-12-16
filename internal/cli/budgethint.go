package cli

import (
	"fmt"
	"io"

	"github.com/Ludocius/creep/internal/estimate"
	"github.com/Ludocius/creep/internal/report"
)

// The budget keys, as estimate's advice names them.
const (
	keyMaxCalls   = estimate.KeyMaxCalls
	keyMaxTokens  = estimate.KeyMaxTokens
	keyMaxSeconds = estimate.KeyMaxSeconds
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
			keyMaxCalls, l.MaxCalls, keyMaxTokens, l.MaxTokens, keyMaxSeconds, l.MaxSeconds, estimate.ScanLessAdvice)
		if note := l.ProjectNote([]string{keyMaxCalls, keyMaxTokens, keyMaxSeconds}); note != "" {
			hint += "\n" + note
		}
		return hint
	case reasonStepCap:
		return "the tier's step cap stopped the plan, and no budget raises it: run creep from a subdirectory (its own creep.yaml applies), or scan with --changed"
	}
	return ""
}
