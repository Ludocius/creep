package cli

import (
	"errors"
	"math"
	"math/rand/v2"
	"testing"

	"github.com/Ludocius/creep/internal/calibrate"
	"github.com/Ludocius/creep/internal/config"
	"github.com/Ludocius/creep/internal/discover"
	"github.com/Ludocius/creep/internal/exitcode"
	"github.com/Ludocius/creep/internal/planner"
)

// plannedLeft is how many of sinks high-risk sinks a tier plans at the
// default step cost when the run has left what left says.
func plannedLeft(t *testing.T, tier calibrate.Tier, left budgetLeft, samples int, hinted bool, sinks int) (int, planner.Budget) {
	t.Helper()
	return plannedLeftBy(t, tier, left, samples, hinted, false, sinks)
}

// plannedLeftBy is plannedLeft for an HTTP or a command model (command),
// the budget built as planAndRead builds it.
func plannedLeftBy(t *testing.T, tier calibrate.Tier, left budgetLeft, samples int, hinted, command bool, sinks int) (int, planner.Budget) {
	t.Helper()
	ptier, rtier, err := planReadTiers(tier)
	if err != nil {
		t.Fatal(err)
	}
	in := highRiskSinks(sinks)
	in.Tier = ptier
	in.Budget = leftBudget(hintedBudget(planBudget(config.Defaults().Budget.MaxTokens, rtier, samples, command), hinted, samples, command), left, samples)
	p, err := planner.Build(in)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Hypotheses)+len(p.Skipped) != sinks {
		t.Fatalf("plan lists %d of %d sinks", len(p.Hypotheses)+len(p.Skipped), sinks)
	}
	return len(p.Hypotheses), in.Budget
}

// Acceptance (#544): the planner plans against what the run has left at
// plan time, tokens and calls, never more than budget.max_tokens. At the
// default budget tier L pays for 580 steps (3,445 tokens each), so
// max_calls 500 is what binds a fresh run; what calibration and discovery
// spent lowers both.
func TestLeftBudgetPlansWhatIsLeft(t *testing.T) {
	d := config.Defaults().Budget
	tests := []struct {
		name    string
		tier    calibrate.Tier
		left    budgetLeft
		samples int
		want    int
	}{
		{"fresh run: max_calls binds tier L", calibrate.TierL, budgetLeft{d.MaxTokens, d.MaxCalls}, 1, 500},
		{"discovery spent tokens", calibrate.TierL, budgetLeft{d.MaxTokens - 1_000_000, d.MaxCalls}, 1, 290},
		{"calibration and discovery spent calls", calibrate.TierL, budgetLeft{d.MaxTokens, d.MaxCalls - 120}, 1, 380},
		{"calls count every sample", calibrate.TierL, budgetLeft{d.MaxTokens, 301}, 2, 150},
		{"tokens bind before calls", calibrate.TierL, budgetLeft{3445*7 + 3444, d.MaxCalls}, 1, 7},
		{"tier M under its step cap", calibrate.TierM, budgetLeft{d.MaxTokens, 100}, 1, 100},
		{"tier S keeps its step cap", calibrate.TierS, budgetLeft{d.MaxTokens, d.MaxCalls}, 1, 32},
		{"more left than configured never raises", calibrate.TierL, budgetLeft{math.MaxInt32, math.MaxInt32}, 1, 580},
		{"one call short of a step", calibrate.TierL, budgetLeft{d.MaxTokens, 1}, 2, 0},
		{"no tokens left", calibrate.TierL, budgetLeft{0, d.MaxCalls}, 1, 0},
		{"no calls left", calibrate.TierL, budgetLeft{d.MaxTokens, 0}, 1, 0},
		{"overspent tokens", calibrate.TierL, budgetLeft{-5, d.MaxCalls}, 1, 0},
		{"negative calls", calibrate.TierL, budgetLeft{d.MaxTokens, -1}, 1, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got, _ := plannedLeft(t, tt.tier, tt.left, tt.samples, false, 2000); got != tt.want {
				t.Errorf("planned %d sinks, want %d", got, tt.want)
			}
		})
	}
}

// A zero step stays zero, so planner.Build still refuses it (fails closed).
func TestLeftBudgetKeepsZeroStep(t *testing.T) {
	if b := leftBudget(planner.Budget{Tokens: 100}, budgetLeft{100, 100}, 1); b.StepTokens != 0 || b.Tokens != 100 {
		t.Fatalf("budget %+v, want it unchanged", b)
	}
}

// Property (#544): whatever is left, the step cost, tier, samples and hint,
// a plan never needs more tokens or calls than are left, nor more than the
// budget planned without the cap, and plans exactly what all allow.
func TestLeftBudgetNeverPlansPastWhatIsLeft(t *testing.T) {
	rng := rand.New(rand.NewPCG(544, 1)) //nolint:gosec // G404: a fixed seed keeps the property test reproducible
	tiers := []calibrate.Tier{calibrate.TierS, calibrate.TierM, calibrate.TierL}
	for i := range 400 {
		tier, samples, hinted := tiers[rng.IntN(3)], rng.IntN(8), rng.IntN(2) == 0
		left := budgetLeft{tokens: rng.IntN(3_000_000) - 1000, calls: rng.IntN(1500) - 10}
		got, b := plannedLeft(t, tier, left, samples, hinted, 1100)
		n := min(max(samples, 1), maxStability)
		if got > 0 && (got*int(b.StepTokens) > left.tokens || got*n > left.calls) {
			t.Fatalf("case %d (%s, %d samples, left %+v): %d sinks at %d tokens and %d calls each", i, tier, samples, left, got, b.StepTokens, n)
		}
		full, fb := plannedLeft(t, tier, budgetLeft{math.MaxInt32, math.MaxInt32}, samples, hinted, 1100)
		want := min(full, max(left.tokens, 0)/int(fb.StepTokens), max(left.calls, 0)/n)
		if got != want {
			t.Fatalf("case %d (%s, %d samples, left %+v): planned %d, want %d", i, tier, samples, left, got, want)
		}
	}
}

// Acceptance (#544): with nothing left the plan holds no hypothesis, every
// sink is listed budget, and the run ends incomplete for budget (exit 4).
func TestNothingLeftEndsIncompleteForBudget(t *testing.T) {
	for _, left := range []budgetLeft{{0, 500}, {2_000_000, 0}, {-1, -1}} {
		rs := repoScan{
			res: discover.Result{
				Routes: []discover.Route{{ID: 1, Methods: discover.AllMethods}},
				Sinks:  []discover.Sink{{ID: 1, Route: 1, Line: 3, Kind: discover.SinkShell, DynamicArg: true}},
			},
			paths: []string{"app.js"},
		}
		findings := baseFindings(rs)
		_, rtier, err := planReadTiers(calibrate.TierL)
		if err != nil {
			t.Fatal(err)
		}
		plan, err := planSinks(rs, planner.TierL, leftBudget(planBudget(2_000_000, rtier, 1, false), left, 1), findings, nil)
		if err != nil {
			t.Fatal(err)
		}
		reason := incompleteReason("", findings, nil)
		if len(plan.Hypotheses) != 0 || reason != reasonPlanBudget || exitcode.ForReport(true, false) != exitcode.Incomplete {
			t.Fatalf("left %+v: %d hypotheses, reason %q", left, len(plan.Hypotheses), reason)
		}
	}
}

// Acceptance (#544): a scan plans against what the gateway has left and
// records it; a resumed run, whose gateway is charged with the reader calls
// it serves from recordings, plans what the run recorded, never past the
// configured limits; a damaged record refuses the resume (exit 2).
func TestPlanLeft(t *testing.T) {
	tests := []struct {
		name     string
		steps    []string // the resumed run's finished steps
		link     func() (int, int)
		want     budgetLeft
		wantStep string
		refused  bool
	}{
		{"scan reads the gateway", nil, func() (int, int) { return 1200, 7 }, budgetLeft{1200, 7}, "plan:1200:7", false},
		{"scan with an overspent gateway", nil, func() (int, int) { return 0, 3 }, budgetLeft{0, 3}, "plan:0:3", false},
		{"link with no gateway budget", nil, nil, budgetLeft{5000, 9}, "plan:5000:9", false},
		{"resume plans what the run planned", []string{"tier:L", "plan:4000:8"}, func() (int, int) { return 10, 1 }, budgetLeft{4000, 8}, "", false},
		{"resume never passes the limits", []string{"plan:2147483647:2147483647"}, nil, budgetLeft{5000, 9}, "", false},
		{"resume interrupted before the plan reads the gateway", []string{"tier:L"}, func() (int, int) { return 300, 2 }, budgetLeft{300, 2}, "plan:300:2", false},
		{"damaged step", []string{"plan:12"}, nil, budgetLeft{}, "", true},
		{"negative step", []string{"plan:-1:5"}, nil, budgetLeft{}, "", true},
		{"step past 2^31-1", []string{"plan:2147483648:5"}, nil, budgetLeft{}, "", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := resumedSession(t, 7, tt.steps)
			s.cfg.Budget.MaxTokens, s.cfg.Budget.MaxCalls = 5000, 9
			s.link.left = tt.link
			got, err := s.planLeft()
			var refusal *resumeRefusal
			if tt.refused != errors.As(err, &refusal) || tt.refused != (s.resume.refused != nil) {
				t.Fatalf("err %v, refused %v; want refused %v", err, s.resume.refused, tt.refused)
			}
			if tt.refused {
				if refusal.ExitCode() != exitcode.ConfigError {
					t.Fatalf("exit %d, want %d", refusal.ExitCode(), exitcode.ConfigError)
				}
				return
			}
			if err != nil || got != tt.want {
				t.Fatalf("left %+v, %v; want %+v", got, err, tt.want)
			}
			recorded := s.run.Summary().Steps
			if tt.wantStep == "" && len(recorded) != 0 || tt.wantStep != "" && (len(recorded) != 1 || recorded[0] != tt.wantStep) {
				t.Fatalf("recorded %v, want %q", recorded, tt.wantStep)
			}
		})
	}
}

// Acceptance (#544): estimate plans as the scan does, against what the
// requests before the plan leave, and its advice covers both the calls and
// tokens before the plan and every step the plan needs.
func TestEstimatePlansWhatIsLeft(t *testing.T) {
	est := &estimateRun{cfg: config.Config{Budget: config.Budget{MaxTokens: 10_000, MaxCalls: 20}}}
	tests := []struct {
		name string
		pre  requestMeasure
		want budgetLeft
	}{
		{"nothing before the plan", requestMeasure{}, budgetLeft{10_000, 20}},
		{"discovery spent", requestMeasure{calls: 6, cached: 2, settled: 4000}, budgetLeft{6000, 16}},
		{"cached calls are free", requestMeasure{calls: 5, cached: 5}, budgetLeft{10_000, 20}},
		{"past the budget", requestMeasure{calls: 30, settled: 12_000}, budgetLeft{-2000, -10}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := est.leftAfter(tt.pre); got != tt.want {
				t.Fatalf("left %+v, want %+v", got, tt.want)
			}
		})
	}
	// Ten planned steps of 500 tokens after 6 calls settling to 4,000: the
	// plan needs 16 calls and 9,000 tokens even if its reads are cached.
	tier := tierEstimate{tier: calibrate.TierM, prePlan: requestMeasure{calls: 6, settled: 4000},
		room: budgetRoom{unplanned: 4, stepTokens: 500, planTokens: 5000, planSteps: 10}}
	f := est.fit(tier, requestMeasure{calls: 6, settled: 4000})
	if f.calls != 16 || f.tokens < 9000 {
		t.Fatalf("fit %+v, want 16 calls and at least 9000 tokens", f)
	}
}
