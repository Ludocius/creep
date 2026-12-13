package planner

import (
	"math/rand/v2"
	"testing"
)

// Property (#520): whatever the budget, step cost, tier and mix of risks,
// a plan never reserves more than Budget.Tokens, never passes the tier's
// step bound, plans exactly what both allow among the sinks the tier
// evaluates, and lists every other sink once.
func TestBuildNeverPlansPastTheBudget(t *testing.T) {
	rng := rand.New(rand.NewPCG(520, 1)) //nolint:gosec // G404: a fixed seed keeps the property test reproducible
	tiers := []Tier{TierS, TierM, TierL}
	for i := range 2000 {
		in := Input{
			Tier:   tiers[rng.IntN(len(tiers))],
			Budget: Budget{Tokens: randomTokens(rng), StepTokens: 1 + rng.Uint32N(50_000)},
			Routes: testRoutes,
		}
		for id := range rng.IntN(1200) {
			in.Sinks = append(in.Sinks, Sink{ID: SinkID(id), Route: RouteID(1 + rng.IntN(len(testRoutes))), Kind: SinkKind(1 + rng.IntN(int(lastSinkKind))), DynamicArg: rng.IntN(3) > 0}) //nolint:gosec // G115: small test counts
		}
		p := mustBuild(t, in)
		st, _ := strategyFor(in.Tier)
		if need := uint64(len(p.Hypotheses)) * uint64(in.Budget.StepTokens); need > uint64(in.Budget.Tokens) {
			t.Fatalf("case %d: plan reserves %d tokens, budget %d", i, need, in.Budget.Tokens)
		}
		want := min(eligible(in, st), int(in.Budget.Tokens/in.Budget.StepTokens), int(st.maxSteps))
		if len(p.Hypotheses) != want {
			t.Fatalf("case %d (%+v, %d sinks): planned %d, want %d", i, in.Budget, len(in.Sinks), len(p.Hypotheses), want)
		}
		checkPlan(t, in, p)
	}
}

// randomTokens favors budgets near the step costs, where the bound bites,
// and still reaches the uint32 extremes.
func randomTokens(rng *rand.Rand) uint32 {
	switch rng.IntN(4) {
	case 0:
		return 0
	case 1:
		return rng.Uint32()
	}
	return rng.Uint32N(5_000_000)
}

func eligible(in Input, st strategy) int {
	routes, _ := in.validate()
	n := 0
	for _, s := range in.Sinks {
		if riskOf(s, routes[s.Route]) >= st.minRisk {
			n++
		}
	}
	return n
}
