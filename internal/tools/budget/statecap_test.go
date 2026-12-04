package main

import (
	"strings"
	"testing"
)

// The Current state cap counts bullets and characters only inside the
// section, counts runes rather than bytes, treats every non-blank line as a
// bullet, and fails closed when the section or AGENTS.md is missing.
func TestCurrentStateProblems(t *testing.T) {
	bullet := func(n int) string { return "- " + strings.Repeat("x", n-2) + "\n" }
	bullets := func(count int) string { return strings.Repeat(bullet(10), count) }
	doc := func(body string) string {
		return "# AGENTS.md\n\n## Workflow\n\n" + bullets(20) + "\n" + stateHeading + "\n\n" + body + "\n## Do not read\n\n" + bullets(20)
	}
	tests := []struct {
		name    string
		agents  *string
		want    string // substring of the single problem; "" means no problem
		wantErr bool
	}{
		{"at both caps", ptr(doc(strings.Repeat(bullet(maxStateBulletCh), maxStateBullets))), "", false},
		{"blank lines do not count", ptr(doc(strings.Repeat(bullet(10)+"\n", maxStateBullets))), "", false},
		{"one bullet too many", ptr(doc(bullets(maxStateBullets + 1))), "Current state is 11 lines, cap is 10", false},
		{"bullet one character over", ptr(doc(bullet(maxStateBulletCh + 1))), "line 1 is 401 characters, cap is 400", false},
		{"continuation line counts", ptr(doc(bullets(maxStateBullets) + "  wrapped tail\n")), "is 11 lines", false},
		{"runes, not bytes", ptr(doc("- " + strings.Repeat("·", maxStateBulletCh-2) + "\n")), "", false},
		{"CRLF", ptr(strings.ReplaceAll(doc(bullets(maxStateBullets+1)), "\n", "\r\n")), "is 11 lines", false},
		{"last section", ptr("# A\n\n" + stateHeading + "\n\n" + bullet(maxStateBulletCh+1)), "line 1 is 401", false},
		{"heading missing", ptr("# AGENTS.md\n\n## Current status\n\n- x\n"), "has no ## Current state section", false},
		{"AGENTS.md missing", nil, "", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			files := map[string]string{"go.mod": "module example.com/m\n"}
			if tt.agents != nil {
				files["AGENTS.md"] = *tt.agents
			}
			got, err := currentStateProblems(config{root: writeTree(t, files)})
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tt.wantErr)
			}
			assertOneProblem(t, got, tt.want)
		})
	}
}
