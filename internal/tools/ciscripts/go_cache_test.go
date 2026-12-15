package ciscripts

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const workflowDir = "../../../.github/workflows"

// Protection (v0.10.0 release pentest P2, threat model S12): no workflow
// restores a Go build cache. Any job that runs on main, such as pages.yml's
// npm build, can save an entry in main's cache scope with setup-go's
// predictable key, and a required test job that restored it would link the
// planted object code. Every setup-go step must set cache: false, every
// golangci-lint-action step skip-cache: true, and no step may use
// actions/cache; each broken copy below must fail the guard.
func TestNoWorkflowRestoresGoCache(t *testing.T) {
	entries, err := os.ReadDir(workflowDir)
	if err != nil {
		t.Fatal(err)
	}
	var ci string
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".yml") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(workflowDir, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		text := strings.ReplaceAll(string(data), "\r\n", "\n")
		if problems := goCacheProblems(text); len(problems) > 0 {
			t.Errorf("%s:\n%s", e.Name(), strings.Join(problems, "\n"))
		}
		if e.Name() == "ci.yml" {
			ci = text
		}
	}
	setup := "          go-version-file: go.mod\n          cache: false\n"
	if !strings.Contains(ci, setup) {
		t.Fatalf("fixture text not in ci.yml: %q", setup)
	}
	tests := []struct{ name, old, new string }{
		{"cache on", setup, "          go-version-file: go.mod\n          cache: true\n"},
		{"cache unset", setup, "          go-version-file: go.mod\n"},
		{"cache quoted on", setup, "          go-version-file: go.mod\n          cache: 'true'\n"},
		{"cache off in a later step only", setup, "          go-version-file: go.mod\n      - run: echo\n        with:\n          cache: false\n"},
		{"actions/cache step", "    steps:\n", "    steps:\n      - uses: actions/cache@0000000000000000000000000000000000000000\n        with:\n          path: ~/.cache/go-build\n          key: go\n"},
		{"actions/cache restore", "    steps:\n", "    steps:\n      - uses: actions/cache/restore@0000000000000000000000000000000000000000\n"},
		// Auditor A3 on #672: the lint action keeps a cache of its own.
		{"lint cache on", "          skip-cache: true\n", "          skip-cache: false\n"},
		{"lint cache unset", "          skip-cache: true\n", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			broken := strings.Replace(ci, tt.old, tt.new, 1)
			if len(goCacheProblems(broken)) == 0 {
				t.Errorf("no problem reported for %s", tt.name)
			}
		})
	}
}

// goCacheProblems lists each setup-go step of wf without cache: false,
// each golangci-lint-action step without skip-cache: true and each
// actions/cache step.
func goCacheProblems(wf string) []string {
	var problems []string
	lines := strings.Split(wf, "\n")
	for i, line := range lines {
		trimmed := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "- "))
		if strings.HasPrefix(trimmed, "uses: actions/cache") {
			problems = append(problems, fmt.Sprintf("line %d: actions/cache restores a cache a job on main could have saved", i+1))
		}
		if strings.HasPrefix(trimmed, "uses: actions/setup-go@") && !stepHas(lines, i, "cache: false") {
			problems = append(problems, fmt.Sprintf("line %d: setup-go without cache: false", i+1))
		}
		if strings.HasPrefix(trimmed, "uses: golangci/golangci-lint-action@") && !stepHas(lines, i, "skip-cache: true") {
			problems = append(problems, fmt.Sprintf("line %d: golangci-lint-action without skip-cache: true", i+1))
		}
	}
	return problems
}

// stepHas reports whether the step holding line i has a line that reads
// want once trimmed. The step starts at the nearest "- " line at or above
// i and ends before the next line indented no deeper than its dash.
func stepHas(lines []string, i int, want string) bool {
	start := i
	for start > 0 && !strings.HasPrefix(strings.TrimSpace(lines[start]), "- ") {
		start--
	}
	dash := indent(lines[start])
	for j := start; j < len(lines); j++ {
		if j > start && strings.TrimSpace(lines[j]) != "" && indent(lines[j]) <= dash {
			return false
		}
		if strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(lines[j]), "- ")) == want {
			return true
		}
	}
	return false
}

func indent(line string) int {
	return len(line) - len(strings.TrimLeft(line, " "))
}
