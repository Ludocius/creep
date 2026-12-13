package cli

import (
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/Ludocius/creep/internal/config"
	"github.com/Ludocius/creep/internal/planner"
	"github.com/Ludocius/creep/internal/report"
)

// budgetRoom is what a tier's plan needs past budget.max_tokens: the sinks
// only the token budget left out (the tier's step cap still bounds them)
// and the tokens the planner needs to plan them all.
type budgetRoom struct {
	unplanned  int // sinks a plan with no token limit adds
	stepTokens int // what each planned sink reserves, every sample included
	planTokens int // tokens a plan of every one of them needs
}

// roomFor plans the tier again with no token limit, on a copy of the
// findings, when the first plan left sinks out for budget. The planner
// gets the same IDs and enums as in the scan (invariant 3).
func roomFor(rs repoScan, ptier planner.Tier, b planner.Budget, plan planner.Plan, findings []report.Finding) (budgetRoom, error) {
	if !slices.ContainsFunc(plan.Skipped, func(s planner.Skipped) bool { return s.Reason == planner.SkipBudget }) {
		return budgetRoom{}, nil
	}
	b.Tokens = math.MaxUint32
	full, err := planSinks(rs, ptier, b, slices.Clone(findings), nil)
	if err != nil {
		return budgetRoom{}, fmt.Errorf("plan without a token limit: %w", err)
	}
	step := int(b.StepTokens)
	return budgetRoom{
		unplanned:  len(full.Hypotheses) - len(plan.Hypotheses),
		stepTokens: step,
		planTokens: len(full.Hypotheses) * step,
	}, nil
}

// budgetFit is the least budget.max_calls, budget.max_tokens and
// budget.max_seconds a tier needs to send every request counted plus the
// reader calls of the sinks the token budget left out. The calls are a
// lower bound (boundNote), so these values are too.
type budgetFit struct {
	calls   int
	tokens  int
	seconds int
}

func (est *estimateRun) fit(t tierEstimate, r requestMeasure) budgetFit {
	calls := r.live() + t.room.unplanned*max(est.opts.stability, 1)
	// The gateway reserves for every call; the planner plans a sink only
	// when max_tokens pays for every planned step: both must fit.
	tokens := max(r.reserve+t.room.unplanned*t.room.stepTokens, t.room.planTokens)
	return budgetFit{calls: calls, tokens: tokens, seconds: calls * callSeconds}
}

// scanLessAdvice is the other way to finish: a smaller scan, which needs
// no larger budget and suits a repository past the tier's step cap.
const scanLessAdvice = "or scan less: run creep from a subdirectory (its own creep.yaml applies), or scan with --changed"

// fitAdvice names each budget key the tier needs raised and the least value
// that fits, then where to set it; nil when every limit fits. A need equal
// to its limit fits: the gateway refuses only past it (#473).
func fitAdvice(f budgetFit, b config.Budget) []string {
	var keys []string
	if b.MaxCalls > 0 && f.calls > b.MaxCalls {
		keys = append(keys, fmt.Sprintf("budget.max_calls: %d (now %d)", f.calls, b.MaxCalls))
	}
	if b.MaxTokens > 0 && f.tokens > b.MaxTokens {
		keys = append(keys, fmt.Sprintf("budget.max_tokens: %d (now %d)", f.tokens, b.MaxTokens))
	}
	if b.MaxSeconds > 0 && f.seconds > b.MaxSeconds {
		keys = append(keys, secondsAdvice(f.seconds, b.MaxSeconds))
	}
	if len(keys) == 0 {
		return nil
	}
	return []string{
		"to finish, set at least " + strings.Join(keys, ", ") +
			" in your user file (~/.creep/config.yaml) or the policy; the repository's creep.yaml can only lower them. These are lower bounds: leave room for retries",
		scanLessAdvice,
	}
}

// secondsAdvice names the deadline a tier needs at callSeconds per call,
// or says that even the largest budget.max_seconds is too short.
func secondsAdvice(need, now int) string {
	if need > config.MaxScanSeconds {
		return fmt.Sprintf("budget.max_seconds: %d at %ds per call, past its maximum %d, so scan less (now %d)", need, callSeconds, config.MaxScanSeconds, now)
	}
	return fmt.Sprintf("budget.max_seconds: %d at %ds per call (now %d)", need, callSeconds, now)
}

// stepCapAdvice says that no budget reaches the sinks past the tier's
// step cap, and what does.
func stepCapAdvice(n int) string {
	return fmt.Sprintf("%d sinks are past the tier's step cap, which no budget raises: %s", n, strings.TrimPrefix(scanLessAdvice, "or "))
}
