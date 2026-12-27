package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const testNote = "> **[`v0.14.0`](https://github.com/Ludocius/creep/releases/tag/v0.14.0) is released** (2027-01-05)." +
	` **Breaking:** no hang (#804). **New:** find x \[here\](https:\//evil.example) \<b\> (#803).` +
	" Every change: [v0.14 Progress](https://github.com/Ludocius/creep/wiki/v0.14-Progress)."

func readREADME(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "..", "README.md"))
	if err != nil {
		t.Fatal(err)
	}
	return strings.ReplaceAll(string(data), "\r\n", "\n")
}

// The committed README, drafted for the next version: only the release note,
// the badge and the roadmap link change, so a README whose shape moved
// fails here and not at a release.
func TestDraftCommittedREADME(t *testing.T) {
	w := newWorld(t)
	// Far ahead, so no committed README already names it.
	w.replies[openMilestones] = []obj{{"number": 9999, "title": "v99.0", "state": "open"}}
	out := filepath.Join(t.TempDir(), "README.md")
	o := options{readme: filepath.Join("..", "..", "..", "README.md"), out: out}
	if err := draft(o, w.github(), testVersion, testNow); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(out) //nolint:gosec // G304: the test's own file
	if err != nil {
		t.Fatal(err)
	}
	before, after := strings.Split(readREADME(t), "\n"), strings.Split(string(data), "\n")
	if len(before) != len(after) {
		t.Fatalf("the draft has %d lines, README.md %d", len(after), len(before))
	}
	var changed []string
	for i := range before {
		if before[i] != after[i] {
			changed = append(changed, after[i])
		}
	}
	if len(changed) != 3 || changed[1] != testNote ||
		changed[0] != "[![v99.0 progress](https://img.shields.io/github/milestones/progress-percent/Ludocius/creep/9999?label=v99.0)](https://github.com/Ludocius/creep/milestone/9999)" ||
		!strings.Contains(changed[2], "the [v99.0 milestone](https://github.com/Ludocius/creep/milestone/9999) and") {
		t.Fatalf("changed lines:\n%s", strings.Join(changed, "\n"))
	}
}

func TestPrepReadmeRefusesAnotherShape(t *testing.T) {
	readme, next := readREADME(t), milestone{Number: 18, Title: "v0.15"}
	note := noteLine.FindString(readme)
	tests := []struct{ name, readme, want string }{
		{"no note", strings.Replace(readme, note, "", 1), "0 lines like its release note"},
		{"two notes", readme + "\n" + note + "\n", "2 lines like its release note"},
		{"no badge", badge.ReplaceAllString(readme, ""), "milestone badge"},
		{"no roadmap link", milestoneLink.ReplaceAllString(readme, ""), "roadmap milestone link"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := prepReadme(tt.readme, testNote, next); err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("error %v, want %q", err, tt.want)
			}
		})
	}
}

func TestReleaseNoteWithoutHighlights(t *testing.T) {
	if got := releaseNote("v0.14.1", nil, testNow); !strings.Contains(got, "(2027-01-05). A maintenance release. Every change: [v0.14 Progress]") {
		t.Errorf("note %q", got)
	}
}

// A pull request title is a contributor's text: in README.md it stays one
// line of plain text.
func TestPlainTitle(t *testing.T) {
	tests := []struct{ title, want string }{
		{"fix(cli): a hang", "a hang"},
		{"feat!: new", "new"},
		{"Revert \"x\"", "Revert \"x\""},
		{"fix: a\n> [!NOTE]\u202e\x1b", `a\> \[!NOTE\]`},
		{"docs: ![i](javascript:x) *b* _c_ | d &lt;", `!\[i\](javascript:x) \*b\* \_c\_ \| d \&lt;`},
		{"see https://evil.example and www.evil.example", `see https:\//evil.example and www\.evil.example`},
		{"`TestGone` fails", "TestGone fails"},
		{strings.Repeat("é", maxTitle+1), strings.Repeat("é", maxTitle) + "…"},
	}
	for _, tt := range tests {
		if got := plainTitle(tt.title); got != tt.want {
			t.Errorf("plainTitle(%q) = %q, want %q", tt.title, got, tt.want)
		}
	}
}
