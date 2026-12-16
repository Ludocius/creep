package cli

import (
	"fmt"
	"maps"
	"math/rand/v2"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/Ludocius/creep/internal/calibrate"
	"github.com/Ludocius/creep/internal/config"
	"github.com/Ludocius/creep/internal/discover"
	"github.com/Ludocius/creep/internal/estimate"
	"github.com/Ludocius/creep/internal/exitcode"
	"github.com/Ludocius/creep/internal/gateway"
	"github.com/Ludocius/creep/internal/reader"
)

// highRiskScan is a scan of n unauthenticated shell sinks with a dynamic
// argument: every tier evaluates them, so only the step cap and the
// budget bind.
func highRiskScan(n int) repoScan {
	rs := repoScan{
		res:   discover.Result{Routes: []discover.Route{{ID: 1, Methods: discover.AllMethods}}},
		paths: []string{"app.js"},
	}
	for i := range n {
		rs.res.Sinks = append(rs.res.Sinks, discover.Sink{ID: discover.SinkID(i + 1), Route: 1, Line: uint32(i + 1), Kind: discover.SinkShell, DynamicArg: true}) //nolint:gosec // G115: small test counts
	}
	return rs
}

// plannedChosen plans sinks high-risk sinks at tier as planAndRead does,
// against what left says at the default budget.max_tokens, and returns the
// hypotheses planned and the step chosen.
func plannedChosen(t *testing.T, tier calibrate.Tier, left budgetLeft, samples int, hinted bool, pricing gateway.Pricing, sinks int) (int, planStep) {
	t.Helper()
	rs := highRiskScan(sinks)
	st, err := choosePlanStep(rs, tier, config.Defaults().Budget.MaxTokens, left, samples, hinted, pricing)
	if err != nil {
		t.Fatal(err)
	}
	findings := baseFindings(rs)
	p, err := planSinks(rs, st.ptier, st.budget, findings, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Hypotheses)+len(p.Skipped) != sinks {
		t.Fatalf("plan lists %d of %d sinks", len(p.Hypotheses)+len(p.Skipped), sinks)
	}
	return len(p.Hypotheses), st
}

// Acceptance (#545): tier L plans at least as many sinks as tier M at every
// --stability sample count. A fresh HTTP scan at the default budget is
// bound by budget.max_calls (500 calls, 500/N steps) at both tiers. Once
// calibration and discovery spent more than a tier L step (3,445 tokens)
// per call left, tier L's tokens bind first and, from two samples on, it
// planned fewer than M (96 against 133 at 1,000,000 tokens and 400 calls
// with three samples); it now reads those sinks with tier M's prompt and
// slice and plans what M's step cost pays for, past M's cap when it can.
// A command model is billed the CLI's overhead per call (#488), so its
// tokens bind first and tier L reads at tier M's cost from one sample,
// whether its CLI reports usage (#561) or is charged the bound.
func TestTierSinkCountsPerSampleCount(t *testing.T) {
	d := config.Defaults().Budget
	fresh := budgetLeft{tokens: d.MaxTokens, calls: d.MaxCalls}
	spent := budgetLeft{tokens: 1_000_000, calls: 400}
	costly := budgetLeft{tokens: 1_500_000, calls: 470}
	tests := []struct {
		name    string
		left    budgetLeft
		samples int
		pricing gateway.Pricing
		want    [3]int      // tiers S, M, L
		read    reader.Tier // tier L's reader tier
	}{
		{"HTTP fresh, one sample", fresh, 1, gateway.PriceHTTP, [3]int{32, 256, 500}, reader.TierL},
		{"HTTP fresh, two samples", fresh, 2, gateway.PriceHTTP, [3]int{32, 250, 250}, reader.TierL},
		{"HTTP fresh, three samples", fresh, 3, gateway.PriceHTTP, [3]int{32, 166, 166}, reader.TierL},
		{"HTTP fresh, five samples", fresh, 5, gateway.PriceHTTP, [3]int{32, 100, 100}, reader.TierL},
		{"HTTP fresh, past the maximum counts five", fresh, 9, gateway.PriceHTTP, [3]int{32, 100, 100}, reader.TierL},
		{"HTTP spent, one sample: M's cap hides it", spent, 1, gateway.PriceHTTP, [3]int{32, 256, 290}, reader.TierL},
		{"HTTP spent, two samples", spent, 2, gateway.PriceHTTP, [3]int{32, 200, 200}, reader.TierM},
		{"HTTP spent, three samples", spent, 3, gateway.PriceHTTP, [3]int{32, 133, 133}, reader.TierM},
		{"HTTP spent, five samples", spent, 5, gateway.PriceHTTP, [3]int{32, 80, 80}, reader.TierM},
		{"HTTP costly discovery, three samples", costly, 3, gateway.PriceHTTP, [3]int{32, 156, 156}, reader.TierM},
		{"HTTP costly discovery, five samples", costly, 5, gateway.PriceHTTP, [3]int{32, 94, 94}, reader.TierM},
		{"command fresh, one sample", fresh, 1, gateway.PriceCommandBound, [3]int{32, 102, 102}, reader.TierM},
		{"command fresh, three samples", fresh, 3, gateway.PriceCommandBound, [3]int{32, 34, 34}, reader.TierM},
		{"command fresh, five samples", fresh, 5, gateway.PriceCommandBound, [3]int{23, 20, 20}, reader.TierM},
		{"reported fresh, one sample", fresh, 1, gateway.PriceCommandReported, [3]int{32, 136, 136}, reader.TierM},
		{"reported fresh, three samples", fresh, 3, gateway.PriceCommandReported, [3]int{32, 45, 45}, reader.TierM},
		{"reported fresh, five samples", fresh, 5, gateway.PriceCommandReported, [3]int{28, 27, 27}, reader.TierM},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for i, tier := range []calibrate.Tier{calibrate.TierS, calibrate.TierM, calibrate.TierL} {
				got, st := plannedChosen(t, tier, tt.left, tt.samples, false, tt.pricing, 2000)
				if got != tt.want[i] {
					t.Errorf("tier %s plans %d sinks, want %d", tier, got, tt.want[i])
				}
				if tier == calibrate.TierL && st.rtier != tt.read {
					t.Errorf("tier L reads at tier %s, want %s", st.rtier, tt.read)
				}
			}
		})
	}
}

// Tier L reads at tier M's cost only when its own would plan fewer of the
// scan's sinks than M: a scan whose sinks fit at tier L keeps tier L's
// prompt and slice, and tiers S and M never change their reader tier.
func TestChoosePlanStepKeepsDepthWhenItFits(t *testing.T) {
	spent := budgetLeft{tokens: 1_000_000, calls: 400}
	tests := []struct {
		name  string
		tier  calibrate.Tier
		sinks int
		want  reader.Tier
	}{
		{"L, sinks fit at its own cost", calibrate.TierL, 90, reader.TierL},
		{"L, one sink past it", calibrate.TierL, 97, reader.TierM},
		{"L, no sinks", calibrate.TierL, 0, reader.TierL},
		{"M stays", calibrate.TierM, 2000, reader.TierM},
		{"S stays", calibrate.TierS, 2000, reader.TierS},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, st := plannedChosen(t, tt.tier, spent, 3, false, gateway.PriceHTTP, tt.sinks)
			if st.rtier != tt.want {
				t.Errorf("reads at tier %s, want %s", st.rtier, tt.want)
			}
			if _, own, _ := planReadTiers(tt.tier); st.depth.StepTokens != planBudget(1, own, 3, gateway.PriceHTTP).StepTokens {
				t.Errorf("depth step %d is not the tier's own", st.depth.StepTokens)
			}
		})
	}
}

// Property (#545): whatever calibration and discovery left, at any sample
// count, hint and model contract, tier L plans at least as many sinks as
// tier M, and no plan needs more tokens or calls than are left
// (TestLeftBudgetNeverPlansPastWhatIsLeft for one reader tier).
func TestTierLPlansAtLeastM(t *testing.T) {
	rng := rand.New(rand.NewPCG(545, 1)) //nolint:gosec // G404: a fixed seed keeps the property test reproducible
	for i := range 300 {
		pricings := []gateway.Pricing{gateway.PriceHTTP, gateway.PriceCommandBound, gateway.PriceCommandReported}
		hinted, pricing := rng.IntN(2) == 0, pricings[rng.IntN(3)]
		left := budgetLeft{tokens: rng.IntN(2_500_000), calls: rng.IntN(600)}
		samples := 1 + rng.IntN(maxStability)
		sinks := rng.IntN(1100)
		l, st := plannedChosen(t, calibrate.TierL, left, samples, hinted, pricing, sinks)
		m, _ := plannedChosen(t, calibrate.TierM, left, samples, hinted, pricing, sinks)
		if l < m {
			t.Fatalf("case %d (left %+v, %d samples, hinted %v, pricing %d): tier L plans %d sinks, tier M %d", i, left, samples, hinted, pricing, l, m)
		}
		if l*int(st.budget.StepTokens) > left.tokens || l*samples > left.calls {
			t.Fatalf("case %d (left %+v, %d samples): %d sinks at %d tokens pass what is left", i, left, samples, l, st.budget.StepTokens)
		}
	}
}

var budgetSkipLine = regexp.MustCompile(`sinks not evaluated: (\d+) budget`)

// Acceptance (#545): estimate plans as the scan does. With --stability 3
// and tokens that bind tier L before its calls, tier L lists no more sinks
// left out for budget than tier M, and its advice prices every sink at
// tier L's own step, so at the advised budget tier L plans them all.
func TestEstimateTierLPlansAtLeastMWithSamples(t *testing.T) {
	cfg := scanRepo(t, map[string]string{"app.py": manySinks(300)}, "budget:\n  max_tokens: 700000\n")
	estimateOut := func() string {
		code, out, errOut := runScanWith(offlineDeps(t, true), "estimate", "--config", cfg, "--stability", "3")
		if code != exitcode.OK {
			t.Fatalf("exit %d\n%s\n%s", code, out, errOut)
		}
		return out
	}
	out := estimateOut()
	tierM, tierL := out[strings.Index(out, "tier M:"):strings.Index(out, "tier L:")], out[strings.Index(out, "tier L:"):]
	m, l := budgetSkipLine.FindStringSubmatch(tierM), budgetSkipLine.FindStringSubmatch(tierL)
	if m == nil || l == nil {
		t.Fatalf("no budget line at M (%v) or L (%v):\n%s", m, l, out)
	}
	if mustAtoi(t, l[1]) > mustAtoi(t, m[1]) {
		t.Fatalf("tier L leaves %s sinks out for budget, tier M %s:\n%s", l[1], m[1], out)
	}
	need := map[string]int{}
	for _, v := range adviceValue.FindAllStringSubmatch(tierL, -1) {
		need[v[1]] = mustAtoi(t, v[2])
	}
	base, err := os.ReadFile(cfg)
	if err != nil {
		t.Fatal(err)
	}
	raised := strings.Split(string(base), "budget:\n")[0] + fmt.Sprintf("budget:\n  max_tokens: %d\n  max_calls: %d\n", need[estimate.KeyMaxTokens], need[estimate.KeyMaxCalls])
	if err := os.WriteFile(cfg, []byte(raised), 0o600); err != nil { //nolint:gosec // G703: the test's own file in t.TempDir()
		t.Fatal(err)
	}
	out = estimateOut()
	if tierL = out[strings.Index(out, "tier L:"):]; strings.Contains(tierL, "to finish") || strings.Contains(tierL, "sinks not evaluated") {
		t.Fatalf("at the advised %v tier L still leaves sinks out:\n%s", need, tierL)
	}
}

var (
	depthAdviceLine = regexp.MustCompile(`to read every sink at tier L's own prompt and slice \(#545\), set at least (.+?) in your user file \(~/\.creep/config\.yaml\) or the policy; the repository's creep\.yaml can only lower them`)
	depthAdviceKey  = regexp.MustCompile(`(budget\.max_(?:calls|tokens|seconds)): (\d+)(?: at \d+s per call)? \(now (\d+)\)`)
)

// Regression (#566 audit A4, #577): when tier L reads at tier M's step and
// that plans every sink, estimate prints the switch and, as its "to finish"
// advice does, each budget key that must rise for tier L to read every
// sink at its own step, with its value now and where to set it: never a
// key already high enough, and budget.max_seconds when the deadline would
// cut those calls (TestDepthAdvice). At the advised budget tier L keeps its
// own step and leaves no sink out. A run that would stop for its budget
// prints the switch and only the "to finish" advice, so no key is advised
// twice (#589 review T1).
func TestEstimatePricesTierLDepth(t *testing.T) {
	tests := []struct {
		name   string
		budget map[string]int // the configured budget keys
		want   []string       // the depth advice's keys, in print order; nil: only "to finish"
	}{
		// budget.max_calls (500 by default) already fits the 90 sinks' calls.
		{"tokens only", map[string]int{estimate.KeyMaxTokens: 700000}, []string{estimate.KeyMaxTokens}},
		{"the deadline stops it", map[string]int{estimate.KeyMaxTokens: 700000, estimate.KeyMaxSeconds: 600}, nil},
		{"the calls stop it", map[string]int{estimate.KeyMaxTokens: 700000, estimate.KeyMaxCalls: 250}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := scanRepo(t, map[string]string{"app.py": manySinks(90)}, budgetYAML(tt.budget))
			tierL := tierLEstimate(t, cfg)
			d := depthAdviceLine.FindStringSubmatch(tierL)
			if tt.want == nil {
				if d != nil || !readNoteLine.MatchString(tierL) || strings.Count(tierL, "to finish, set at least") != 1 {
					t.Fatalf("a stopping tier L run does not print the switch and the to-finish advice alone:\n%s", tierL)
				}
				return
			}
			if d == nil || !readNoteLine.MatchString(tierL) || strings.Contains(tierL, "sinks not evaluated") || strings.Contains(tierL, "to finish") {
				t.Fatalf("tier L does not plan every sink at tier M's step with the switch and its depth advice:\n%s", tierL)
			}
			raised := maps.Clone(tt.budget)
			var got []string
			for _, k := range depthAdviceKey.FindAllStringSubmatch(d[1], -1) {
				need, now := mustAtoi(t, k[2]), mustAtoi(t, k[3])
				if now != tt.budget[k[1]] || need <= now {
					t.Errorf("%s: advises %d, now %d, configured %d", k[1], need, now, tt.budget[k[1]])
				}
				got, raised[k[1]] = append(got, k[1]), need
			}
			if !slices.Equal(got, tt.want) || len(got) != strings.Count(d[1], "(now ") {
				t.Fatalf("advised keys %v, want %v, each with its value now: %s", got, tt.want, d[0])
			}
			base, err := os.ReadFile(cfg)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(cfg, []byte(strings.Split(string(base), "budget:\n")[0]+budgetYAML(raised)), 0o600); err != nil { //nolint:gosec // G703: the test's own file in t.TempDir()
				t.Fatal(err)
			}
			if tierL = tierLEstimate(t, cfg); readNoteLine.MatchString(tierL) || strings.Contains(tierL, "sinks not evaluated") || strings.Contains(tierL, "to finish") {
				t.Fatalf("at the depth advice %s tier L still reads at tier M's step, leaves sinks out or stops:\n%s", d[0], tierL)
			}
		})
	}
}

// tierLEstimate runs creep estimate at --stability 3 and returns tier L's notes.
func tierLEstimate(t *testing.T, cfg string) string {
	t.Helper()
	code, out, errOut := runScanWith(offlineDeps(t, true), "estimate", "--config", cfg, "--stability", "3")
	if code != exitcode.OK {
		t.Fatalf("exit %d\n%s\n%s", code, out, errOut)
	}
	return out[strings.Index(out, "tier L:"):]
}

// budgetYAML is a config file setting the budget keys given, in name order.
func budgetYAML(b map[string]int) string {
	var s strings.Builder
	s.WriteString("budget:\n")
	for _, k := range slices.Sorted(maps.Keys(b)) {
		fmt.Fprintf(&s, "  %s: %d\n", strings.TrimPrefix(k, "budget."), b[k])
	}
	return s.String()
}

func mustAtoi(t *testing.T, s string) int {
	t.Helper()
	n, err := strconv.Atoi(s)
	if err != nil {
		t.Fatal(err)
	}
	return n
}
