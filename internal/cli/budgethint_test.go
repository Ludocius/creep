package cli

import (
	"bytes"
	"strings"
	"testing"

	"github.com/Ludocius/creep/internal/calibrate"
	"github.com/Ludocius/creep/internal/config"
	"github.com/Ludocius/creep/internal/estimate"
	"github.com/Ludocius/creep/internal/report"
)

// Acceptance (#473): a run that stopped for its budget names the three
// budget keys with their values, where to raise them, creep estimate and
// the subdirectory option; a step cap stop says no budget raises it. The
// hint follows the incomplete mark on stdout in text and on stderr beside
// another format's report, and any other reason, or a complete run, gets
// none.
func TestIncompleteHint(t *testing.T) {
	b := config.Budget{MaxCalls: 500, MaxTokens: 2_000_000, MaxSeconds: 7200}
	budgetHint := []string{"budget.max_calls (500)", "budget.max_tokens (2000000)", "budget.max_seconds (7200)", "creep estimate prints the values", "~/.creep/config.yaml) or the policy", "creep.yaml can only lower them", "run creep from a subdirectory", "--changed"}
	tests := []struct {
		name       string
		reason     string
		incomplete bool
		format     string
		want       []string // empty: no hint
		project    map[string]bool
	}{
		{"budget, text", reasonPlanBudget, true, "text", budgetHint, nil},
		{"budget, json on stderr", reasonPlanBudget, true, "json", budgetHint, nil},
		{"budget lowered by creep.yaml", reasonPlanBudget, true, "text", append([]string{"the repository's creep.yaml lowered budget.max_calls and budget.max_seconds, so neither the user file nor the policy's defaults raise it", "pass --config <file>"}, budgetHint...), map[string]bool{estimate.KeyMaxCalls: true, estimate.KeyMaxSeconds: true}},
		{"step cap", reasonStepCap, true, "text", []string{"step cap stopped the plan, and no budget raises it", "run creep from a subdirectory", "--changed"}, map[string]bool{estimate.KeyMaxCalls: true}},
		{"other reason", string(report.SkipTooLarge), true, "text", nil, map[string]bool{estimate.KeyMaxCalls: true}},
		{"reason with control characters", "budget\x1b[2J", true, "text", nil, nil},
		{"complete run", "", false, "text", nil, map[string]bool{estimate.KeyMaxCalls: true}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rep := &report.Report{Run: report.RunInfo{Incomplete: tt.incomplete, Reason: tt.reason}}
			var out, errOut bytes.Buffer
			if err := printScan(env{stdout: &out, stderr: &errOut}, tt.format, estimate.Limits{Budget: b, FromProject: tt.project}, calibrate.Calibration{}, rep, nil, ""); err != nil {
				t.Fatal(err)
			}
			text := out.String()
			if tt.format != "text" {
				text = errOut.String()
			}
			if len(tt.want) == 0 {
				if strings.Contains(text, "budget.max_") || strings.Contains(text, "step cap") {
					t.Errorf("hint printed:\n%s", text)
				}
				return
			}
			mark := strings.Index(text, "INCOMPLETE RUN")
			if mark < 0 {
				t.Fatalf("no incomplete mark:\n%s", text)
			}
			for _, want := range tt.want {
				if i := strings.Index(text, want); i < mark {
					t.Errorf("hint lacks %q after the mark:\n%s", want, text)
				}
			}
		})
	}
}
