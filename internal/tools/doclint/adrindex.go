package main

import (
	"fmt"
	"io/fs"
	"regexp"
	"strings"
)

var (
	adrFile       = regexp.MustCompile(`^docs/adr/(\d{4})-[^/]+\.md$`)
	adrRowLink    = regexp.MustCompile(`\(adr/(\d{4}-[^)/]+\.md)\)`)
	adrStatusLine = regexp.MustCompile(`(?m)^- \*\*Status:\*\*(.*)$`)
)

// adrIndexProblems checks that the ADR index in architecture.md has exactly
// one row per docs/adr/NNNN-*.md (the 0000 template aside) and, when the
// index has a Status column, that its first word is the ADR's own. A row is
// any table line whose first cell links adr/NNNN-*.md.
func adrIndexProblems(fsys fs.FS, architecture string) ([]string, error) {
	files, err := fs.Glob(fsys, "docs/adr/*.md")
	if err != nil {
		return nil, fmt.Errorf("list ADRs: %w", err)
	}
	rows := adrIndexRows(architecture)
	var problems []string
	for _, f := range files {
		if m := adrFile.FindStringSubmatch(f); m == nil || m[1] == "0000" {
			continue
		}
		base := strings.TrimPrefix(f, "docs/adr/")
		if n := len(rows[base]); n != 1 {
			problems = append(problems, fmt.Sprintf("docs/architecture.md: ADR index has %d rows for %s, want 1", n, base))
		} else if p := adrStatusProblem(fsys, f, rows[base][0]); p != "" {
			problems = append(problems, "docs/architecture.md: ADR index "+p)
		}
		delete(rows, base)
	}
	for _, base := range sortedKeys(rows) {
		problems = append(problems, fmt.Sprintf("docs/architecture.md: ADR index row for %s, which does not exist", base))
	}
	return problems, nil
}

// adrStatusProblem compares the first word of the index status with the
// ADR's "- **Status:**" line; an index without a Status column passes.
func adrStatusProblem(fsys fs.FS, file, indexed string) string {
	want := firstWord(indexed)
	if want == "" {
		return ""
	}
	data, err := readBoundedFile(fsys, file)
	if err != nil {
		return fmt.Sprintf("cannot read %s for its status", file)
	}
	m := adrStatusLine.FindStringSubmatch(string(data))
	if m == nil || !strings.EqualFold(firstWord(m[1]), want) {
		return fmt.Sprintf("says %s for %s, whose Status line does not", want, file)
	}
	return ""
}

func firstWord(s string) string {
	word, _, _ := strings.Cut(strings.TrimSpace(s), " ")
	return strings.TrimRight(word, ".,;:")
}

// adrIndexRows maps each ADR file name to the status cell of each of its
// rows ("" without a Status column), from the "## ADR index" heading to the
// next level-two heading. The Status column is counted from the right, so
// an escaped pipe in an earlier cell cannot shift it.
func adrIndexRows(architecture string) map[string][]string {
	rows := map[string][]string{}
	_, section, found := strings.Cut(architecture, "\n## ADR index")
	if !found {
		return rows
	}
	section, _, _ = strings.Cut(section, "\n## ")
	statusFromEnd := 0
	for _, line := range strings.Split(section, "\n") {
		if !strings.HasPrefix(line, "|") {
			continue
		}
		cells := strings.Split(strings.TrimSuffix(strings.TrimSpace(line), "|"), "|")
		m := adrRowLink.FindStringSubmatch(cells[1])
		switch {
		case m != nil:
			rows[m[1]] = append(rows[m[1]], statusCell(cells, statusFromEnd))
		case statusFromEnd == 0:
			statusFromEnd = statusColumnFromEnd(cells)
		}
	}
	return rows
}

// statusColumnFromEnd returns the 1-based position from the right of a
// header cell named Status, or 0 when the header has none.
func statusColumnFromEnd(cells []string) int {
	for i := len(cells) - 1; i > 0; i-- {
		if strings.EqualFold(strings.TrimSpace(cells[i]), "status") {
			return len(cells) - i
		}
	}
	return 0
}

func statusCell(cells []string, fromEnd int) string {
	if fromEnd == 0 || fromEnd >= len(cells)-1 {
		return ""
	}
	return cells[len(cells)-fromEnd]
}
