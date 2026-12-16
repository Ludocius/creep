package cli

import (
	"math"
	"math/rand/v2"
	"strings"
	"testing"

	"github.com/Ludocius/creep/internal/calibrate"
	"github.com/Ludocius/creep/internal/config"
	"github.com/Ludocius/creep/internal/estimate"
	"github.com/Ludocius/creep/internal/gateway"
	"github.com/Ludocius/creep/internal/planner"
	"github.com/Ludocius/creep/internal/reader"
)

// highRiskSinks is n unauthenticated shell sinks with a dynamic argument:
// every tier evaluates them, so only the step cap and the budget bind.
func highRiskSinks(n int) planner.Input {
	in := planner.Input{Routes: []planner.Route{{ID: 0, Methods: planner.MethodPost}}}
	for i := range n {
		in.Sinks = append(in.Sinks, planner.Sink{ID: planner.SinkID(i), Kind: planner.SinkShell, DynamicArg: true}) //nolint:gosec // G115: small test counts
	}
	return in
}

func plannedAt(t *testing.T, tier calibrate.Tier, maxTokens, samples int, hinted bool, sinks int, pricing gateway.Pricing) int {
	t.Helper()
	ptier, rtier, err := planReadTiers(tier)
	if err != nil {
		t.Fatal(err)
	}
	in := highRiskSinks(sinks)
	in.Tier, in.Budget = ptier, hintedBudget(planBudget(maxTokens, rtier, samples, pricing), hinted, samples, pricing)
	p, err := planner.Build(in)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Hypotheses)+len(p.Skipped) != sinks {
		t.Fatalf("plan lists %d of %d sinks", len(p.Hypotheses)+len(p.Skipped), sinks)
	}
	return len(p.Hypotheses)
}

// Acceptance (#520): at the default budget tier L plans at least as many
// sinks as tier M. S and M stop at their step caps (32, 256); L plans
// what 2,000,000 tokens pay for at its estimated settled step cost (3,445 tokens, or
// 3,545 with a recipe hint). These are each reader tier's own step
// counts against max_tokens alone; where tier L's would plan fewer than
// M's, as at --stability 3 (193), the scan reads at tier M's cost
// instead (#545, choosePlanStep, TestTierSinkCountsPerSampleCount).
//
// A command model (#488) is planned at the gateway's charge: a token per
// prompt and slice byte, the reply cap and 12,288 tokens of CLI overhead
// per call, so tier L's own step pays for 82 sinks against M's 102, and
// the scan reads them at tier M's cost (#545). A command model whose CLI
// reports usage (#561) is planned at what a step settles to: the bytes at
// the ratio, the reply cap and the same overhead.
func TestTierSinkCountsAtDefaultBudget(t *testing.T) {
	budget := config.Defaults().Budget.MaxTokens
	tests := []struct {
		name    string
		tier    calibrate.Tier
		samples int
		hinted  bool
		pricing gateway.Pricing
		want    int
	}{
		{"S at its step cap", calibrate.TierS, 1, false, gateway.PriceHTTP, 32},
		{"M at its step cap", calibrate.TierM, 1, false, gateway.PriceHTTP, 256},
		{"L by budget", calibrate.TierL, 1, false, gateway.PriceHTTP, 580},
		{"L with a recipe hint", calibrate.TierL, 1, true, gateway.PriceHTTP, 564},
		{"M, two samples", calibrate.TierM, 2, false, gateway.PriceHTTP, 256},
		{"L, two samples", calibrate.TierL, 2, false, gateway.PriceHTTP, 290},
		{"L, three samples", calibrate.TierL, 3, false, gateway.PriceHTTP, 193},
		{"command S at its step cap", calibrate.TierS, 1, false, gateway.PriceCommandBound, 32},
		{"command M by budget", calibrate.TierM, 1, false, gateway.PriceCommandBound, 102},
		{"command L by budget", calibrate.TierL, 1, false, gateway.PriceCommandBound, 82},
		{"command L with a recipe hint", calibrate.TierL, 1, true, gateway.PriceCommandBound, 81},
		{"command M, three samples", calibrate.TierM, 3, false, gateway.PriceCommandBound, 34},
		{"reported S at its step cap", calibrate.TierS, 1, false, gateway.PriceCommandReported, 32},
		{"reported M by budget", calibrate.TierM, 1, false, gateway.PriceCommandReported, 136},
		{"reported L by budget", calibrate.TierL, 1, false, gateway.PriceCommandReported, 127},
		{"reported L with a recipe hint", calibrate.TierL, 1, true, gateway.PriceCommandReported, 126},
		{"reported M, three samples", calibrate.TierM, 3, false, gateway.PriceCommandReported, 45},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := plannedAt(t, tt.tier, budget, tt.samples, tt.hinted, 2000, tt.pricing)
			if got != tt.want {
				t.Errorf("planned %d sinks, want %d", got, tt.want)
			}
			if tt.tier != calibrate.TierL || tt.samples > 2 || tt.pricing.Command() {
				return
			}
			if m := plannedAt(t, calibrate.TierM, budget, tt.samples, tt.hinted, 2000, gateway.PriceHTTP); got < m {
				t.Errorf("tier L plans %d sinks, tier M %d", got, m)
			}
		})
	}
}

// Property (#520, #488): planBudget reserves exactly what the gateway
// settles a worst-slice step to, per sample: request bytes at the
// gateway's ratio plus the whole reply for an HTTP model, never more than
// the bytes the gateway reserves for it; for a command model the
// gateway's charge, a token per byte plus the reply cap and
// CommandOverheadTokens, which is what Exec reserves; for one whose CLI
// reports usage (#561) the bytes at the ratio plus the reply cap and that
// overhead, under the same reservation. A plan at that cost
// never needs more than budget.max_tokens. The gateway itself refuses any
// call past the budget (gateway/budget_test.go:TestSendRefusesOverBudget).
func TestPlanBudgetNeverPlansPastTheBudget(t *testing.T) {
	rng := rand.New(rand.NewPCG(520, 2)) //nolint:gosec // G404: a fixed seed keeps the property test reproducible
	tiers := []calibrate.Tier{calibrate.TierS, calibrate.TierM, calibrate.TierL}
	for i := range 500 {
		pricings := []gateway.Pricing{gateway.PriceHTTP, gateway.PriceCommandBound, gateway.PriceCommandReported}
		tier, samples, hinted, pricing := tiers[rng.IntN(3)], rng.IntN(8), rng.IntN(2) == 0, pricings[rng.IntN(3)]
		maxTokens := rng.IntN(math.MaxInt32)
		if i%3 == 0 {
			maxTokens = rng.IntN(200_000) // near the step cost, where the bound bites
		}
		_, rtier, err := planReadTiers(tier)
		if err != nil {
			t.Fatal(err)
		}
		b := hintedBudget(planBudget(maxTokens, rtier, samples, pricing), hinted, samples, pricing)
		call, err := reader.CallTokens(rtier)
		if err != nil {
			t.Fatal(err)
		}
		hint := 0
		if hinted {
			hint = reader.HintNoteTokens
		}
		n := min(max(samples, 1), maxStability)
		settled, reserved := n*(gateway.EstimateTokens(call)+gateway.EstimateTokens(hint)+replyTokens), n*(call+hint+replyTokens)
		switch pricing {
		case gateway.PriceCommandBound:
			settled = n * (call + hint + replyTokens + gateway.CommandOverheadTokens)
			reserved = settled
		case gateway.PriceCommandReported:
			settled += n * gateway.CommandOverheadTokens
			reserved += n * gateway.CommandOverheadTokens
		}
		if int(b.StepTokens) != settled || settled > reserved {
			t.Fatalf("case %d (%s, %d samples, hinted %v, pricing %d): step %d, want %d, at most the reservation %d", i, tier, samples, hinted, pricing, b.StepTokens, settled, reserved)
		}
		got := plannedAt(t, tier, maxTokens, samples, hinted, 1100, pricing)
		if got*int(b.StepTokens) > maxTokens {
			t.Fatalf("case %d: %d sinks at %d tokens pass budget %d", i, got, b.StepTokens, maxTokens)
		}
	}
}

// tokensNeeded admits every counted call one at a time, in any order, when
// each settles to its bytes at the gateway's ratio plus its reply cap.
func TestRequestMeasureTokensNeeded(t *testing.T) {
	call := func(bytes, reserve int) gateway.Call {
		return gateway.Call{Payload: make([]byte, bytes), ReserveTokens: reserve}
	}
	cmdCall := func(bytes, reserve int) gateway.Call {
		c := call(bytes, reserve)
		c.Endpoint = "command://cli-0123456789abcdef"
		return c
	}
	reportedCall := func(bytes, reserve int) gateway.Call {
		c := cmdCall(bytes, reserve)
		c.Usage = func([]byte) (gateway.Usage, bool) { return gateway.Usage{}, false }
		return c
	}
	tests := []struct {
		name         string
		calls        []gateway.Call
		settled, max int
	}{
		{"none", nil, 0, 0},
		{"one reader call", []gateway.Call{call(10_892, 11_916)}, 2421 + 1024, 10_892 - 2421},
		{"headroom of the largest", []gateway.Call{call(450, 1474), call(9000, 10_024), call(45, 1069)}, 100 + 1024 + 2000 + 1024 + 10 + 1024, 9000 - 2000},
		{"reserve below the bytes counts no reply", []gateway.Call{call(90, 10)}, 20, 0},
		// A command call (#488) settles to its reservation: a token per
		// byte, the reply cap and the CLI overhead, so it leaves no headroom.
		{"command calls", []gateway.Call{cmdCall(10_892, 11_916), cmdCall(320, 1344)}, 11_916 + 1344 + 2*gateway.CommandOverheadTokens, 0},
		{"command and HTTP", []gateway.Call{cmdCall(450, 1474), call(9000, 10_024)}, 1474 + gateway.CommandOverheadTokens + 2000 + 1024, 9000 - 2000},
		// A command call whose CLI reports usage (#561) reserves the same
		// bound but settles to its bytes at the ratio, the reply cap and the
		// overhead: its headroom is an HTTP call's.
		{"reported command calls", []gateway.Call{reportedCall(10_892, 11_916), reportedCall(320, 1344)}, 2421 + 1024 + 72 + 1024 + 2*gateway.CommandOverheadTokens, 10_892 - 2421},
		{"reported and bound", []gateway.Call{reportedCall(9000, 10_024), cmdCall(450, 1474)}, 2000 + 1024 + 1474 + 2*gateway.CommandOverheadTokens, 9000 - 2000},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var m, split estimate.Measure
			for i, c := range tt.calls {
				m.Add(c)
				var one estimate.Measure
				one.Add(c)
				if i == 0 {
					split = one
					continue
				}
				split = split.Plus(one)
			}
			if m.Settled != tt.settled || m.Headroom != tt.max || split != m {
				t.Fatalf("settled %d headroom %d (summed %+v), want %d and %d", m.Settled, m.Headroom, split, tt.settled, tt.max)
			}
			for rot := range tt.calls {
				order := append(append([]gateway.Call{}, tt.calls[rot:]...), tt.calls[:rot]...)
				if !admitsAll(order, m.TokensNeeded()) {
					t.Errorf("rotation %d: a budget of %d refuses a call", rot, m.TokensNeeded())
				}
			}
		})
	}
}

// Regression (#542 audit A2): the advised budget.max_tokens admits the
// calls estimate counted followed by the unplanned sinks' worst-slice
// tier L reader calls, the largest reservation last; without room for
// that call's reservation gap the gateway refuses it.
func TestFitAdmitsWorstStepLast(t *testing.T) {
	call, err := reader.CallTokens(reader.TierL)
	if err != nil {
		t.Fatal(err)
	}
	worst := gateway.Call{Payload: make([]byte, call), ReserveTokens: call + replyTokens}
	measured := []gateway.Call{
		{Payload: make([]byte, 900), ReserveTokens: 900 + replyTokens},
		{Payload: make([]byte, 3000), ReserveTokens: 3000 + replyTokens},
	}
	var r estimate.Measure
	for _, c := range measured {
		r.Add(c)
	}
	const unplanned, planned = 2, 2
	step := int(planBudget(config.Defaults().Budget.MaxTokens, reader.TierL, 1, gateway.PriceHTTP).StepTokens)
	tier := tierEstimate{tier: calibrate.TierL, room: estimate.Room{Unplanned: unplanned, StepTokens: step, PlanTokens: (planned + unplanned) * step}}
	need := (&estimateRun{}).fit(tier, r).Tokens
	order := append(append([]gateway.Call{}, measured...), worst, worst)
	if !admitsAll(order, need) {
		t.Fatalf("advised %d tokens, but the gateway refuses the last worst-slice call", need)
	}
	if old := r.TokensNeeded() + unplanned*step; admitsAll(order, old) {
		t.Fatalf("the case does not reach the gap: %d tokens already admit every call", old)
	}
}

// admitsAll is the gateway's admission, one call at a time: the whole
// reservation must fit, then the reply's count replaces it. A command call
// (#488) reserves CommandOverheadTokens more and is charged a token per
// byte plus that overhead, its reply at the cap; one whose CLI reports
// usage (#561) reserves the same and settles to its bytes at the ratio
// plus that overhead and the reply cap, as estimate assumes.
func admitsAll(calls []gateway.Call, maxTokens int) bool {
	spent := 0
	for _, c := range calls {
		reserve, reply := c.ReserveTokens, max(c.ReserveTokens-len(c.Payload), 0)
		charge := gateway.EstimateTokens(len(c.Payload)) + reply
		if strings.HasPrefix(c.Endpoint, "command://") {
			reserve += gateway.CommandOverheadTokens
			charge = len(c.Payload) + reply + gateway.CommandOverheadTokens
			if c.Usage != nil {
				charge = gateway.EstimateTokens(len(c.Payload)) + reply + gateway.CommandOverheadTokens
			}
		}
		if spent+reserve > maxTokens {
			return false
		}
		spent += charge
	}
	return true
}

// Acceptance (#520): estimate agrees with the plan. At the default budget,
// 300 sinks pass tier M's step cap and fit tier L's budget, so M lists the
// sinks past its cap and L leaves none out and asks for no larger budget.
func TestEstimateTierLPlansAtLeastM(t *testing.T) {
	const sinks = 300
	cfg := scanRepo(t, map[string]string{"app.py": manySinks(sinks)}, "")
	out := estimateOK(t, cfg)
	tierM := out[strings.Index(out, "tier M:"):strings.Index(out, "tier L:")]
	tierL := out[strings.Index(out, "tier L:"):]
	if m := stepCapLine.FindStringSubmatch(tierM); m == nil || m[1] != "44" {
		t.Errorf("tier M: step cap line %v, want 44 sinks past the cap:\n%s", m, tierM)
	}
	for _, absent := range []string{"sinks not evaluated", "to finish", "step cap", "incomplete"} {
		if strings.Contains(tierL, absent) {
			t.Errorf("tier L prints %q:\n%s", absent, tierL)
		}
	}
}
