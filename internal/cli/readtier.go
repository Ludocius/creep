package cli

import (
	"fmt"
	"math"

	"github.com/Ludocius/creep/internal/calibrate"
	"github.com/Ludocius/creep/internal/gateway"
	"github.com/Ludocius/creep/internal/planner"
	"github.com/Ludocius/creep/internal/reader"
)

// planStep is what a scan plans and reads with at the calibrated tier.
type planStep struct {
	ptier  planner.Tier
	rtier  reader.Tier
	budget planner.Budget // the plan's: what the run has left at rtier's step cost
	depth  planner.Budget // at the calibrated tier's own reader tier, for estimate's advice
	// shallow is set when tier L reads at tier M's step; own is then what
	// tier L's own step plans.
	shallow bool
	own     int
}

// choosePlanStep prices the plan's steps at the calibrated tier's reader
// tier, as planBudget and leftBudget do. Tier L alone may read with tier
// M's prompt and slice instead (#545): when what the run has left plans
// fewer of the scan's sinks at tier L's step cost than tier M would plan,
// as happens with --stability 2 or more once calibration and discovery
// spent more than a tier L step per call left, L keeps its planner tier
// and step cap and reads at tier M's cost, so it plans at least as many
// sinks as M. The choice comes from tier enums and the planner's counts,
// so the planner still gets only IDs, enums, booleans and bounded numbers
// (invariant 3), and every sample asks the same request (ADR 0024).
func choosePlanStep(rs repoScan, tier calibrate.Tier, maxTokens int, left budgetLeft, samples int, hinted bool, pricing gateway.Pricing) (planStep, error) {
	ptier, rtier, err := planReadTiers(tier)
	if err != nil {
		return planStep{}, err
	}
	at := func(r reader.Tier) planner.Budget {
		return leftBudget(hintedBudget(planBudget(maxTokens, r, samples, pricing), hinted, samples, pricing), left, samples)
	}
	st := planStep{ptier: ptier, rtier: rtier, budget: at(rtier)}
	st.depth = st.budget
	if tier != calibrate.TierL {
		return st, nil
	}
	mp, mr, err := planReadTiers(calibrate.TierM)
	if err != nil {
		return planStep{}, err
	}
	shallow := at(mr)
	own := plannedCount(rs, ptier, st.budget)
	if own >= plannedCount(rs, mp, shallow) {
		return st, nil
	}
	st.rtier, st.budget, st.shallow, st.own = mr, shallow, true, own
	return st, nil
}

// readNote is the line a run prints when tier L reads at tier M's step
// (#545), "" otherwise: tier names and counts only, so no repository text
// reaches the terminal through it.
func (st planStep) readNote(planned int) string {
	if !st.shallow {
		return ""
	}
	return fmt.Sprintf("reader: tier L reads at tier M's prompt and slice: the budget left plans %d sinks that way, %d at tier L's own (#545)", planned, st.own)
}

// readTier is the report's run read_tier (#570): tier M when tier L reads
// at its step, "" when the run reads at the calibrated tier's own.
func (st planStep) readTier() string {
	if !st.shallow {
		return ""
	}
	return string(calibrate.TierM)
}

// depthFit is the least budget.max_calls, budget.max_tokens and
// budget.max_seconds (at callSeconds per call, as fit's) at which
// tier L plans, at its own step, every sink it would plan with no limit,
// so it reads them at full depth (#545): the requests before the plan,
// every step at tier L's own cost, and room for the largest gap between a
// call's reservation and what it settles to. A lower bound, as fit's.
func (est *estimateRun) depthFit(rs repoScan, t tierEstimate, st planStep) budgetFit {
	b := st.depth
	b.Tokens = math.MaxUint32
	steps := plannedCount(rs, st.ptier, b)
	samples := min(max(est.opts.stability, 1), maxStability)
	headroom := max(t.prePlan.headroom, readerHeadroom(t.tier, est.pricing()))
	calls := t.prePlan.live() + steps*samples
	return budgetFit{calls: calls, tokens: t.prePlan.settled + steps*int(st.depth.StepTokens) + headroom, seconds: calls * callSeconds}
}

// plannedCount is how many hypotheses the planner plans for the scan's
// sinks at tier and budget, changing no finding; an input the planner
// refuses counts none (the scan's own plan then fails closed).
func plannedCount(rs repoScan, tier planner.Tier, b planner.Budget) int {
	in, _ := scanPlannerInput(rs, tier, b)
	p, err := planner.Build(in)
	if err != nil {
		return 0
	}
	return len(p.Hypotheses)
}
