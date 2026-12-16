package cli

import (
	"slices"
	"testing"

	"github.com/Ludocius/creep/internal/discover"
	"github.com/Ludocius/creep/internal/filerole"
	"github.com/Ludocius/creep/internal/planner"
	"github.com/Ludocius/creep/internal/report"
)

// TestPartialBudgetSpentOnProduction is the field case of #479 through the
// CLI: discovery numbers files, and so sinks, alphabetically, so build
// scripts, migrations and tests come first by ID. A budget for three steps
// plans the CI workflow sink (#491) and the two production sinks; every
// other sink is listed not evaluated for budget, with its file role, and
// the run is incomplete.
func TestPartialBudgetSpentOnProduction(t *testing.T) {
	paths := []string{
		".github/workflows/pr-title.yml",
		"build.gradle.kts",
		"gradlew",
		"src/main/kotlin/api/ApiController.kt",
		"src/main/kotlin/listings/ListingRepository.kt",
		"src/main/resources/db/migration/V1__init.sql",
		"src/test/kotlin/api/ApiControllerTest.kt",
		"src/test/kotlin/listings/ListingRepositoryTest.kt",
	}
	kinds := []discover.SinkKind{discover.SinkShell, discover.SinkShell, discover.SinkShell, discover.SinkFile, discover.SinkSQL, discover.SinkSQL, discover.SinkShell, discover.SinkSQL}
	rs := repoScan{paths: paths}
	for i, k := range kinds {
		id := uint32(i + 1) //nolint:gosec // G115: small test count
		rs.res.Routes = append(rs.res.Routes, discover.Route{ID: discover.RouteID(id), File: discover.FileID(i), Methods: discover.AllMethods, FileLevel: true})
		rs.res.Sinks = append(rs.res.Sinks, discover.Sink{ID: discover.SinkID(id), Route: discover.RouteID(id), File: discover.FileID(i), Line: 1, Kind: k, DynamicArg: true})
	}
	findings := baseFindings(rs)
	var seen planner.Input
	plan, err := planSinks(rs, planner.TierL, planner.Budget{Tokens: 3, StepTokens: 1}, findings, func(in planner.Input) { seen = in })
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, h := range plan.Hypotheses {
		got = append(got, paths[sinkIndex(h.Sink)])
	}
	if want := []string{paths[0], paths[4], paths[3]}; !slices.Equal(got, want) {
		t.Fatalf("planned %v, want the CI and production sinks %v", got, want)
	}
	wantRole := []string{"", "build", "build", "", "", "build", "test", "test"}
	for i, f := range findings {
		if f.FileRole != wantRole[i] || seen.Sinks[i].Role != filerole.Of(paths[i]) {
			t.Errorf("%s: report role %q, planner role %d, want %q", paths[i], f.FileRole, seen.Sinks[i].Role, wantRole[i])
		}
		if planned := i == 0 || i == 3 || i == 4; !planned && (f.Status != report.StatusNotEvaluated || f.Reason != reasonPlanBudget) {
			t.Errorf("%s: status %s reason %q, want not evaluated for budget", paths[i], f.Status, f.Reason)
		}
	}
	if reason := incompleteReason("", findings, nil); reason == "" {
		t.Error("a run that skipped sinks for budget reads as complete")
	}
}
