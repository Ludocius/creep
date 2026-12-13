package cli

import (
	"github.com/Ludocius/creep/internal/calibrate"
	"github.com/Ludocius/creep/internal/planner"
	"github.com/Ludocius/creep/internal/reader"
)

// planStep is what a scan plans and reads with at the calibrated tier.
type planStep struct {
	ptier  planner.Tier
	rtier  reader.Tier
	budget planner.Budget // the plan's: what the run has left at rtier's step cost
	depth  planner.Budget // at the calibrated tier's own reader tier, for estimate's advice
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
func choosePlanStep(rs repoScan, tier calibrate.Tier, maxTokens int, left budgetLeft, samples int, hinted, command bool) (planStep, error) {
	ptier, rtier, err := planReadTiers(tier)
	if err != nil {
		return planStep{}, err
	}
	at := func(r reader.Tier) planner.Budget {
		return leftBudget(hintedBudget(planBudget(maxTokens, r, samples, command), hinted, samples, command), left, samples)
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
	if plannedCount(rs, ptier, st.budget) >= plannedCount(rs, mp, shallow) {
		return st, nil
	}
	st.rtier, st.budget = mr, shallow
	return st, nil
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
