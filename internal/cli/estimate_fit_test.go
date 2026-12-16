package cli

import (
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Ludocius/creep/internal/config"
	"github.com/Ludocius/creep/internal/estimate"
	"github.com/Ludocius/creep/internal/exitcode"
)

var adviceValue = regexp.MustCompile(`(budget\.max_(?:calls|tokens|seconds)): (\d+)`)

// Acceptance (#473): the values an over-budget estimate prints complete
// the run. A second estimate with the largest value printed for each key
// plans every sink, prints no advice and predicts no budget stop; a budget
// that already fits prints no advice at all. The estimate's own deadline
// is stretched (#533): the advice is arithmetic over the configured
// budget, so a slow runner must not cut the estimate that prints it, and
// the second estimate must still arm the advised budget.max_seconds.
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
			out, _ := estimateUnhurried(t, cfg)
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
			out, armed := estimateUnhurried(t, cfg)
			for _, absent := range []string{"to finish", "reason budget", "over budget"} {
				if strings.Contains(out, absent) {
					t.Errorf("with %v the estimate still prints %q:\n%s", need, absent, out)
				}
			}
			if n, ok := need[estimate.KeyMaxSeconds]; ok && armed != time.Duration(n)*time.Second {
				t.Errorf("the second estimate armed a %v deadline, want the advised %d s", armed, n)
			}
		})
	}
}

func estimateOK(t *testing.T, cfg string) string {
	t.Helper()
	return estimateExitOK(t, offlineDeps(t, true), cfg)
}

func estimateExitOK(t *testing.T, deps scanDeps, cfg string) string {
	t.Helper()
	code, out, errOut := runScanWith(deps, "estimate", "--config", cfg)
	if code != exitcode.OK {
		t.Fatalf("exit %d\n%s\n%s", code, out, errOut)
	}
	return out
}

// estimateUnhurried runs an estimate whose deadline no machine reaches and
// returns the deadline its budget.max_seconds asked for.
func estimateUnhurried(t *testing.T, cfg string) (out string, armed time.Duration) {
	t.Helper()
	deps := offlineDeps(t, true)
	deps.estimateWall = func(limit time.Duration) time.Duration {
		armed = limit
		return time.Hour
	}
	return estimateExitOK(t, deps, cfg), armed
}

// Protection (#533): only a test stretches the estimate's deadline; with
// no seam set, as in production, it arms budget.max_seconds as configured.
func TestEstimateDeadlineArmsTheBudget(t *testing.T) {
	if got := productionDeps().estimateDeadline(time.Second); got != time.Second {
		t.Fatalf("production arms a %v deadline for 1 s", got)
	}
	stretch := func(time.Duration) time.Duration { return time.Hour }
	largest := time.Duration(config.MaxScanSeconds) * time.Second
	tests := []struct {
		name  string
		wall  func(time.Duration) time.Duration
		limit time.Duration
		want  time.Duration
	}{
		{"no seam arms the budget", nil, time.Second, time.Second},
		{"no seam keeps a zero budget", nil, 0, 0},
		{"no seam keeps the largest budget", nil, largest, largest},
		{"a test seam stretches it", stretch, time.Second, time.Hour},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := (scanDeps{estimateWall: tt.wall}).estimateDeadline(tt.limit); got != tt.want {
				t.Errorf("deadline %v, want %v", got, tt.want)
			}
		})
	}
}

// manySinks is a Flask app with n command-injection sinks, one per route.
func manySinks(n int) string {
	var b strings.Builder
	b.WriteString("from flask import Flask, request\nimport os\napp = Flask(__name__)\n")
	for i := range n {
		fmt.Fprintf(&b, "\n@app.route(\"/r%d\")\ndef r%d():\n    return str(os.system(request.args[\"c\"]))\n", i, i)
	}
	return b.String()
}

var stepCapLine = regexp.MustCompile(`(\d+) sinks are past the tier's step cap`)

// Regression (#473 audit A2): when the token budget runs out before the
// step cap, the planner marks every sink left out budget, the ones past the
// cap included. The step cap line counts those from the plan with no token
// limit, so it appears whether or not tokens bind first, and the advice
// asks only for the sinks the cap lets in.
func TestEstimateStepCapBehindTokenBudget(t *testing.T) {
	const sinks = 40 // tier S plans at most 32
	tests := []struct {
		name   string
		budget string
	}{
		{"tokens bind first", "budget:\n  max_tokens: 50000\n"},
		{"step cap binds first", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := scanRepo(t, map[string]string{"app.py": manySinks(sinks)}, tt.budget)
			out := estimateOK(t, cfg)
			tierS := out[strings.Index(out, "tier S:"):strings.Index(out, "tier M:")]
			m := stepCapLine.FindStringSubmatch(tierS)
			if m == nil || m[1] != strconv.Itoa(sinks-32) {
				t.Fatalf("tier S step cap line %v, want %d sinks past the cap:\n%s", m, sinks-32, tierS)
			}
			if strings.Contains(out[strings.Index(out, "tier M:"):], "step cap") {
				t.Errorf("tiers M and L reach every sink, yet name the step cap:\n%s", out)
			}
		})
	}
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
