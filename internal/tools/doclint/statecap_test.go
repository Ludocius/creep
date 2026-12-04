package main

import (
	"strings"
	"testing"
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

// Only the capped sections are measured, a deeper heading stays inside the
// section, runes count rather than bytes, and a renamed heading or a missing
// doc fails instead of passing.
func TestDocLineProblems(t *testing.T) {
	line := func(n int) string { return "| " + strings.Repeat("x", n-2) + "\n" }
	arch := func(body string) string {
		return "# A\n\n## 8. Principles\n\n" + line(5000) + "\n## 9. Fitness functions\n\n" + body + "\n## 10. Evolution\n\n" + line(5000)
	}
	threat := func(body string) string {
		return "# T\n\n## 4. Threats and mitigations\n\n### 4.1 Repo\n\n" + body + "\n## 5. Invariants\n\n" + line(5000)
	}
	ok := line(maxTableLineRune)
	tests := []struct {
		name         string
		arch, threat string
		want         []string
	}{
		{"at the cap", arch(ok), threat(ok), nil},
		{"runes, not bytes", arch("| " + strings.Repeat("·", maxTableLineRune-2)), threat(ok), nil},
		{"one over in §9", arch(line(maxTableLineRune + 1)), threat(ok), []string{"Fitness functions line 1 is 2001 characters"}},
		{"one over under a deeper heading", arch(ok), threat(ok + line(maxTableLineRune+1)), []string{"threat-model.md: ## 4. Threats and mitigations line 3 is 2001"}},
		{"renamed heading", strings.Replace(arch(ok), "## 9. Fitness functions", "## 9. Fitness", 1), threat(ok), []string{"has no ## 9. Fitness functions section"}},
		{"missing doc", arch(ok), "", []string{"threat-model.md: has no ## 4. Threats"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			docs := map[string]string{"docs/architecture.md": tt.arch}
			if tt.threat != "" {
				docs["docs/threat-model.md"] = tt.threat
			}
			assertProblems(t, docLineProblems(docs), tt.want...)
		})
	}
}
