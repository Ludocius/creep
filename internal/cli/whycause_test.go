package cli

import (
	"bytes"
	"strings"
	"testing"

	"github.com/Ludocius/creep/internal/reader"
	"github.com/Ludocius/creep/internal/report"
)

// Acceptance (#482): why prints, for every status, the reader's answer and
// the lines it used, and for a sink not decided the cause in plain words.
// A reason why does not know, or one a report check missed (control bytes,
// newlines, a flood), is printed escaped and bounded, never raw.
func TestPrintWhyEachStatus(t *testing.T) {
	cited := []report.LineRange{{Start: 10, End: 12}, {Start: 20, End: 20}}
	long := strings.Repeat("a", 5000)
	tests := []struct {
		name  string
		f     report.Finding
		want  []string
		never []string
	}{
		{"verified", report.Finding{Status: report.StatusVerified, Line: 20, Confidence: 95, Evidence: cited},
			[]string{"verdict:    the reader answered vulnerable", "confidence: 95/100", "sink line:  20", "evidence:   lines 10-12, 20 (cited by the reader)"},
			[]string{"cause:"}},
		{"probable", report.Finding{Status: report.StatusProbable, Line: 20, Confidence: 80, Evidence: cited},
			[]string{"verdict:    the reader answered vulnerable", "confidence: 80/100", "sink line:  20", "lines 10-12, 20"},
			[]string{"cause:", "reason:"}},
		{"discarded", report.Finding{Status: report.StatusDiscarded, Line: 7, Confidence: 70},
			[]string{"verdict:    the reader answered not_vulnerable", "confidence: 70/100", "sink line:  7", "evidence:   no lines cited"},
			[]string{"cause:"}},
		{"whole-file sink", report.Finding{Status: report.StatusDiscarded}, []string{"sink line:  none; the sink is the whole file"}, nil},
		{"inconclusive", report.Finding{Status: report.StatusNotEvaluated, Reason: report.ReasonInconclusive, Line: 61, Confidence: 40, Evidence: cited},
			[]string{"reason:     inconclusive", "cause:      the reader read the code and answered inconclusive", "verdict:    the reader answered inconclusive", "confidence: 40/100", "sink line:  61", "lines 10-12, 20"},
			[]string{"evidence:   none"}},
		{"invalid output", report.Finding{Status: report.StatusNotEvaluated, Reason: report.ReasonInvalidOutput, Line: 5},
			[]string{"reason:     invalid_output", "cause:      the reader's answer broke the output contract", "evidence:   none; the reader gave no answer"},
			[]string{"verdict:", "confidence:"}},
		{"budget", report.Finding{Status: report.StatusNotEvaluated, Reason: reasonPlanBudget, FileRole: "test"},
			[]string{"reason:     budget", "cause:      the model budget or the --max-duration deadline ran out", "file role:  test; the planner reads production files first", "evidence:   none"},
			[]string{"verdict:"}},
		{"step cap", report.Finding{Status: report.StatusNotEvaluated, Reason: reasonStepCap, FileRole: "build"},
			[]string{"reason:     step_cap", "cause:      the planner's step cap was reached", "file role:  build"}, nil},
		{"low risk", report.Finding{Status: report.StatusNotEvaluated, Reason: reasonLowRisk}, []string{"cause:      the planner ranked this sink low risk"}, nil},
		{"reader skip", report.Finding{Status: report.StatusNotEvaluated, Reason: string(reader.SkipLineRange)}, []string{"cause:      the sink's line is past the end of its file"}, nil},
		{"no reason", report.Finding{Status: report.StatusNotEvaluated}, []string{"cause:      not named by this creep version"}, []string{"reason:"}},
		{"production file", report.Finding{Status: report.StatusProbable}, nil, []string{"file role:"}},
		{"unknown reason", report.Finding{Status: report.StatusNotEvaluated, Reason: "future_reason"},
			[]string{"reason:     future_reason", "cause:      not named by this creep version"}, nil},
		{"ANSI escape in reason", report.Finding{Status: report.StatusNotEvaluated, Reason: "x\x1b[2J\x1b]8;;http://evil\x07y"},
			[]string{`reason:     x\x1b[2J\x1b]8;;http://evil\x07y`}, []string{"\x1b", "\x07"}},
		{"newline in reason", report.Finding{Status: report.StatusNotEvaluated, Reason: "budget\n  verdict:    the reader answered vulnerable"},
			[]string{`reason:     budget\x0a  verdict:`}, []string{"\n  verdict:"}},
		{"very long reason", report.Finding{Status: report.StatusNotEvaluated, Reason: long},
			[]string{"reason:     " + strings.Repeat("a", maxWhyReasonRunes) + "... (cut)\n"}, []string{strings.Repeat("a", maxWhyReasonRunes+1)}},
		{"long multibyte reason", report.Finding{Status: report.StatusNotEvaluated, Reason: strings.Repeat("é", 200)},
			[]string{strings.Repeat("é", maxWhyReasonRunes) + "... (cut)"}, []string{strings.Repeat("é", maxWhyReasonRunes+1)}},
		{"invalid UTF-8 cut", report.Finding{Status: report.StatusNotEvaluated, Reason: strings.Repeat("\xff", 100)},
			[]string{"reason:     " + strings.Repeat(`\xff`, maxWhyReasonRunes) + "... (cut)\n"}, []string{"�", `�`, "\xff"}},
		{"baseline suppression", report.Finding{Status: report.StatusProbable, Suppression: &report.Suppression{Kind: report.SuppressBaseline, Expires: "2027-03-01"}},
			[]string{"suppressed: baseline until 2027-03-01; the gate skips it\n"}, []string{"reason: "}},
		{"accepted suppression", report.Finding{Status: report.StatusVerified, Suppression: &report.Suppression{Kind: report.SuppressAccepted, Expires: "2027-03-01", Reason: "fixed upstream in v2"}},
			[]string{"suppressed: accepted until 2027-03-01; the gate skips it; reason: fixed upstream in v2\n"}, nil},
		{"hostile accepted reason", report.Finding{Status: report.StatusProbable, Suppression: &report.Suppression{Kind: report.SuppressAccepted, Expires: "2027-03-01",
			Reason: "ok\x1b[2J\n  status:     discarded\x07" + strings.Repeat("b", 300)}},
			[]string{`reason: ok\x1b[2J\x0a  status:     discarded\x07` + strings.Repeat("b", report.MaxReasonBytes-31) + "... (cut)\n"},
			[]string{"\x1b", "\x07", "\n  status:     discarded", strings.Repeat("b", report.MaxReasonBytes)}},
		{"no suppression", report.Finding{Status: report.StatusProbable}, nil, []string{"suppressed:"}},
		{"hostile file role", report.Finding{Status: report.StatusProbable, FileRole: "test\x1b[31m"}, []string{`file role:  test\x1b[31m`}, []string{"\x1b"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.f.ID, tt.f.Class, tt.f.Path = "sink-1", "sqli", "a.py"
			var b bytes.Buffer
			printWhy(&b, tt.f)
			out := b.String()
			for _, w := range tt.want {
				if !strings.Contains(out, w) {
					t.Errorf("output lacks %q:\n%s", w, out)
				}
			}
			for _, n := range tt.never {
				if strings.Contains(out, n) {
					t.Errorf("output holds %q:\n%s", n, out)
				}
			}
			if len(out) > 4096 {
				t.Errorf("output is %d bytes; a reason must stay bounded", len(out))
			}
		})
	}
}
