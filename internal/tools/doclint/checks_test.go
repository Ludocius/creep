package main

import (
	"fmt"
	"os"
	"strings"
	"testing"
)

// Only _test.go funcs count, and hidden directories (.git, worktrees under
// .claude) are skipped so a stale copy cannot satisfy a citation.
func TestTestFuncNames(t *testing.T) {
	root := writeTree(t, map[string]string{
		"a/x_test.go":          "package a\nfunc TestReal(t *testing.T) {}\nfunc FuzzReal(f *testing.F) {}\nfunc BenchmarkReal(b *testing.B) {}\nfunc helper() {}\n",
		"a/x.go":               "package a\nfunc TestNotATestFile() {}\n",
		".claude/wt/y_test.go": "package y\nfunc TestHidden(t *testing.T) {}\n",
		"b/z_test.go":          "package b\n// func TestInComment(t *testing.T) {}\n",
	})
	got, err := testFuncNames(os.DirFS(root))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"BenchmarkReal", "FuzzReal", "TestReal"}
	if keys := sortedKeys(got); strings.Join(keys, ",") != strings.Join(want, ",") {
		t.Errorf("testFuncNames = %v, want %v", keys, want)
	}
}

// A backticked Test, Fuzz or Benchmark name must be declared; prose,
// fenced code, wildcards and superseded ADRs are not citations.
func TestCitedTestProblems(t *testing.T) {
	declared := map[string]bool{"TestReal": true, "FuzzReal": true, "BenchmarkReal": true}
	tests := []struct {
		name string
		doc  string
		want []string
	}{
		{"declared", "`TestReal`, `FuzzReal` and `BenchmarkReal`", nil},
		{"path and subtest forms", "`pkg/x_test.go:TestReal` and `TestReal/case`", nil},
		{"missing", "`TestGone`", []string{"doc.md: cites TestGone"}},
		{"missing in a path", "`budget/x_test.go:TestGone`", []string{"cites TestGone"}},
		{"two in one span", "`TestReal`, `TestA, TestB`", []string{"cites TestA", "cites TestB"}},
		{"reported once per doc", "`TestGone` and `TestGone`", []string{"cites TestGone"}},
		{"missing fuzz and benchmark", "`FuzzGone` `BenchmarkGone`", []string{"cites FuzzGone", "cites BenchmarkGone"}},
		{"wildcard is no name", "`Benchmark*` and `Test*`", nil},
		{"prose is no citation", "TestGone in prose", nil},
		{"identifier suffix is no name", "`myTestGone` and `Testing`", nil},
		{"fenced code skipped", "```\n`TestGone`\n```", nil},
		{"superseded ADR skipped", "- **Status:** Superseded by ADR 0017\n`TestGone`", nil},
		{"accepted ADR checked", "- **Status:** Accepted\n`TestGone`", []string{"cites TestGone"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assertProblems(t, citedTestProblems(map[string]string{"doc.md": tt.doc}, declared), tt.want...)
		})
	}
}

func adrRow(n, rest string) string { return fmt.Sprintf("| [%s](adr/%s-x.md) | %s |\n", n, n, rest) }

// The ADR index has exactly one row per ADR file, in the two-column
// "ADR | Decision" form or the "ADR | Title | Status" form; the template is
// not indexed and rows outside the section do not count.
func TestADRIndexProblems(t *testing.T) {
	head := "# Arch\n## ADR index\n\n| ADR | Decision |\n|---|---|\n"
	status := "# Arch\n## ADR index\n\n| ADR | Title | Status |\n|---|---|---|\n"
	tests := []struct {
		name string
		arch string
		want []string
	}{
		{"one row each", head + adrRow("0001", "a") + adrRow("0002", "b"), nil},
		{"title and status columns", status + adrRow("0001", "a | Accepted") + adrRow("0002", "b | Superseded by ADR 0001"), nil},
		{"status mismatch", status + adrRow("0001", "a | Proposed") + adrRow("0002", "b | Superseded"), []string{"says Proposed for docs/adr/0001-x.md"}},
		{"status case and punctuation", status + adrRow("0001", "a | accepted.") + adrRow("0002", "b | Superseded"), nil},
		{"escaped pipe in the title", status + adrRow("0001", `a \| b | Accepted`) + adrRow("0002", "b | Accepted"), []string{"says Accepted for docs/adr/0002-x.md"}},
		{"row without a file, status layout", status + adrRow("0001", "a | Accepted") + adrRow("0002", "b | Superseded") + adrRow("0003", "c | Accepted"), []string{"row for 0003-x.md"}},
		{"status column ignored without a header", head + adrRow("0001", "a | Proposed") + adrRow("0002", "b | Accepted"), nil},
		{"missing row", head + adrRow("0001", "a"), []string{"0 rows for 0002-x.md"}},
		{"duplicate row", head + adrRow("0001", "a") + adrRow("0001", "a") + adrRow("0002", "b"), []string{"2 rows for 0001-x.md"}},
		{"row without a file", head + adrRow("0001", "a") + adrRow("0002", "b") + adrRow("0003", "c"), []string{"row for 0003-x.md, which does not exist"}},
		{"link outside the first cell", head + adrRow("0001", "a") + adrRow("0002", "b") + "| x | see [0001](adr/0001-x.md) |\n", nil},
		{"rows after the section", head + adrRow("0001", "a") + "## Other\n" + adrRow("0002", "b"), []string{"0 rows for 0002-x.md"}},
		{"no section", "# Arch\n" + adrRow("0001", "a") + adrRow("0002", "b"), []string{"0 rows for 0001-x.md", "0 rows for 0002-x.md"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := writeTree(t, map[string]string{
				"docs/adr/0000-template.md": "", "docs/adr/0001-x.md": "# 1\n- **Status:** Accepted (maintainer, 2026-12-04)\n",
				"docs/adr/0002-x.md":        "# 2\n- **Status:** Superseded by ADR 0001\n",
				"docs/adr/dependencies.txt": "", "docs/adr/notes.md": "",
			})
			got, err := adrIndexProblems(os.DirFS(root), tt.arch)
			if err != nil {
				t.Fatal(err)
			}
			assertProblems(t, got, tt.want...)
		})
	}
}

func rulesetWith(n int) string {
	checks := make([]string, n)
	for i := range checks {
		checks[i] = fmt.Sprintf(`{"context": "c%d"}`, i)
	}
	return `{"rules": [{"type": "deletion"}, {"type": "required_status_checks", "parameters": {"required_status_checks": [` + strings.Join(checks, ",") + `]}}]}`
}

// Every "N required CI jobs" or "N required checks" in AGENTS.md equals the
// ruleset's required status checks; a dropped statement or an unreadable
// ruleset fails closed.
func TestRequiredCountProblems(t *testing.T) {
	tests := []struct {
		name    string
		agents  string
		ruleset string
		want    []string
		wantErr bool
	}{
		{"matches", "13 required CI jobs; 13 required checks", rulesetWith(13), nil, false},
		{"stale count", "12 required CI jobs", rulesetWith(13), []string{`"12 required CI jobs", but .github/rulesets/main.json requires 13`}, false},
		{"one of two stale", "13 required CI jobs; 14 required checks", rulesetWith(13), []string{`"14 required checks"`}, false},
		{"no statement", "required checks exist", rulesetWith(13), []string{"states no number of required checks"}, false},
		{"other rule types not counted", "0 required checks", `{"rules": [{"type": "deletion"}]}`, nil, false},
		{"bad json", "13 required checks", "{", nil, true},
		{"missing ruleset", "13 required checks", "", nil, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			files := map[string]string{"AGENTS.md": tt.agents}
			if tt.ruleset != "" {
				files[".github/rulesets/main.json"] = tt.ruleset
			}
			got, err := requiredCountProblems(os.DirFS(writeTree(t, files)), tt.agents)
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tt.wantErr)
			}
			assertProblems(t, got, tt.want...)
		})
	}
}
