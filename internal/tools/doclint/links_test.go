package main

import (
	"os"
	"strings"
	"testing"
)

// assertProblems checks problems against want substrings, one each, in order.
func assertProblems(t *testing.T, got []string, want ...string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("problems = %q, want %d matching %q", got, len(want), want)
	}
	for i, w := range want {
		if !strings.Contains(got[i], w) {
			t.Errorf("problem %d = %q, want it to contain %q", i, got[i], w)
		}
	}
}

// Relative links and anchors resolve the way GitHub renders them; code,
// URLs with a scheme and anchors into non-Markdown files are not links to
// check, and a link may not climb out of the repository.
func TestLinkProblems(t *testing.T) {
	tests := []struct {
		name string
		doc  string
		want []string
	}{
		{"file and anchor", "[a](other.md#second-part) [b](sub/) [c](../README.md)", nil},
		{"same-file anchor", "# Top\n[a](#top)", nil},
		{"duplicate heading gets -1", "# A\n# A\n[x](#a-1)", nil},
		{"third duplicate gets -2", "# A\n# A\n# A\n[x](#a-2) [y](#a-3)", []string{`"#a-3" names a missing anchor`}},
		{"punctuation dropped, - and _ kept", "## 9. Fitness: (re)check_it - now!\n[a](#9-fitness-recheck_it---now)", nil},
		{"code and link text in heading", "## Use `creep` [here](other.md)\n[a](#use-creep-here)", nil},
		{"anchor is case-insensitive", "# Top\n[a](#Top)", nil},
		{"explicit html anchor", "<a id=\"pin\"></a>\n[a](#pin)", nil},
		{"heading in a fence is no anchor", "```\n# fake\n```\n[a](#fake)", []string{`"#fake" names a missing anchor`}},
		{"missing file", "[a](gone.md)", []string{`"gone.md" names a missing file`}},
		{"missing anchor in other file", "[a](other.md#nope)", []string{`"other.md#nope" names a missing anchor`}},
		{"reference definition", "[a]: gone.md\n", []string{`"gone.md" names a missing file`}},
		{"link with title", `[a](gone.md "t")`, []string{`"gone.md" names a missing file`}},
		{"leaves the repository", "[a](../../outside.md)", []string{"leaves the repository"}},
		{"absolute path", "[a](/README.md)", []string{"leaves the repository"}},
		{"http and mailto skipped", "[a](https://x.invalid/y) [b](mailto:a@b.invalid) [c](http://x.invalid)", nil},
		{"code span skipped", "`m[i](gone.md)`", nil},
		{"fenced block skipped", "```go\nx := a[i](gone.md)\n```", nil},
		{"anchor into a Go file skipped", "[a](../go.mod#L3)", nil},
		{"literal -1 heading after two duplicates", "# Dup\n# Dup\n# Dup-1\n[a](#dup-1-1)", nil},
		{"setext headings", "Big title\n=========\n\nSmall one\n---\n[a](#big-title) [b](#small-one)", nil},
		{"table separator is no setext", "| Col |\n|---|\n[a](#-col-)", []string{`"#-col-" names a missing anchor`}}}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := writeTree(t, map[string]string{
				"README.md": "# Readme\n", "go.mod": "module m\n",
				"docs/other.md": "# Title\n## Second part\n", "docs/sub/x.md": "",
			})
			docs := map[string]string{"docs/doc.md": tt.doc}
			assertProblems(t, linkProblems(os.DirFS(root), docs), tt.want...)
		})
	}
}

func TestHeadingSlug(t *testing.T) {
	tests := map[string]string{
		"Current state":                           "current-state",
		"9. Fitness functions":                    "9-fitness-functions",
		"4.1.1 Package managers (#344, ADR 0033)": "411-package-managers-344-adr-0033",
		"Amendment (#358, ADR 0037; Accepted)":    "amendment-358-adr-0037-accepted",
		"`creep scan` contract":                   "creep-scan-contract",
		"snake_case and dash-ed":                  "snake_case-and-dash-ed",
		"Décision":                                "décision",
		"Foo _bar_ and *baz*":                     "foo-bar-and-baz",
		"**Bold** `code_injection`":               "bold-code_injection",
		"<code>x</code> y":                        "x-y",
		"Invariants — never break these":          "invariants--never-break-these",
	}
	for heading, want := range tests {
		if got := headingSlug(heading); got != want {
			t.Errorf("headingSlug(%q) = %q, want %q", heading, got, want)
		}
	}
}
