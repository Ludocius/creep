package cli

import (
	"fmt"
	"io"
	"strings"

	"github.com/Ludocius/creep/internal/config"
	"github.com/Ludocius/creep/internal/report"
)

const (
	keyMaxCalls   = "budget.max_calls"
	keyMaxTokens  = "budget.max_tokens"
	keyMaxSeconds = "budget.max_seconds"
)

// budgetLimits is the run's budget and which of its keys the repository's
// creep.yaml set: raising one of those in the user file does nothing, so
// guidance must say so (#473).
type budgetLimits struct {
	config.Budget
	fromProject map[string]bool
}

func newBudgetLimits(r *config.Resolved) budgetLimits {
	l := budgetLimits{Budget: r.Config.Budget, fromProject: map[string]bool{}}
	for _, k := range []string{keyMaxCalls, keyMaxTokens, keyMaxSeconds} {
		l.fromProject[k] = r.FromProject(k)
	}
	return l
}

// projectNote names the keys among keys that the repository's creep.yaml
// lowered and how to lift them; "" when it lowered none.
func (l budgetLimits) projectNote(keys []string) string {
	var lowered []string
	for _, k := range keys {
		if l.fromProject[k] {
			lowered = append(lowered, k)
		}
	}
	if len(lowered) == 0 {
		return ""
	}
	return fmt.Sprintf("the repository's creep.yaml lowered %s, so neither the user file nor the policy's defaults raise it (both apply before creep.yaml): raise it in that creep.yaml, or pass --config <file> with your own settings, which replaces it", strings.Join(lowered, " and "))
}

// printIncomplete prints the incomplete mark and, when the run stopped
// for its budget or the tier's step cap, what to change (#473).
func printIncomplete(w io.Writer, rep *report.Report, l budgetLimits) {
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
func incompleteHint(reason string, l budgetLimits) string {
	switch reason {
	case reasonPlanBudget:
		hint := fmt.Sprintf("the run ran out of %s (%d), %s (%d) or %s (%d); creep estimate prints the values this repository needs. Raise them in your user file (~/.creep/config.yaml) or the policy (the repository's creep.yaml can only lower them), %s",
			keyMaxCalls, l.MaxCalls, keyMaxTokens, l.MaxTokens, keyMaxSeconds, l.MaxSeconds, scanLessAdvice)
		if note := l.projectNote([]string{keyMaxCalls, keyMaxTokens, keyMaxSeconds}); note != "" {
			hint += "\n" + note
		}
		return hint
	case reasonStepCap:
		return "the tier's step cap stopped the plan, and no budget raises it: run creep from a subdirectory (its own creep.yaml applies), or scan with --changed"
	}
	return ""
}
