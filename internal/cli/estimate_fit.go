package cli

import (
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/Ludocius/creep/internal/calibrate"
	"github.com/Ludocius/creep/internal/config"
	"github.com/Ludocius/creep/internal/gateway"
	"github.com/Ludocius/creep/internal/planner"
	"github.com/Ludocius/creep/internal/reader"
	"github.com/Ludocius/creep/internal/report"
)

// budgetRoom is what a tier's plan needs past budget.max_tokens: the sinks
// only the token budget left out (the tier's step cap still bounds them),
// the tokens the planner needs to plan them all, and the sinks past the
// step cap, which no budget reaches.
type budgetRoom struct {
	unplanned  int // sinks a plan with no token limit adds
	stepTokens int // the planner's step cost per sink: an estimate of what it settles to, every sample included
	planTokens int // tokens a plan of every one of them needs
	planSteps  int // steps in that plan, planned and unplanned
	pastCap    int // sinks past the tier's step cap with no token limit
}

// roomFor plans the tier again with no token or call limit (leftBudget
// folds the calls into Tokens), on a copy of the
// findings, when the first plan left sinks out for budget: the planner
// marks the sinks past the step cap budget when tokens run out first, so
// only that plan counts them. The planner gets the same IDs and enums as
// in the scan (invariant 3).
func roomFor(rs repoScan, ptier planner.Tier, b planner.Budget, plan planner.Plan, findings []report.Finding) (budgetRoom, error) {
	if skippedFor(plan, planner.SkipBudget) == 0 {
		return budgetRoom{pastCap: skippedFor(plan, planner.SkipStepCap)}, nil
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
		planSteps:  len(full.Hypotheses),
		pastCap:    skippedFor(full, planner.SkipStepCap),
	}, nil
}

func skippedFor(plan planner.Plan, reason planner.SkipReason) int {
	n := 0
	for _, s := range plan.Skipped {
		if s.Reason == reason {
			n++
		}
	}
	return n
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
	samples := min(max(est.opts.stability, 1), maxStability)
	// The planner plans a sink only when what is left after the calls
	// before the plan pays for every planned step, cached reader calls
	// included (#544), so the calls before the plan plus every step must
	// fit too.
	calls := max(r.live()+t.room.unplanned*samples, t.prePlan.live()+t.room.planSteps*samples)
	// The gateway must admit every call at what the earlier ones settled
	// to, and the planner plans a sink only when what max_tokens has left
	// pays for every planned step: both must fit (#520). A call is admitted only while its
	// whole reservation fits, so both keep room for the largest gap
	// between one call's reservation and what it settles to, an unplanned
	// worst-slice reader call included, which may come last.
	headroom := r.headroom
	if t.room.unplanned > 0 {
		headroom = max(headroom, readerHeadroom(t.tier, est.pricing()))
	}
	tokens := max(r.settled+headroom+t.room.unplanned*t.room.stepTokens, t.prePlan.settled+t.room.planTokens+headroom)
	return budgetFit{calls: calls, tokens: tokens, seconds: calls * callSeconds}
}

// readerHeadroom is what a worst-slice reader call at tier reserves past
// what it settles to: its prompt and slice bytes counted as tokens, less
// the same bytes at the gateway's ratio; none for a model CLI charged the
// bound, whose reservation is its charge (#488). One call is admitted at a
// time, so
// --stability samples need it once, not once each.
func readerHeadroom(tier calibrate.Tier, pricing gateway.Pricing) int {
	rtier, err := readerTier(tier)
	if err != nil {
		return 0
	}
	call, err := reader.CallTokens(rtier)
	if err != nil {
		return 0
	}
	return gateway.ReservedTokens(pricing, call+replyTokens) - gateway.CallTokens(pricing, call, replyTokens)
}

// scanLessAdvice is the other way to finish: a smaller scan, which needs
// no larger budget and suits a repository past the tier's step cap.
const scanLessAdvice = "or scan less: run creep from a subdirectory (its own creep.yaml applies), or scan with --changed"

// fitAdvice names each budget key the tier needs raised and the least value
// that fits, then where to set it; nil when every limit fits. A need equal
// to its limit fits: the gateway refuses only past it (#473).
func fitAdvice(f budgetFit, l budgetLimits) []string {
	out := raiseAdvice("over budget, the scan stops early (budget, exit 4); to finish", f, l)
	if out == nil {
		return nil
	}
	return append(out, scanLessAdvice)
}

// depthAdvice is fitAdvice for the budget at which tier L reads every
// sink at its own prompt and slice (#545, #577): the same keys, values
// and where to set them, without the stop, which a run at tier M's step
// does not make.
func depthAdvice(f budgetFit, l budgetLimits) []string {
	return raiseAdvice("to read every sink at tier L's own prompt and slice (#545)", f, l)
}

// raiseAdvice is why, then each key whose need passes its set limit with
// the least value that fits and its value now, then where to set them;
// nil when every limit fits. An unset limit (0) caps nothing, so it needs
// no raise.
func raiseAdvice(why string, f budgetFit, l budgetLimits) []string {
	var keys, over []string
	add := func(key, text string) {
		keys = append(keys, key)
		over = append(over, text)
	}
	b := l.Budget
	if b.MaxCalls > 0 && f.calls > b.MaxCalls {
		add(keyMaxCalls, fmt.Sprintf("%s: %d (now %d)", keyMaxCalls, f.calls, b.MaxCalls))
	}
	if b.MaxTokens > 0 && f.tokens > b.MaxTokens {
		add(keyMaxTokens, fmt.Sprintf("%s: %d (now %d)", keyMaxTokens, f.tokens, b.MaxTokens))
	}
	if b.MaxSeconds > 0 && f.seconds > b.MaxSeconds {
		add(keyMaxSeconds, secondsAdvice(f.seconds, b.MaxSeconds))
	}
	if len(over) == 0 {
		return nil
	}
	out := []string{why + ", set at least " + strings.Join(over, ", ") +
		" in your user file (~/.creep/config.yaml) or the policy; the repository's creep.yaml can only lower them. These are lower bounds: leave room for retries"}
	if note := l.projectNote(keys); note != "" {
		out = append(out, note)
	}
	return out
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
