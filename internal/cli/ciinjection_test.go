package cli

import (
	"fmt"
	"slices"
	"testing"

	"github.com/Ludocius/creep/internal/calibrate"
	"github.com/Ludocius/creep/internal/discover"
	"github.com/Ludocius/creep/internal/filerole"
	"github.com/Ludocius/creep/internal/planner"
	"github.com/Ludocius/creep/internal/report"
)

// ciInjectionWorkflow pastes an issue title into a step's script (#563);
// its only sink is line 9. The checkout ref and the "$TITLE" use are safe.
const ciInjectionWorkflow = `on: issues
jobs:
  label:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@11bd71901bbe5b1630ceea73d27597364c9af683 # v4.2.2
        with:
          ref: ${{ github.sha }}
      - run: echo "${{ github.event.issue.title }}" | ./label.sh
      - run: echo "$TITLE"
`

// Acceptance (#563, through the CLI as in TestPartialBudgetSpentOnProduction):
// with a model that proposes nothing but the canary, the tripwire alone
// finds the workflow's injection, and a budget that covers only the
// production sinks plans it with them while the test file's sink is left
// not evaluated for budget.
func TestCIInjectionFoundByTripwireAndPlanned(t *testing.T) {
	scanRepo(t, map[string]string{
		".github/workflows/test-label.yml": ciInjectionWorkflow,
		"app.py":                           "@flask",
		"tests/test_app.py":                "import os\nos.system(cmd)\n",
	}, "")
	rs := discoverHere(t, &fakeModel{}, calibrate.TierM)
	var ci, production []string
	for _, s := range rs.res.Sinks {
		path := rs.paths[s.File]
		if path == ".github/workflows/test-label.yml" {
			ci = append(ci, sinkKey(path, s))
			if s.Line != 9 || s.Kind != discover.SinkShell || s.Origin != discover.OriginTripwire {
				t.Errorf("workflow sink %+v, want a tripwire shell sink on line 9", s)
			}
		}
		if filerole.Of(path) == planner.RoleProduction {
			production = append(production, sinkKey(path, s))
		}
	}
	if len(ci) != 1 || len(production) < 2 {
		t.Fatalf("workflow sinks %v, production sinks %v; want one workflow sink beside the app's", ci, production)
	}
	findings := baseFindings(rs)
	budget := planner.Budget{Tokens: uint32(len(production)), StepTokens: 1} //nolint:gosec // G115: a handful of test sinks
	plan, err := planSinks(rs, planner.TierL, budget, findings, nil)
	if err != nil {
		t.Fatal(err)
	}
	var planned []string
	for _, h := range plan.Hypotheses {
		s := rs.res.Sinks[sinkIndex(h.Sink)]
		planned = append(planned, sinkKey(rs.paths[s.File], s))
	}
	slices.Sort(planned)
	slices.Sort(production)
	if !slices.Equal(slices.Compact(planned), production) {
		t.Fatalf("planned %v, want the production and CI sinks %v", planned, production)
	}
	left := 0
	for _, f := range findings {
		if f.Path != "tests/test_app.py" {
			continue
		}
		left++
		if f.Status != report.StatusNotEvaluated || f.Reason != reasonPlanBudget {
			t.Errorf("test sink %+v, want not evaluated for budget", f)
		}
	}
	if left == 0 {
		t.Error("the test file has no sink; the budget check would be vacuous")
	}
}

func sinkKey(path string, s discover.Sink) string {
	return fmt.Sprintf("%s:%d sink %d", path, s.Line, s.ID)
}
