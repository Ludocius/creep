package estimate

import (
	"errors"
	"strings"
	"testing"

	"github.com/Ludocius/creep/internal/gateway"
	"github.com/Ludocius/creep/internal/planner"
	"github.com/Ludocius/creep/internal/reader"
)

func skips(reasons ...planner.SkipReason) []planner.Skipped {
	out := make([]planner.Skipped, len(reasons))
	for i, r := range reasons {
		out[i] = planner.Skipped{Reason: r}
	}
	return out
}

// RoomFor replans only when the token budget left sinks out: a plan with
// no budget skip counts its step cap skips alone, since the planner marks
// sinks past the cap budget when tokens run out first; a failed replan
// fails the room, wrapped.
func TestRoomFor(t *testing.T) {
	errPlan := errors.New("planner refused")
	budgetPlan := planner.Plan{Hypotheses: make([]planner.Hypothesis, 2), Skipped: skips(planner.SkipBudget, planner.SkipStepCap, planner.SkipBudget)}
	full := planner.Plan{Hypotheses: make([]planner.Hypothesis, 4), Skipped: skips(planner.SkipStepCap)}
	tests := []struct {
		name    string
		plan    planner.Plan
		full    planner.Plan
		err     error
		replans int
		room    Room
		wantErr error
	}{
		{"nothing skipped", planner.Plan{}, full, nil, 0, Room{}, nil},
		{"step cap only", planner.Plan{Skipped: skips(planner.SkipStepCap, planner.SkipStepCap, planner.SkipLowRisk)}, full, nil, 0, Room{PastCap: 2}, nil},
		{"low risk only", planner.Plan{Skipped: skips(planner.SkipLowRisk)}, full, nil, 0, Room{}, nil},
		{"budget left sinks out", budgetPlan, full, nil, 1, Room{Unplanned: 2, StepTokens: 500, PlanTokens: 2000, PlanSteps: 4, PastCap: 1}, nil},
		{"replan fails", budgetPlan, planner.Plan{}, errPlan, 1, Room{}, errPlan},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			calls := 0
			got, err := RoomFor(tt.plan, 500, func() (planner.Plan, error) {
				calls++
				return tt.full, tt.err
			})
			if !errors.Is(err, tt.wantErr) || (err != nil && !strings.HasPrefix(err.Error(), "plan without a token limit: ")) {
				t.Fatalf("err %v, want %v wrapped", err, tt.wantErr)
			}
			if calls != tt.replans || got != tt.room {
				t.Fatalf("room %+v after %d replans, want %+v after %d", got, calls, tt.room, tt.replans)
			}
		})
	}
}

// FitFor needs both the calls before the plan plus every step, and every
// call counted plus the unplanned ones, each --stability sample its own;
// the reader headroom is added only when sinks are unplanned.
func TestFitFor(t *testing.T) {
	pre := Measure{Calls: 6, Settled: 4000, Headroom: 10}
	r := Measure{Calls: 8, Cached: 2, Settled: 5000, Headroom: 30}
	tests := []struct {
		name     string
		samples  int
		room     Room
		headroom int
		want     Fit
	}{
		{"nothing unplanned", 1, Room{}, 999, Fit{Calls: 6, Tokens: 5030, Seconds: 6 * CallSeconds}},
		{"plan steps dominate", 1, Room{Unplanned: 1, StepTokens: 500, PlanTokens: 5000, PlanSteps: 10}, 200,
			Fit{Calls: 16, Tokens: 4000 + 5000 + 200, Seconds: 16 * CallSeconds}},
		{"unplanned dominate", 1, Room{Unplanned: 4, StepTokens: 500, PlanTokens: 2000, PlanSteps: 4}, 5,
			Fit{Calls: 10, Tokens: 5000 + 30 + 2000, Seconds: 10 * CallSeconds}},
		{"three samples", 3, Room{Unplanned: 1, StepTokens: 500, PlanTokens: 5000, PlanSteps: 10}, 0,
			Fit{Calls: 36, Tokens: 4000 + 5000 + 30, Seconds: 36 * CallSeconds}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := FitFor(tt.samples, r, pre, tt.room, tt.headroom); got != tt.want {
				t.Fatalf("fit %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestDepthFor(t *testing.T) {
	pre := Measure{Calls: 5, Cached: 1, Settled: 3000, Headroom: 40}
	tests := []struct {
		name                       string
		samples, steps, stepTokens int
		headroom                   int
		want                       Fit
	}{
		{"no steps", 1, 0, 700, 0, Fit{Calls: 4, Tokens: 3040, Seconds: 4 * CallSeconds}},
		{"reader headroom larger", 1, 10, 700, 900, Fit{Calls: 14, Tokens: 3000 + 7000 + 900, Seconds: 14 * CallSeconds}},
		{"samples multiply calls only", 2, 10, 700, 0, Fit{Calls: 24, Tokens: 3000 + 7000 + 40, Seconds: 24 * CallSeconds}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := DepthFor(tt.samples, tt.steps, tt.stepTokens, pre, tt.headroom); got != tt.want {
				t.Fatalf("fit %+v, want %+v", got, tt.want)
			}
		})
	}
}

// An HTTP reader call reserves its bytes as tokens and settles to them at
// the gateway's ratio, so it leaves headroom; a model CLI charged the bound
// settles to its reservation and leaves none; an unknown tier leaves none.
func TestReaderHeadroom(t *testing.T) {
	call, err := reader.CallTokens(reader.TierL)
	if err != nil {
		t.Fatal(err)
	}
	const reply = 1024
	want := gateway.ReservedTokens(gateway.PriceHTTP, call+reply) - gateway.CallTokens(gateway.PriceHTTP, call, reply)
	if got := ReaderHeadroom(reader.TierL, reply, gateway.PriceHTTP); got != want || got <= 0 {
		t.Fatalf("HTTP headroom %d, want %d > 0", got, want)
	}
	if got := ReaderHeadroom(reader.TierL, reply, gateway.PriceCommandBound); got != 0 {
		t.Fatalf("command-bound headroom %d, want 0", got)
	}
	if got := ReaderHeadroom(reader.Tier("X"), reply, gateway.PriceHTTP); got != 0 {
		t.Fatalf("unknown tier headroom %d, want 0", got)
	}
}
