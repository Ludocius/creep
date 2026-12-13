package main

import (
	"strings"
	"testing"
	"unicode/utf8"
)

// The Current state cap counts bullets and characters only inside the
// section, counts runes rather than bytes, treats every non-blank line as a
// bullet, and fails closed when the section is missing.
func TestCurrentStateProblems(t *testing.T) {
	bullet := func(n int) string { return "- " + strings.Repeat("x", n-2) + "\n" }
	bullets := func(count int) string { return strings.Repeat(bullet(10), count) }
	doc := func(body string) string {
		return "# AGENTS.md\n\n## Workflow\n\n" + bullets(20) + "\n" + stateHeading + "\n\n" + body + "\n## Do not read\n\n" + bullets(20)
	}
	tests := []struct {
		name   string
		agents string
		want   []string
	}{
		{"at both caps", doc(strings.Repeat(bullet(maxStateLineRune), maxStateLines)), nil},
		{"blank lines do not count", doc(strings.Repeat(bullet(10)+"\n", maxStateLines)), nil},
		{"one bullet too many", doc(bullets(maxStateLines + 1)), []string{"Current state is 11 lines, cap is 10"}},
		{"bullet one character over", doc(bullet(maxStateLineRune + 1)), []string{"line 1 is 401 characters, cap is 400"}},
		{"continuation line counts", doc(bullets(maxStateLines) + "  wrapped tail\n"), []string{"is 11 lines"}},
		{"runes, not bytes", doc("- " + strings.Repeat("·", maxStateLineRune-2) + "\n"), nil},
		{"CRLF", strings.ReplaceAll(doc(bullets(maxStateLines+1)), "\n", "\r\n"), []string{"is 11 lines"}},
		{"last section", "# A\n\n" + stateHeading + "\n\n" + bullet(maxStateLineRune+1), []string{"line 1 is 401"}},
		{"heading missing", "# AGENTS.md\n\n## Current status\n\n- x\n", []string{"has no ## Current state section"}},
		{"empty AGENTS.md", "", []string{"has no ## Current state section"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assertProblems(t, currentStateProblems(tt.agents), tt.want...)
		})
	}
}

// Architecture §9 is capped as a section (a deeper heading stays inside it,
// other sections are free); the threat model is capped whole, every table
// and section (#584). Runes count rather than bytes, the message names the
// file line and the row ID (quoted and cut short), and a renamed heading or
// a missing or empty doc fails instead of passing.
func TestDocLineProblems(t *testing.T) {
	line := func(n int) string { return "| " + strings.Repeat("x", n-2) + "\n" }
	row := func(id string, n int) string {
		head := "| " + id + " | "
		return head + strings.Repeat("y", n-utf8.RuneCountInString(head)) + "\n"
	}
	arch := func(body string) string {
		return "# A\n\n## 8. Principles\n\n" + line(5000) + "\n## 9. Fitness functions\n\n" + body + "\n## 10. Evolution\n\n" + line(5000)
	}
	// threat puts tb in §2 (the trust-boundary table, line 7) and r in §4.
	threat := func(tb, r string) string {
		return "# T\n\n## 2. Trust boundaries\n\n| ID | Boundary |\n|---|---|\n" + tb + "\n## 4. Threats and mitigations\n\n### 4.1 Repo\n\n" + r
	}
	ok := line(maxTableLineRune)
	tests := []struct {
		name         string
		arch, threat string
		want         []string
	}{
		{"at the cap", arch(ok), threat(row("TB2", maxTableLineRune), row("R31", maxTableLineRune)), nil},
		{"runes, not bytes", arch("| " + strings.Repeat("·", maxTableLineRune-2)), threat(row("TB2", 20)+"| TB3 | "+strings.Repeat("é", maxTableLineRune-8)+"\n", ok), nil},
		{"one multi-byte rune over", arch(ok), threat("| TB3 | "+strings.Repeat("é", maxTableLineRune-7)+"\n", ok), []string{`docs/threat-model.md line 7 (row "TB3") is 2001 characters`}},
		{"one over in §9", arch(line(maxTableLineRune + 1)), threat(ok, ok), []string{`Fitness functions line 1 (row "xxx`}},
		{"other architecture sections are free", arch(ok), threat(ok, ok), nil},
		{"TB row over outside §4", arch(ok), threat(row("TB2", 2352), ok), []string{`docs/threat-model.md line 7 (row "TB2") is 2352 characters, cap is 2000`}},
		{"R row over under a deeper heading", arch(ok), threat(ok, ok+row("R31", maxTableLineRune+1)), []string{`line 14 (row "R31") is 2001`}},
		{"B row over", arch(ok), threat(ok, "### 4.10 Bench\n\n"+row("B8", maxTableLineRune+1)), []string{`(row "B8") is 2001`}},
		{"every long row is named", arch(ok), threat(row("TB1", 2001), row("R1", 2002)), []string{`(row "TB1") is 2001`, `(row "R1") is 2002`}},
		{"prose line over has no row", arch(ok), threat(ok, strings.Repeat("p", maxTableLineRune+1)), []string{"docs/threat-model.md line 13 is 2001 characters"}},
		{"line after a fence over", arch(ok), threat(ok, "```\n"+strings.Repeat("-", maxTableLineRune+1)+"\n```\n"), []string{"line 14 is 2001"}},
		{"row ID quoted and cut short", arch(ok), threat(row("\x1b[2J"+strings.Repeat("Z", 60), maxTableLineRune+1), ok), []string{`(row "\x1b[2J` + strings.Repeat("Z", maxRowNameRune-4) + `…")`}},
		{"an indented row keeps its name", arch(ok), threat("  "+row("TB2", maxTableLineRune+1), ok), []string{`(row "TB2") is 2003 characters`}},
		{"CRLF counts the same lines", arch(ok), strings.ReplaceAll(threat(row("TB2", maxTableLineRune+1), ok), "\n", "\r\n"), []string{`line 7 (row "TB2") is 2001`}},
		{"renamed heading", strings.Replace(arch(ok), "## 9. Fitness functions", "## 9. Fitness", 1), threat(ok, ok), []string{"has no ## 9. Fitness functions section"}},
		{"missing threat model", arch(ok), "", []string{"docs/threat-model.md: is missing or empty"}},
		{"missing architecture", "", threat(ok, ok), []string{"docs/architecture.md: is missing or empty"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			docs := map[string]string{}
			if tt.arch != "" {
				docs["docs/architecture.md"] = tt.arch
			}
			if tt.threat != "" {
				docs["docs/threat-model.md"] = tt.threat
			}
			assertProblems(t, docLineProblems(docs), tt.want...)
		})
	}
	t.Run("empty doc", func(t *testing.T) {
		docs := map[string]string{"docs/architecture.md": arch(ok), "docs/threat-model.md": ""}
		assertProblems(t, docLineProblems(docs), "docs/threat-model.md: is missing or empty")
	})
}
