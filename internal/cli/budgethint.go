package cli

import (
	"fmt"
	"io"

	"github.com/Ludocius/creep/internal/config"
	"github.com/Ludocius/creep/internal/report"
)

// printIncomplete prints the incomplete mark and, when the run stopped
// for its budget or the tier's step cap, what to change (#473).
func printIncomplete(w io.Writer, rep *report.Report, b config.Budget) {
	if !rep.Run.Incomplete {
		return
	}
	fmt.Fprintln(w, incompleteMark(rep))
	if hint := incompleteHint(rep.Run.Reason, b); hint != "" {
		fmt.Fprintln(w, hint)
	}
}

// incompleteHint names the settings behind a budget or step cap stop, with
// their values, and where to change them; "" for any other reason. The
// reason is matched against fixed IDs and never printed from here.
func incompleteHint(reason string, b config.Budget) string {
	switch reason {
	case reasonPlanBudget:
		return fmt.Sprintf("the run ran out of budget.max_calls (%d), budget.max_tokens (%d) or budget.max_seconds (%d); creep estimate prints the values this repository needs. Raise them in your user file (~/.creep/config.yaml) or the policy (the repository's creep.yaml can only lower them), %s",
			b.MaxCalls, b.MaxTokens, b.MaxSeconds, scanLessAdvice)
	case reasonStepCap:
		return "the tier's step cap stopped the plan, and no budget raises it: run creep from a subdirectory (its own creep.yaml applies), or scan with --changed"
	}
	return ""
}
