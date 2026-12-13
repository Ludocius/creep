package cli

import (
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/Ludocius/creep/internal/config"
	"github.com/Ludocius/creep/internal/exitcode"
)

// Acceptance (#473): a need just under or at a limit prints nothing, one
// over it names the key, the least value that fits and the current one,
// where to set it, and the subdirectory option.
func TestFitAdvice(t *testing.T) {
	limits := config.Budget{MaxCalls: 500, MaxTokens: 2_000_000, MaxSeconds: 7200}
	fits := budgetFit{calls: 499, tokens: 1_999_999, seconds: 7199}
	tests := []struct {
		name   string
		fit    budgetFit
		limits config.Budget
		want   []string // empty: no advice
		absent []string
	}{
		{"every need just under", fits, limits, nil, nil},
		{"every need at its limit", budgetFit{calls: 500, tokens: 2_000_000, seconds: 7200}, limits, nil, nil},
		{"calls over", budgetFit{calls: 501, tokens: 1, seconds: 1}, limits, []string{"budget.max_calls: 501 (now 500)"}, []string{"budget.max_tokens", "budget.max_seconds"}},
		{"tokens over", budgetFit{calls: 1, tokens: 2_000_001, seconds: 1}, limits, []string{"budget.max_tokens: 2000001 (now 2000000)"}, []string{"budget.max_calls", "budget.max_seconds"}},
		{"seconds over", budgetFit{calls: 1, tokens: 1, seconds: 7201}, limits, []string{"budget.max_seconds: 7201 at 5s per call (now 7200)"}, []string{"budget.max_calls", "budget.max_tokens", "past its maximum"}},
		{"seconds past the largest deadline", budgetFit{calls: 1, tokens: 1, seconds: config.MaxScanSeconds + 1}, limits, []string{fmt.Sprintf("past its maximum %d, so scan less", config.MaxScanSeconds)}, nil},
		{"seconds at the largest deadline", budgetFit{seconds: config.MaxScanSeconds}, config.Budget{MaxSeconds: config.MaxScanSeconds - 1}, []string{fmt.Sprintf("budget.max_seconds: %d at", config.MaxScanSeconds)}, []string{"past its maximum"}},
		{"all three over", budgetFit{calls: 1310, tokens: 12_500_000, seconds: 7300}, limits, []string{"budget.max_calls: 1310", "budget.max_tokens: 12500000", "budget.max_seconds: 7300"}, nil},
		{"unset limits cap nothing", budgetFit{calls: 1 << 20, tokens: 1 << 30, seconds: 1 << 20}, config.Budget{}, nil, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := strings.Join(fitAdvice(tt.fit, tt.limits), "\n")
			if len(tt.want) == 0 {
				if got != "" {
					t.Fatalf("advice %q, want none", got)
				}
				return
			}
			for _, want := range append(tt.want, "to finish, set at least", "~/.creep/config.yaml) or the policy", "creep.yaml can only lower them", "lower bounds", "run creep from a subdirectory", "--changed") {
				if !strings.Contains(got, want) {
					t.Errorf("advice lacks %q:\n%s", want, got)
				}
			}
			for _, absent := range tt.absent {
				if strings.Contains(got, absent) {
					t.Errorf("advice names %q:\n%s", absent, got)
				}
			}
		})
	}
}

var adviceValue = regexp.MustCompile(`(budget\.max_(?:calls|tokens|seconds)): (\d+)`)

// Acceptance (#473): the values an over-budget estimate prints complete
// the run. A second estimate with the largest value printed for each key
// plans every sink, prints no advice and predicts no budget stop; a budget
// that already fits prints no advice at all.
func TestEstimateAdviceCompletesTheRun(t *testing.T) {
	tests := []struct {
		name   string
		budget string
	}{
		{"tokens", "budget:\n  max_tokens: 6000\n"},
		{"calls", "budget:\n  max_calls: 1\n"},
		{"seconds", "budget:\n  max_seconds: 1\n"},
		{"all three", "budget:\n  max_tokens: 6000\n  max_calls: 1\n  max_seconds: 1\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := scanRepo(t, map[string]string{"app.py": "@flask"}, tt.budget)
			out := estimateOK(t, cfg)
			if !strings.Contains(out, "to finish, set at least") || !strings.Contains(out, "run creep from a subdirectory") {
				t.Fatalf("over-budget estimate gives no advice:\n%s", out)
			}
			need := map[string]int{}
			for _, m := range adviceValue.FindAllStringSubmatch(out, -1) {
				n, err := strconv.Atoi(m[2])
				if err != nil {
					t.Fatal(err)
				}
				need[m[1]] = max(need[m[1]], n)
			}
			raised := "budget:\n"
			for key, n := range need {
				raised += fmt.Sprintf("  %s: %d\n", strings.TrimPrefix(key, "budget."), n)
			}
			base, err := os.ReadFile(cfg)
			if err != nil {
				t.Fatal(err)
			}
			kept := strings.Split(string(base), "budget:\n")[0]
			// G703: cfg is the test's own file inside t.TempDir().
			if err := os.WriteFile(cfg, []byte(kept+raised), 0o600); err != nil { //nolint:gosec
				t.Fatal(err)
			}
			out = estimateOK(t, cfg)
			for _, absent := range []string{"to finish", "reason budget", "over budget."} {
				if strings.Contains(out, absent) {
					t.Errorf("with %v the estimate still prints %q:\n%s", need, absent, out)
				}
			}
		})
	}
}

func estimateOK(t *testing.T, cfg string) string {
	t.Helper()
	code, out, errOut := runScanWith(offlineDeps(t, true), "estimate", "--config", cfg)
	if code != exitcode.OK {
		t.Fatalf("exit %d\n%s\n%s", code, out, errOut)
	}
	return out
}

// The default budget fits a small repository: no advice, no step cap note.
func TestEstimateDefaultBudgetGivesNoAdvice(t *testing.T) {
	cfg := scanRepo(t, map[string]string{"app.py": "@flask"}, "")
	out := estimateOK(t, cfg)
	for _, absent := range []string{"to finish", "step cap", "scan less"} {
		if strings.Contains(out, absent) {
			t.Errorf("estimate prints %q:\n%s", absent, out)
		}
	}
}
