package cli

import (
	"strconv"
	"strings"

	"github.com/Ludocius/creep/internal/estimate"
	"github.com/Ludocius/creep/internal/planner"
	"github.com/Ludocius/creep/internal/state"
)

// budgetLeft is what the run's budget has left when it plans: tokens and
// calls, both counts (invariant 3).
type budgetLeft struct {
	tokens, calls int
}

// leftBudget caps the plan at what the run has left (#544): the tokens
// calibration, discovery and a resumed run's log did not spend, and the
// steps the calls left pay for at one call per --stability sample. The cap
// on calls is folded into Tokens, so the planner keeps one budget and its
// plan holds at most min(tokens / StepTokens, calls / samples) steps. It
// only lowers: nothing left plans nothing, and the scan ends incomplete
// for budget. A zero step stays zero (planner.Build refuses it).
func leftBudget(b planner.Budget, left budgetLeft, samples int) planner.Budget {
	if b.StepTokens == 0 {
		return b
	}
	step := uint64(b.StepTokens)
	steps := uint64(max(left.calls, 0)) / uint64(min(max(samples, 1), maxStability)) //nolint:gosec // G115: non-negative by max
	steps = min(steps, uint64(b.Tokens)/step, uint64(max(left.tokens, 0))/step)      //nolint:gosec // G115: non-negative by max
	b.Tokens = uint32(steps * step)                                                  //nolint:gosec // G115: at most b.Tokens
	return b
}

// planLeft is what the budget had left when the run planned. A scan reads
// it from the gateway (the configured limits for a link with no gateway
// budget) and records it, so a resumed run, whose gateway is already
// charged with the reader calls it will serve from recordings, plans what
// the run planned. A recorded value never passes the configured limits.
func (s *session) planLeft() (budgetLeft, error) {
	limit := budgetLeft{tokens: s.cfg.Budget.MaxTokens, calls: s.cfg.Budget.MaxCalls}
	if v, ok := s.resume.finished.Step(state.StepPlan); ok {
		left, ok := parsePlanStep(v)
		if !ok {
			return budgetLeft{}, s.refuse(errPlanStep)
		}
		return budgetLeft{tokens: min(left.tokens, limit.tokens), calls: min(left.calls, limit.calls)}, nil
	}
	left := limit
	if s.link.left != nil {
		left.tokens, left.calls = s.link.left()
	}
	if err := s.record(state.StepPlan + strconv.Itoa(left.tokens) + ":" + strconv.Itoa(left.calls)); err != nil {
		return budgetLeft{}, err
	}
	return left, nil
}

// leftAfter is what the configured budget has left once the uncached
// requests counted before the plan settle, so estimate plans as the scan
// does. Below zero plans nothing (leftBudget).
func (est *estimateRun) leftAfter(pre estimate.Measure) budgetLeft {
	return budgetLeft{tokens: est.cfg.Budget.MaxTokens - pre.Settled, calls: est.cfg.Budget.MaxCalls - pre.Live()}
}

// errPlanStep refuses a resume whose recorded plan step is not two counts.
var errPlanStep = &resumeRefusal{why: "the run state's plan step is damaged; nothing new was sent; start a new run with creep scan"}

// parsePlanStep reads a recorded plan step's tokens and calls, each at
// most 2^31-1 as the gateway's limits are.
func parsePlanStep(v string) (budgetLeft, bool) {
	t, c, ok := strings.Cut(v, ":")
	tokens, terr := strconv.ParseUint(t, 10, 31)
	calls, cerr := strconv.ParseUint(c, 10, 31)
	if !ok || terr != nil || cerr != nil {
		return budgetLeft{}, false
	}
	return budgetLeft{tokens: int(tokens), calls: int(calls)}, true
}
