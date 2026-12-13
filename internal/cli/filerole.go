package cli

import (
	"path"
	"path/filepath"
	"strings"

	"github.com/Ludocius/creep/internal/planner"
)

// The planner spends a partial budget in its own order, and without a role
// every sink ranks the same, so the walk's alphabetical order decided:
// gradlew, build scripts, migrations and src/test before production code
// (#479). fileRole reads the path here, in the CLI, and only the enum
// reaches the planner (invariant 3). A role only orders the plan: it never
// skips a sink, and a sink the budget leaves out is still listed. The rules
// are names alone, so a repository can choose its role by its layout (threat
// model R31); a name matching no rule is production, never demoted, and a
// directory name never demotes code that a known production root (src/main/)
// or the go tool (any .go file but _test.go and testdata/) ships (#492).

// testDirs are directory names, in lower case, that hold tests or test data.
var testDirs = map[string]bool{
	"test": true, "tests": true, "__tests__": true, "spec": true, "specs": true,
	"testdata": true, "test-data": true, "e2e": true,
	"androidtest": true, "integrationtest": true, "testfixtures": true,
}

// testSuffixes end a test file's base name, compared in lower case; each
// starts with a separator, so latest.go or contest.py stay production.
var testSuffixes = []string{"_test.go", "_test.py", "_test.rb", "_spec.rb", "_test.exs", "_test.dart"}

// testPrefixes start a test file's base name with the given extension,
// compared in lower case: pytest's test_views.py.
var testPrefixes = []struct{ prefix, ext string }{{"test_", ".py"}}

// testInfixes mark a JavaScript or TypeScript test: name.test.ts, name.spec.js.
var testInfixes = []string{".test.", ".spec."}

// camelTestStems end a test class's name, before an extension of
// camelTestExts, compared case-sensitively so Latest.java stays production.
var camelTestStems = []string{"Test", "Tests"}

// camelTestExts are the languages whose test classes end in a stem of
// camelTestStems (FooTest.java, BarTests.kt).
var camelTestExts = map[string]bool{
	".java": true, ".kt": true, ".scala": true, ".groovy": true, ".cs": true, ".php": true, ".swift": true,
}

// ciDirs hold CI configuration (#491). A pipeline runs on events an
// outsider can trigger (a pull request, an issue comment) with the
// repository's secrets, so a script-injection sink there is reachable like
// a request handler: CI ranks with production code, even with a test or
// generated directory name inside (.github/actions/test/action.yml). A CI
// directory counts only as the first path segment, where CI services read
// it, so a test fixture such as testdata/.github/ stays a test.
var ciDirs = map[string]bool{".github": true, ".gitlab": true, ".circleci": true, ".buildkite": true}

// ciFiles are CI configuration files by base name, in lower case.
var ciFiles = map[string]bool{
	".gitlab-ci.yml": true, "jenkinsfile": true, ".travis.yml": true,
	"azure-pipelines.yml": true, "bitbucket-pipelines.yml": true,
}

// buildDirs are directory names that hold build or migration scripts.
var buildDirs = map[string]bool{
	".mvn": true, "buildsrc": true, "gradle": true, "migrations": true, "migration": true, "migrate": true,
}

// buildFiles are build and packaging scripts by base name, in lower case.
var buildFiles = map[string]bool{
	"gradlew": true, "gradlew.bat": true, "mvnw": true, "mvnw.cmd": true,
	"build.gradle": true, "build.gradle.kts": true, "settings.gradle": true, "settings.gradle.kts": true,
	"pom.xml": true, "build.xml": true, "build.sbt": true, "makefile": true, "gnumakefile": true,
	"cmakelists.txt": true, "dockerfile": true, "containerfile": true,
	"vagrantfile": true, "rakefile": true, "justfile": true, "setup.py": true, "noxfile.py": true,
	"gulpfile.js": true, "gruntfile.js": true, "webpack.config.js": true, "build.rs": true,
}

// buildExts end the base name of a build script, in lower case.
var buildExts = []string{".mk", ".cmake"}

// generatedDirs hold code a tool wrote.
var generatedDirs = map[string]bool{"generated": true, "__generated__": true, "generated-sources": true}

// generatedMarks appear in the base name of a generated file.
var generatedMarks = []string{".pb.", "_pb2.", "_pb2_grpc.", "_generated.", ".generated.", ".g.dart", ".designer.cs", ".g.cs"}

// fileRole says what the file at rel, a repository-relative path, is for.
// CI configuration is production: a CI directory at the repository root or
// a CI file name anywhere; a generated file under a test directory is
// generated; a build script under a test directory is a test. Directory
// names below a production root, or around a Go file, never demote (#492).
func fileRole(rel string) planner.FileRole {
	byPath, byRoot := fileRoles(rel)
	return min(byPath, byRoot)
}

// fileRoles reads rel twice: byPath by every directory name, the rule
// before #492, and byRoot with the production-root and Go rules. fileRole
// keeps the earlier in the planner's read order (production first), so the
// root rules only promote: a name inside src/main/ (src/main/java/test/
// build.gradle) can never move a sink later than its path alone did.
func fileRoles(rel string) (byPath, byRoot planner.FileRole) {
	dirs, base, lower := splitRel(rel)
	if dirs[0] != "" && ciDirs[dirs[0]] || ciFiles[lower] {
		return planner.RoleProduction, planner.RoleProduction
	}
	tests, builds := testDirs, buildDirs
	if path.Ext(lower) == ".go" {
		tests, builds = goTestDirs, nil
	}
	return namedRole(dirs, base, lower, testDirs, buildDirs),
		namedRole(outsideProductionRoot(dirs), base, lower, tests, builds)
}

// splitRel splits rel into its lower-case directory names, its base name
// and the base name in lower case.
func splitRel(rel string) (dirs []string, base, lower string) {
	dir, base := path.Split(filepath.ToSlash(rel))
	return strings.Split(strings.Trim(strings.ToLower(dir), "/"), "/"), base, strings.ToLower(base)
}

// namedRole reads the role from the directory names in dirs, matched
// against the given test and build sets, and the base name.
func namedRole(dirs []string, base, lower string, tests, builds map[string]bool) planner.FileRole {
	switch {
	case anyIn(dirs, generatedDirs) || containsAny(lower, generatedMarks):
		return planner.RoleGenerated
	case anyIn(dirs, tests) || isTestFile(base, lower):
		return planner.RoleTest
	case anyIn(dirs, builds) || buildFiles[lower] || hasAnySuffix(lower, buildExts):
		return planner.RoleBuild
	}
	return planner.RoleProduction
}

// goTestDirs are the only directory names that make a Go file a test: the
// go tool builds every .go file but _test.go and those under testdata/ into
// its package, so a Go package named spec, e2e, migrate or gradle ships, and
// its name must not move it to the end of a partial budget (#492).
var goTestDirs = map[string]bool{"testdata": true}

// outsideProductionRoot drops the directories below a Maven or Gradle
// src/main/ root, whose code the build always ships, so a package there
// named test, spec, migration or generated stays production. Directories
// before the root still count (testdata/app/src/main/ is a fixture), and
// src/main/resources/ is no root: it holds data, such as Flyway's
// db/migration scripts, that keeps its build role.
func outsideProductionRoot(dirs []string) []string {
	for i := 0; i+1 < len(dirs); i++ {
		if dirs[i] != "src" || dirs[i+1] != "main" {
			continue
		}
		if i+2 < len(dirs) && dirs[i+2] == "resources" {
			return dirs
		}
		return dirs[:i]
	}
	return dirs
}

// isTestFile reads the base name as written (base) and in lower case.
func isTestFile(base, lower string) bool {
	for _, p := range testPrefixes {
		if strings.HasPrefix(lower, p.prefix) && strings.HasSuffix(lower, p.ext) {
			return true
		}
	}
	if hasAnySuffix(lower, testSuffixes) {
		return true
	}
	ext := path.Ext(base)
	if stem := strings.TrimSuffix(base, ext); camelTestExts[strings.ToLower(ext)] && hasAnySuffix(stem, camelTestStems) {
		return true
	}
	return containsAny(lower, testInfixes)
}

func hasAnySuffix(s string, suffixes []string) bool {
	for _, x := range suffixes {
		if strings.HasSuffix(s, x) {
			return true
		}
	}
	return false
}

func anyIn(names []string, set map[string]bool) bool {
	for _, n := range names {
		if set[n] {
			return true
		}
	}
	return false
}

func containsAny(s string, parts []string) bool {
	for _, p := range parts {
		if strings.Contains(s, p) {
			return true
		}
	}
	return false
}

// roleName is a file role as the report's file_role, "" for production.
func roleName(r planner.FileRole) string {
	switch r {
	case planner.RoleTest:
		return "test"
	case planner.RoleBuild:
		return "build"
	case planner.RoleGenerated:
		return "generated"
	}
	return ""
}
