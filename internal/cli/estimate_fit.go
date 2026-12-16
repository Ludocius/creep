package cli

import (
	"fmt"
	"math"
	"slices"

	"github.com/Ludocius/creep/internal/calibrate"
	"github.com/Ludocius/creep/internal/estimate"
	"github.com/Ludocius/creep/internal/gateway"
	"github.com/Ludocius/creep/internal/planner"
	"github.com/Ludocius/creep/internal/report"
)

// roomFor plans the tier again with no token or call limit (leftBudget
// folds the calls into Tokens), on a copy of the findings, when the first
// plan left sinks out for budget: the planner marks the sinks past the
// step cap budget when tokens run out first, so only that plan counts
// them. The planner gets the same IDs and enums as in the scan
// (invariant 3).
func roomFor(rs repoScan, ptier planner.Tier, b planner.Budget, plan planner.Plan, findings []report.Finding) (estimate.Room, error) {
	if !estimate.NeedsRoom(plan) {
		return estimate.CapOnly(plan), nil
	}
	b.Tokens = math.MaxUint32
	full, err := planSinks(rs, ptier, b, slices.Clone(findings), nil)
	if err != nil {
		return estimate.Room{}, fmt.Errorf("plan without a token limit: %w", err)
	}
	return estimate.NewRoom(plan, full, int(b.StepTokens)), nil
}

// fit is the least budget a tier needs to send every request counted in r
// plus the reader calls of the sinks the token budget left out.
func (est *estimateRun) fit(t tierEstimate, r estimate.Measure) estimate.Fit {
	return estimate.FitFor(est.samples(), r, t.prePlan, t.room, readerHeadroom(t.tier, est.pricing()))
}

// samples is the --stability samples the scan sends each call as.
func (est *estimateRun) samples() int {
	return min(max(est.opts.stability, 1), maxStability)
}

// readerHeadroom is estimate.ReaderHeadroom at the reader tier the scan
// reads tier at, with the scan's reply cap.
func readerHeadroom(tier calibrate.Tier, pricing gateway.Pricing) int {
	rtier, err := readerTier(tier)
	if err != nil {
		return 0
	}
	return estimate.ReaderHeadroom(rtier, replyTokens, pricing)
}
