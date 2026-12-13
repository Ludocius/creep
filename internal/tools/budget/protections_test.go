package main

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"
)

const repoRoot = "../../.."

// TestProtectionsAreRequired pins the wiring of #17: every test the
// Makefile's protections target names exists in a package the target runs
// (a renamed or moved test would otherwise match nothing and pass), CI runs
// the target as the protections job, and the main ruleset requires that job.
func TestProtectionsAreRequired(t *testing.T) {
	makefile := readRepoFile(t, "Makefile")
	names := strings.Split(makeVar(t, makefile, "PROTECTION_TESTS"), "|")
	pkgs := strings.Fields(makeVar(t, makefile, "PROTECTION_PKGS"))
	missing, err := missingTests(os.DirFS(repoRoot), names, pkgs)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range missing {
		t.Errorf("Makefile PROTECTION_TESTS names %s, which no _test.go file in PROTECTION_PKGS defines", name)
	}
	ci := readRepoFile(t, ".github/workflows/ci.yml")
	if !regexp.MustCompile(`(?m)^  protections:\n(    .*\n|\n)*?      - run: make protections$`).MatchString(strings.ReplaceAll(ci, "\r\n", "\n")) {
		t.Error("ci.yml: no protections job running make protections")
	}
	if !requiredCheck(t, "protections") {
		t.Error(".github/rulesets/main.json: protections is not a required status check")
	}
}

// docsOnlyGuard is the docs-only skip on each test step (ADR 0018
// amendment); a push to main never sets it, so it never skips main.
const docsOnlyGuard = `needs\.changes\.outputs\.docs_only != 'true'`

// TestNonRaceTestJobIsRequired pins the jobs that run the redact tests -race
// skips or samples in full (#76 A2): the test matrix keeps windows-latest,
// cgo stays off there, every matrix job runs make check or its go test half
// for its shard, which then runs without -race, and the main ruleset
// requires both shards of both OSes, so Linux still runs every package
// under -race (#512). Losing any of them would drop that coverage silently;
// ciscripts TestTestShardCoversEverything proves the two shards together
// run every test.
func TestNonRaceTestJobIsRequired(t *testing.T) {
	ci := strings.ReplaceAll(readRepoFile(t, ".github/workflows/ci.yml"), "\r\n", "\n")
	for what, re := range map[string]string{
		"a windows-latest test job": `(?m)^  test:\n(    .*\n|\n)*?        os: \[[^\]\n]*\bwindows-latest\b[^\]\n]*\]$`,
		"two shards per OS":         `(?m)^  test:\n    name: test \(\$\{\{ matrix\.os \}\}, \$\{\{ matrix\.shard \}\}\)\n(    .*\n|\n)*?        shard: \[1, 2\]\n    runs-on:`,
		"cgo disabled on Windows":   `(?m)^      - name: Disable cgo on Windows\n        if: ` + docsOnlyGuard + ` && runner\.os == 'Windows'\n        run: echo "CGO_ENABLED=0" >> "\$GITHUB_ENV"$`,
		// The step's only "if" is the docs-only skip, so the Windows jobs run
		// it too (reviewer on #293; ADR 0018 amendment); every shard runs its
		// half of make check (TestStaticChecksRunOnce).
		"make check in every test job": `(?m)^      - name: make check\n        if: ` + docsOnlyGuard + `\n        env:\n          SHARD: \$\{\{ matrix\.shard \}\}\n        run: \|\n(          .*\n)*?          "\$make_bin" check-shard\n          if \[ "\$SHARD" = 1 \]; then\n            "\$make_bin" build\n          fi$`,
		// TESTFLAGS reaches every go test make check runs, so a -run, -skip,
		// -short or -count=0 there would drop tests silently (#495 A1).
		"TESTFLAGS fixed to -count=1 -p=8": `(?m)^      - name: Never reuse cached test results\n        if: ` + docsOnlyGuard + `\n        run: echo "TESTFLAGS=-count=1 -p=8" >> "\$GITHUB_ENV"$`,
	} {
		if !regexp.MustCompile(re).MatchString(ci) {
			t.Errorf("ci.yml: no %s", what)
		}
	}
	if n := strings.Count(ci, "TESTFLAGS"); n != 1 {
		t.Errorf("ci.yml: TESTFLAGS appears %d times, want only the pinned step", n)
	}
	makefile := readRepoFile(t, "Makefile")
	for what, want := range map[string]string{
		"check runs check-tests":       "\ncheck: $(STATIC_1) $(STATIC_2) check-tests\n",
		"check-shard runs check-tests": "\ncheck-shard: shard-arg $(STATIC_$(SHARD)) check-tests\n",
		// A shard but 1 or 2 would run no static check (#551 T3).
		"check-shard takes only 1 or 2": "\nshard-arg:\n\t@case \"$(SHARD)\" in 1|2) ;; *) echo \"check-shard needs SHARD=1 or SHARD=2\" >&2; exit 2 ;; esac\n",
		// An exported SHARD never shrinks make check (#551 T4; TestMakeCheckRunsEveryShard).
		"check runs every shard":        "\ncheck: override SHARD := all\n",
		"every shard by default":        "\nSHARD ?= all\n",
		"-race when cgo is on":          `bash .github/scripts/test-shard.sh "$(SHARD)" -race $(TESTFLAGS) -timeout $(TEST_TIMEOUT);`,
		"no -race when cgo is off":      `without -race, shard $(SHARD)"; bash .github/scripts/test-shard.sh "$(SHARD)" $(TESTFLAGS) -timeout $(TEST_TIMEOUT);`,
		"the cgo switch picks the flag": `@if [ "$$(go env CGO_ENABLED)" = "1" ]; then`,
	} {
		if !strings.Contains(strings.ReplaceAll(makefile, "\r\n", "\n"), want) {
			t.Errorf("Makefile: %s no longer holds (%q)", what, want)
		}
	}
	for _, job := range []string{"test (ubuntu-latest, 1)", "test (ubuntu-latest, 2)", "test (windows-latest, 1)", "test (windows-latest, 2)"} {
		if !requiredCheck(t, job) {
			t.Errorf(".github/rulesets/main.json: %s is not a required status check", job)
		}
	}
}

// TestMissingTests shows the name check failing for each test the
// protections target would not run.
func TestMissingTests(t *testing.T) {
	fsys := fstest.MapFS{
		"internal/a/a_test.go":     {Data: []byte("package a\n\nfunc TestListed(t *testing.T) {}\nfunc FuzzListed(f *testing.F) {}\n")},
		"internal/a/a.go":          {Data: []byte("package a\n\nfunc TestNotATestFile(t *testing.T) {}\n")},
		"internal/a/sub/s_test.go": {Data: []byte("package sub\n\nfunc TestInSubpackage(t *testing.T) {}\n")},
		"internal/b/b_test.go":     {Data: []byte("package b\n\nfunc TestUnlisted(t *testing.T) {}\n")},
	}
	tests := []struct {
		name string
		pkgs []string
		want string
	}{
		{"TestListed", []string{"./internal/a"}, ""},
		{"FuzzListed", []string{"./internal/a"}, ""},
		{"TestUnlisted", []string{"./internal/a"}, "TestUnlisted"},
		{"TestInSubpackage", []string{"./internal/a"}, "TestInSubpackage"},
		{"TestNotATestFile", []string{"./internal/a"}, "TestNotATestFile"},
		{"TestGone", []string{"./internal/a", "./internal/b"}, "TestGone"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			missing, err := missingTests(fsys, []string{tt.name}, tt.pkgs)
			if err != nil {
				t.Fatal(err)
			}
			if got := strings.Join(missing, ","); got != tt.want {
				t.Errorf("missing = %q, want %q", got, tt.want)
			}
		})
	}
	if _, err := missingTests(fsys, []string{"TestListed"}, []string{"./internal/gone"}); err == nil {
		t.Error("a listed package that does not exist was accepted")
	}
}

func readRepoFile(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(repoRoot, filepath.FromSlash(name)))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// makeVar returns the value of the Makefile line "name := value".
func makeVar(t *testing.T, makefile, name string) string {
	t.Helper()
	m := regexp.MustCompile(`(?m)^` + name + `\s*:=\s*(\S.*?)\s*$`).FindStringSubmatch(makefile)
	if m == nil {
		t.Fatalf("Makefile: no %s", name)
	}
	return m[1]
}

// missingTests returns the names that no top-level Test or Fuzz function
// in the pkgs' own _test.go files defines. go test runs a listed package
// alone, never its subpackages, so those do not count.
func missingTests(fsys fs.FS, names, pkgs []string) ([]string, error) {
	decl := regexp.MustCompile(`(?m)^func ((?:Test|Fuzz)\w+)\(`)
	defined := map[string]bool{}
	for _, pkg := range pkgs {
		dir := strings.TrimPrefix(pkg, "./")
		entries, err := fs.ReadDir(fsys, dir)
		if err != nil {
			return nil, fmt.Errorf("protection package %s: %w", pkg, err)
		}
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(e.Name(), "_test.go") {
				continue
			}
			data, err := fs.ReadFile(fsys, path.Join(dir, e.Name()))
			if err != nil {
				return nil, fmt.Errorf("read %s: %w", e.Name(), err)
			}
			for _, m := range decl.FindAllStringSubmatch(string(data), -1) {
				defined[m[1]] = true
			}
		}
	}
	var missing []string
	for _, name := range names {
		if !defined[name] {
			missing = append(missing, name)
		}
	}
	return missing, nil
}

func requiredCheck(t *testing.T, context string) bool {
	t.Helper()
	var rs struct {
		Rules []struct {
			Type       string
			Parameters struct {
				Checks []struct{ Context string } `json:"required_status_checks"`
			}
		}
	}
	if err := json.Unmarshal([]byte(readRepoFile(t, ".github/rulesets/main.json")), &rs); err != nil {
		t.Fatal(err)
	}
	for _, r := range rs.Rules {
		for _, c := range r.Parameters.Checks {
			if r.Type == "required_status_checks" && c.Context == context {
				return true
			}
		}
	}
	return false
}
