package estimate

import (
	"fmt"

	"github.com/Ludocius/creep/internal/gateway"
	"github.com/Ludocius/creep/internal/planner"
	"github.com/Ludocius/creep/internal/reader"
)

// Room is what a tier's plan needs past budget.max_tokens: the sinks only
// the token budget left out (the tier's step cap still bounds them), the
// tokens the planner needs to plan them all, and the sinks past the step
// cap, which no budget reaches.
type Room struct {
	Unplanned  int // sinks a plan with no token limit adds
	StepTokens int // the planner's step cost per sink: an estimate of what it settles to, every sample included
	PlanTokens int // tokens a plan of every one of them needs
	PlanSteps  int // steps in that plan, planned and unplanned
	PastCap    int // sinks past the tier's step cap with no token limit
}

// RoomFor is the room of plan, planned at stepTokens per step. Only when
// the token budget left sinks out of plan does it call replan, which must
// plan the same tier again with no token or call limit on a copy of the
// findings: the planner marks the sinks past the step cap budget when
// tokens run out first, so only that plan counts them. Otherwise the room
// is the sinks past the step cap alone, which no budget reaches.
func RoomFor(plan planner.Plan, stepTokens int, replan func() (planner.Plan, error)) (Room, error) {
	if skippedFor(plan, planner.SkipBudget) == 0 {
		return Room{PastCap: skippedFor(plan, planner.SkipStepCap)}, nil
	}
	full, err := replan()
	if err != nil {
		return Room{}, fmt.Errorf("plan without a token limit: %w", err)
	}
	return Room{
		Unplanned:  len(full.Hypotheses) - len(plan.Hypotheses),
		StepTokens: stepTokens,
		PlanTokens: len(full.Hypotheses) * stepTokens,
		PlanSteps:  len(full.Hypotheses),
		PastCap:    skippedFor(full, planner.SkipStepCap),
	}, nil
}

// skippedFor counts the sinks plan skipped for reason.
func skippedFor(plan planner.Plan, reason planner.SkipReason) int {
	n := 0
	for _, s := range plan.Skipped {
		if s.Reason == reason {
			n++
		}
	}
	return n
}

// Fit is the least budget.max_calls, budget.max_tokens and
// budget.max_seconds a tier needs. The calls are a lower bound (the scan
// may retry invalid replies), so these values are too.
type Fit struct {
	Calls   int
	Tokens  int
	Seconds int
}

// FitFor is the least budget that sends every request in r plus the reader
// calls of the sinks the token budget left out (room), each --stability
// sample its own call. prePlan is what the scan spends before it plans and
// readerHeadroom the reservation gap of a worst-slice reader call
// (ReaderHeadroom).
func FitFor(samples int, r, prePlan Measure, room Room, readerHeadroom int) Fit {
	// The planner plans a sink only when what is left after the calls
	// before the plan pays for every planned step, cached reader calls
	// included (#544), so the calls before the plan plus every step must
	// fit too.
	calls := max(r.Live()+room.Unplanned*samples, prePlan.Live()+room.PlanSteps*samples)
	// The gateway must admit every call at what the earlier ones settled
	// to, and the planner plans a sink only when what max_tokens has left
	// pays for every planned step: both must fit (#520). A call is
	// admitted only while its whole reservation fits, so both keep room
	// for the largest gap between one call's reservation and what it
	// settles to, an unplanned worst-slice reader call included, which may
	// come last.
	headroom := r.Headroom
	if room.Unplanned > 0 {
		headroom = max(headroom, readerHeadroom)
	}
	tokens := max(r.Settled+headroom+room.Unplanned*room.StepTokens, prePlan.Settled+room.PlanTokens+headroom)
	return Fit{Calls: calls, Tokens: tokens, Seconds: calls * CallSeconds}
}

// DepthFor is the least budget at which a tier plans steps sinks at
// stepTokens each after prePlan, each sample its own call, with room for
// the largest reservation gap (#545). A lower bound, as FitFor's.
func DepthFor(samples, steps, stepTokens int, prePlan Measure, readerHeadroom int) Fit {
	headroom := max(prePlan.Headroom, readerHeadroom)
	calls := prePlan.Live() + steps*samples
	return Fit{Calls: calls, Tokens: prePlan.Settled + steps*stepTokens + headroom, Seconds: calls * CallSeconds}
}

// ReaderHeadroom is what a worst-slice reader call at rtier reserves past
// what it settles to: its prompt and slice bytes counted as tokens plus
// replyTokens, less the same bytes at the gateway's ratio; none for a model
// CLI charged the bound, whose reservation is its charge (#488). One call
// is admitted at a time, so --stability samples need it once, not once
// each.
func ReaderHeadroom(rtier reader.Tier, replyTokens int, pricing gateway.Pricing) int {
	call, err := reader.CallTokens(rtier)
	if err != nil {
		return 0
	}
	return gateway.ReservedTokens(pricing, call+replyTokens) - gateway.CallTokens(pricing, call, replyTokens)
}
