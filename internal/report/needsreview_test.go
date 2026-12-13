package report

import (
	"reflect"
	"strings"
	"testing"
)

// Acceptance (#480): Markdown and HTML list the sinks the model read
// without a verdict (inconclusive, invalid_output) in their own section,
// with the lines it cited, so a reviewer can check them by hand; no other
// finding is listed there, and a run without one gets no section.
func TestNeedsReviewSection(t *testing.T) {
	inconclusive := Finding{ID: "f6", Class: "ssrf", Status: StatusNotEvaluated, Path: "web/Preview.kt", Line: 13,
		Reason: ReasonInconclusive, Confidence: 60, Evidence: []LineRange{{7, 9}, {13, 13}}}
	invalid := Finding{ID: "f7", Class: "sqli", Status: StatusNotEvaluated, Path: "app/db.py", Line: 3, Reason: ReasonInvalidOutput}
	hostile := Finding{ID: "f8", Class: "ssrf", Status: StatusNotEvaluated, Path: hostilePaths[0], Line: 2, Reason: ReasonInconclusive}
	tests := []struct {
		name    string
		add     []Finding
		listed  []string // finding IDs NeedsReview returns, in order
		md      []string
		html    []string
		notInMD []string
	}{
		{
			name:    "no undecided sink, no section",
			notInMD: []string{"Needs manual review"},
		},
		{
			name:   "inconclusive and invalid output listed with cited lines",
			add:    []Finding{inconclusive, invalid},
			listed: []string{"f7", "f6"}, // report order: by path
			md: []string{
				"## Needs manual review\n\n2 sinks were read by the model without a verdict",
				"| `f6` | `ssrf` | `web/Preview.kt:13` | `inconclusive` | 7-9, 13 |",
				"| `f7` | `sqli` | `app/db.py:3` | `invalid output` | none |",
			},
			html: []string{"<h2>Needs manual review</h2>", "<td>7-9, 13</td>"},
		},
		{
			name:   "one sink reads singular",
			add:    []Finding{invalid},
			listed: []string{"f7"},
			md:     []string{"1 sink was read by the model without a verdict"},
		},
		{
			// A path from the repository stays a code span: it cannot
			// break the table or add markup.
			name:   "hostile path escaped",
			add:    []Finding{hostile},
			listed: []string{"f8"},
			md:     []string{"| `f8` | `ssrf` | ``app/`tick`\\|pipe.py:2`` | `inconclusive` | none |"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			in := sampleInput(t, false)
			in.Findings = append(in.Findings, tt.add...)
			r := newTestReport(t, in)
			var ids []string
			for _, f := range NeedsReview(r.Findings) {
				ids = append(ids, f.ID)
			}
			if !reflect.DeepEqual(ids, tt.listed) {
				t.Fatalf("NeedsReview = %v, want %v", ids, tt.listed)
			}
			got := render(t, r)
			for ext, want := range map[string][]string{"md": tt.md, "html": tt.html} {
				for _, w := range want {
					if !strings.Contains(string(got[ext]), w) {
						t.Errorf("%s lacks %q:\n%s", ext, w, got[ext])
					}
				}
			}
			for _, w := range tt.notInMD {
				if strings.Contains(string(got["md"]), w) || strings.Contains(string(got["html"]), w) {
					t.Errorf("report holds %q", w)
				}
			}
		})
	}
}

// Only a not-evaluated finding with one of the two reasons needs review: a
// decided finding keeps its verdict whatever its reason field says, and
// the run's other skip reasons are coverage, listed elsewhere.
func TestNeedsReviewSelects(t *testing.T) {
	tests := []struct {
		name string
		f    Finding
		want bool
	}{
		{"inconclusive", Finding{Status: StatusNotEvaluated, Reason: ReasonInconclusive}, true},
		{"invalid output", Finding{Status: StatusNotEvaluated, Reason: ReasonInvalidOutput}, true},
		{"step cap", Finding{Status: StatusNotEvaluated, Reason: "step_cap"}, false},
		{"budget", Finding{Status: StatusNotEvaluated, Reason: "budget"}, false},
		{"no reason", Finding{Status: StatusNotEvaluated}, false},
		{"probable", Finding{Status: StatusProbable, Reason: ReasonInconclusive}, false},
		{"discarded", Finding{Status: StatusDiscarded, Reason: ReasonInvalidOutput}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := len(NeedsReview([]Finding{tt.f})) == 1; got != tt.want {
				t.Errorf("needs review = %v, want %v", got, tt.want)
			}
		})
	}
}
