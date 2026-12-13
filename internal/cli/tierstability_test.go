package cli

import (
	"math/rand/v2"
	"testing"

	"github.com/Ludocius/creep/internal/calibrate"
	"github.com/Ludocius/creep/internal/config"
)

// Acceptance (#545): at the whole default budget, budget.max_tokens and
// budget.max_calls, a fresh HTTP scan plans as many sinks at tier L as at
// tier M for every --stability sample count: each sample is one call, so
// max_calls (500) binds both tiers at 500/N steps before tier L's tokens
// do (2,000,000 tokens pay for 580 tier L calls, more than 500). The
// 193 of TestTierSinkCountsAtDefaultBudget is the token bound alone, which
// a scan never plans past since #544.
//
// A command model is billed the CLI's overhead per call (#488): its tokens
// bind first, and tier L plans fewer sinks than M at one sample as at five,
// by the ratio of their step costs, not because of the samples.
func TestTierSinkCountsPerSampleCount(t *testing.T) {
	d := config.Defaults().Budget
	fresh := budgetLeft{tokens: d.MaxTokens, calls: d.MaxCalls}
	tests := []struct {
		name    string
		samples int
		command bool
		want    [3]int // tiers S, M, L
	}{
		{"HTTP, one sample", 1, false, [3]int{32, 256, 500}},
		{"HTTP, two samples", 2, false, [3]int{32, 250, 250}},
		{"HTTP, three samples", 3, false, [3]int{32, 166, 166}},
		{"HTTP, four samples", 4, false, [3]int{32, 125, 125}},
		{"HTTP, five samples", 5, false, [3]int{32, 100, 100}},
		{"HTTP, past the maximum counts five", 9, false, [3]int{32, 100, 100}},
		{"command, one sample", 1, true, [3]int{32, 102, 82}},
		{"command, three samples", 3, true, [3]int{32, 34, 27}},
		{"command, five samples", 5, true, [3]int{23, 20, 16}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for i, tier := range []calibrate.Tier{calibrate.TierS, calibrate.TierM, calibrate.TierL} {
				got, _ := plannedLeftBy(t, tier, fresh, tt.samples, false, tt.command, 2000)
				if got != tt.want[i] {
					t.Errorf("tier %s plans %d sinks, want %d", tier, got, tt.want[i])
				}
			}
		})
	}
}

// Property (#545): whatever calibration and discovery left, at any sample
// count, hint and model contract, tier L plans at least as many sinks as
// tier M while the tokens left, never more than budget.max_tokens, pay
// for one tier L step per call left:
// the calls then bind tier L at calls/N steps, and tier M never plans more
// steps than the calls pay for. Only a run whose earlier calls spent more
// than that plans fewer sinks at L, at one sample as at five; a plan never
// passes what is left (TestLeftBudgetNeverPlansPastWhatIsLeft).
func TestTierLPlansAtLeastMWhileCallsBind(t *testing.T) {
	rng := rand.New(rand.NewPCG(545, 1)) //nolint:gosec // G404: a fixed seed keeps the property test reproducible
	checked := 0
	for i := range 600 {
		hinted, command := rng.IntN(2) == 0, rng.IntN(2) == 0
		left := budgetLeft{tokens: rng.IntN(2_500_000), calls: rng.IntN(600)}
		_, one := plannedLeftBy(t, calibrate.TierL, budgetLeft{tokens: 1 << 30, calls: 1 << 30}, 1, hinted, command, 1)
		if min(left.tokens, config.Defaults().Budget.MaxTokens) < int(one.StepTokens)*left.calls {
			continue
		}
		checked++
		for samples := 1; samples <= maxStability; samples++ {
			l, _ := plannedLeftBy(t, calibrate.TierL, left, samples, hinted, command, 1100)
			m, _ := plannedLeftBy(t, calibrate.TierM, left, samples, hinted, command, 1100)
			if l < m {
				t.Fatalf("case %d (left %+v, %d samples, hinted %v, command %v): tier L plans %d sinks, tier M %d", i, left, samples, hinted, command, l, m)
			}
		}
	}
	if checked < 100 {
		t.Fatalf("only %d cases leave tier L bound by calls", checked)
	}
}
