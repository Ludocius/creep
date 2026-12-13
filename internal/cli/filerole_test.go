package cli

import (
	"path"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/Ludocius/creep/internal/discover"
	"github.com/Ludocius/creep/internal/planner"
	"github.com/Ludocius/creep/internal/report"
)

// fileRoleCases are the paths TestFileRole pins; TestFileRoleDemotesOnlyByRow
// also reads them.
var fileRoleCases = []struct {
	path string
	want planner.FileRole
}{
	// Ecosystems no row names stay production (#568): Bazel, Nix, Zig.
	{"tools/defs.bzl", planner.RoleProduction},
	{"BUILD.bazel", planner.RoleProduction},
	{"flake.nix", planner.RoleProduction},
	{"build.zig", planner.RoleProduction},
	// The field layout of #479 (Kotlin, Spring Boot, Gradle).
	{"gradlew", planner.RoleBuild},
	{"gradlew.bat", planner.RoleBuild},
	{"build.gradle.kts", planner.RoleBuild},
	{"settings.gradle.kts", planner.RoleBuild},
	{"gradle/wrapper/gradle-wrapper.properties", planner.RoleBuild},
	{"src/main/resources/db/migration/V1__init.sql", planner.RoleBuild},
	{"db/migrations/0001.sql", planner.RoleBuild},
	{"src/test/kotlin/com/acme/api/ApiControllerTest.kt", planner.RoleTest},
	{"src/main/kotlin/com/acme/api/ApiController.kt", planner.RoleProduction},
	{"src/main/kotlin/com/acme/listings/ListingService.kt", planner.RoleProduction},
	// Tests by name in other languages.
	{"pkg/handler_test.go", planner.RoleTest},
	{"app/test_views.py", planner.RoleTest},
	{"app/views_test.py", planner.RoleTest},
	{"web/src/user.test.ts", planner.RoleTest},
	{"web/src/user.spec.js", planner.RoleTest},
	{"spec/models/user_spec.rb", planner.RoleTest},
	{"Src/Tests/UserTests.cs", planner.RoleTest},
	{"web/__tests__/x.js", planner.RoleTest},
	{"internal/cli/testdata/app.py", planner.RoleTest},
	// Names that only look like tests stay production.
	{"src/main/java/com/acme/Latest.java", planner.RoleProduction},
	{"app/contest.py", planner.RoleProduction},
	{"app/latest.go", planner.RoleProduction},
	{"app/attestation.go", planner.RoleProduction},
	{"app/testimonials/view.py", planner.RoleProduction},
	{"src/main/kotlin/LatestTesting.kt", planner.RoleProduction},
	// Build scripts.
	{"Makefile", planner.RoleBuild},
	{"Dockerfile", planner.RoleBuild},
	{"scripts/deps.mk", planner.RoleBuild},
	{"pom.xml", planner.RoleBuild},
	// CI configuration ranks with production: outsiders trigger it (#491),
	// whatever test, build or generated name sits in its path.
	{".github/workflows/ci.yml", planner.RoleProduction},
	{".GitHub/Workflows/PR.yml", planner.RoleProduction},
	{".github/actions/test/action.yml", planner.RoleProduction},
	{".github/scripts/Makefile", planner.RoleProduction},
	{".github/generated/x.pb.go", planner.RoleProduction},
	{".gitlab/ci/deploy.yml", planner.RoleProduction},
	{".gitlab-ci.yml", planner.RoleProduction},
	{"ci/Jenkinsfile", planner.RoleProduction},
	{".circleci/config.yml", planner.RoleProduction},
	{".buildkite/pipeline.yml", planner.RoleProduction},
	{"azure-pipelines.yml", planner.RoleProduction},
	{"bitbucket-pipelines.yml", planner.RoleProduction},
	{".travis.yml", planner.RoleProduction},
	// Names that only look like CI stay in their own role.
	{"test/github/workflow.yml", planner.RoleTest},
	{"migrations/.github.bak/x.sql", planner.RoleBuild},
	// A CI directory counts only at the repository root; deeper it is
	// a fixture or a nested project and keeps the role of its path.
	{"src/test/resources/.github/workflows/x.yml", planner.RoleTest},
	{"testdata/.github/workflows/x.yml", planner.RoleTest},
	{"packages/a/.github/workflows/x.yml", planner.RoleProduction},
	{"packages/a/generated/.gitlab/ci.yml", planner.RoleGenerated},
	{"migrations/.circleci/config.yml", planner.RoleBuild},
	// A CI file name counts at any depth.
	{"testdata/ci/Jenkinsfile", planner.RoleProduction},
	{"/.github/workflows/x.yml", planner.RoleProduction},
	{"src/test/.gitlab-ci.yml.bak", planner.RoleTest},
	{"gradle/github.gradle", planner.RoleBuild},
	// Generated code, even under a test directory.
	{"api/v1/user.pb.go", planner.RoleGenerated},
	{"gen/user_pb2.py", planner.RoleGenerated},
	{"build/generated/source/Api.kt", planner.RoleGenerated},
	{"src/test/generated/Fixture.java", planner.RoleGenerated},
	{"lib/model.g.dart", planner.RoleGenerated},
	// A production package named after a demoting directory stays
	// production below a src/main/ root, where the build ships it
	// (#492, the examples of #490 A3).
	{"src/main/java/com/acme/migration/MigrationController.java", planner.RoleProduction},
	{"src/main/java/com/acme/migrations/Runner.java", planner.RoleProduction},
	{"src/main/kotlin/com/acme/migrate/Migrator.kt", planner.RoleProduction},
	{"src/main/kotlin/com/acme/spec/SpecService.kt", planner.RoleProduction},
	{"src/main/scala/acme/specs/Rules.scala", planner.RoleProduction},
	{"src/main/java/com/acme/test/TestDataController.java", planner.RoleProduction},
	{"src/main/java/com/acme/tests/Handler.java", planner.RoleProduction},
	{"src/main/java/com/acme/e2e/Hooks.java", planner.RoleProduction},
	{"src/main/java/com/acme/generated/Handler.java", planner.RoleProduction},
	{"src/main/java/com/acme/gradle/Plugin.java", planner.RoleProduction},
	{"services/api/src/main/java/com/acme/testdata/Seed.java", planner.RoleProduction},
	{"SRC/Main/Java/Spec/Api.java", planner.RoleProduction},
	// Look-alikes of the root keep their role: the root must be the
	// segments src then main, resources below it is data, directories
	// before it still count, and file names still count inside it.
	{"src/main/resources/db/migration/V2__users.sql", planner.RoleBuild},
	{"src/main/resources/test/fixture.json", planner.RoleTest},
	{"src/mainline/test/App.java", planner.RoleTest},
	{"main/src/test/App.java", planner.RoleTest},
	{"src/test/java/main/App.java", planner.RoleTest},
	{"src/x/main/test/App.java", planner.RoleTest},
	{"testdata/app/src/main/java/App.java", planner.RoleTest},
	{"migrations/src/main/java/App.java", planner.RoleBuild},
	{"build/generated/src/main/java/App.java", planner.RoleGenerated},
	{"src/main/java/com/acme/ApiTest.java", planner.RoleTest},
	{"src/main/java/com/acme/Api.pb.java", planner.RoleGenerated},
	{"src/main/Makefile", planner.RoleBuild},
	{"src/main", planner.RoleProduction},
	// The root only promotes: a test directory inside it never turns a
	// build script into build, later in the plan than test.
	{"src/main/docker/test/Dockerfile", planner.RoleTest},
	{"src/main/java/test/build.gradle", planner.RoleTest},
	{"src/main/java/com/acme/test/Makefile", planner.RoleTest},
	{"migrations/src/main/test/A.java", planner.RoleTest},
	{"src/main/java/test/Api.pb.java", planner.RoleGenerated},
	// A Go file is a test only by _test.go or testdata/, as the go tool
	// builds it; other directory names do not demote it (#492).
	{"internal/spec/handler.go", planner.RoleProduction},
	{"internal/migrate/migrate.go", planner.RoleProduction},
	{"cmd/migrations/main.go", planner.RoleProduction},
	{"test/e2e/framework/util.go", planner.RoleProduction},
	{"gradle/plugin.go", planner.RoleProduction},
	{"internal/Spec/Handler.GO", planner.RoleProduction},
	{"internal/spec/handler_test.go", planner.RoleTest},
	{"internal/spec/testdata/app.go", planner.RoleTest},
	{"internal/generated/client.go", planner.RoleGenerated},
	{"internal/spec/handler.go.txt", planner.RoleTest},
	{"internal/spec/handler.gox", planner.RoleTest},
	{"migrations/0001_init.sql", planner.RoleBuild},
	{"app/migrations/0001_initial.py", planner.RoleBuild},
	// Case, separators and empty input.
	{"SRC/TEST/x.kt", planner.RoleTest},
	{`src\test\x.kt`, roleWithBackslash()},
	{"", planner.RoleProduction},
	{"/", planner.RoleProduction},
	{"main.go", planner.RoleProduction},
}

func TestFileRole(t *testing.T) {
	for _, tt := range fileRoleCases {
		if got := fileRole(tt.path); got != tt.want {
			t.Errorf("fileRole(%q) = %d, want %d", tt.path, got, tt.want)
		}
	}
}

// rolePaths builds every path of up to three directories from a fixed set
// of names over the given base names (2,380 directories per base).
func rolePaths(bases []string) []string {
	segments := []string{
		"src", "main", "resources", "java", "test", "spec", "e2e", "testdata",
		"migrations", "gradle", "generated", ".github", "internal",
	}
	level := []string{""}
	dirs := level
	for range 3 {
		var next []string
		for _, d := range level {
			for _, s := range segments {
				next = append(next, d+s+"/")
			}
		}
		dirs, level = append(dirs, next...), next
	}
	var paths []string
	for _, d := range dirs {
		for _, b := range bases {
			paths = append(paths, d+b)
		}
	}
	return paths
}

// roleBases are the base names rolePaths combines: one per rule, a
// production file per language, and near names that must stay production.
var roleBases = []string{
	"App.java", "AppTest.java", "handler.go", "handler_test.go", "x.pb.go",
	"Makefile", "build.gradle", "Dockerfile", "V1__init.sql", "user.spec.ts", "Jenkinsfile",
	"latest.go", "contest.py", "Latest.java", "test_views.py", "deps.mk", "x.cmake", "FooTests.kt",
}

// TestFileRoleOnlyPromotes pins #492's rule: over every path rolePaths
// builds, fileRole never reads a file later in the plan than the table rows
// alone do over the full path (namedRole with every directory and the
// plain test and build sets), so a code rule (CI, the production root, Go)
// can only promote, and a repository cannot use one to demote.
func TestFileRoleOnlyPromotes(t *testing.T) {
	for _, p := range rolePaths(roleBases) {
		dirs, base, lower := splitRel(p)
		byRows := namedRole(dirs, base, lower, testDirs, buildDirs)
		if got := fileRole(p); got > byRows {
			t.Fatalf("fileRole(%q) = %d, later than its table-row role %d", p, got, byRows)
		}
	}
}

// TestFileRoleDemotesOnlyByRow (#568): every path rolePaths builds or
// TestFileRole pins that is not production has a directory name or base
// name that a table row names, so no demotion hides in a code branch; a new
// demoting name is a row.
func TestFileRoleDemotesOnlyByRow(t *testing.T) {
	paths := rolePaths(roleBases)
	for _, c := range fileRoleCases {
		paths = append(paths, c.path)
	}
	for _, p := range paths {
		if fileRole(p) == planner.RoleProduction || namedByRow(p) {
			continue
		}
		t.Fatalf("fileRole(%q) demotes, but no table row names the path", p)
	}
}

// namedByRow reports whether a demoting table row of filerole.go names a
// directory or the base name of p, read independently of namedRole.
func namedByRow(p string) bool {
	dirs, base, lower := splitRel(p)
	for _, d := range dirs {
		if testDirs[d] || buildDirs[d] || generatedDirs[d] {
			return true
		}
	}
	if buildFiles[lower] || hasAnySuffix(lower, buildExts) || hasAnySuffix(lower, testSuffixes) ||
		containsAny(lower, testInfixes) || containsAny(lower, generatedMarks) {
		return true
	}
	for _, tp := range testPrefixes {
		if strings.HasPrefix(lower, tp.prefix) && strings.HasSuffix(lower, tp.ext) {
			return true
		}
	}
	ext := path.Ext(base)
	return camelTestExts[strings.ToLower(ext)] && hasAnySuffix(strings.TrimSuffix(base, ext), camelTestStems)
}

// roleWithBackslash: a backslash separates directories only on Windows;
// elsewhere it is part of a file name, and the name matches no rule.
func roleWithBackslash() planner.FileRole {
	if runtime.GOOS == "windows" {
		return planner.RoleTest
	}
	return planner.RoleProduction
}

// TestRoleNamesAreClosed: every planner role has one report name, and
// production none, so the report field stays a closed set.
func TestRoleNamesAreClosed(t *testing.T) {
	want := map[planner.FileRole]string{
		planner.RoleProduction: "", planner.RoleTest: "test", planner.RoleBuild: "build", planner.RoleGenerated: "generated",
	}
	for r, name := range want {
		if got := roleName(r); got != name {
			t.Errorf("roleName(%d) = %q, want %q", r, got, name)
		}
	}
	if got := roleName(planner.RoleGenerated + 1); got != "" {
		t.Errorf("unknown role named %q", got)
	}
}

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
		if f.FileRole != wantRole[i] || seen.Sinks[i].Role != fileRole(paths[i]) {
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
