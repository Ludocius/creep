package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/Ludocius/creep/internal/tools/codeowners"
)

// ownersText has a default owner that must never count, a section and an
// entry after the section that must not count either.
const ownersText = "* @o\n" + codeowners.SectionStart + "\n/internal/gateway/ @o\nprompts/ @o\n" +
	codeowners.SectionEnd + "\n/internal/tools/ @o\n"

// fileOwners adds a single-file entry, as the section listed cli/filerole.go
// before #676 (#602): an entry may still name one file.
var fileOwners = strings.Replace(ownersText, "prompts/ @o\n", "prompts/ @o\n/internal/cli/filerole.go @o\n", 1)

// selfOwners lists CODEOWNERS in its own section, as the repository does (#620).
var selfOwners = strings.Replace(ownersText, "prompts/ @o\n", "prompts/ @o\n/.github/CODEOWNERS @o\n", 1)

func labeledEvent(t *testing.T, labels ...string) string {
	t.Helper()
	var named []map[string]string
	for _, l := range labels {
		named = append(named, map[string]string{"name": l})
	}
	pr := map[string]any{"number": 7, "title": "fix(ci): check titles", "body": "x", "commits": 1, "labels": named}
	data, err := json.Marshal(map[string]any{"pull_request": pr})
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestSecurityLabel(t *testing.T) {
	const want = `changes security-sensitive paths ("internal/gateway/call.go") without the "security-sensitive" label`
	tests := []struct {
		name       string
		labels     []string
		files      string
		base, head string
		code       int
		out        string
	}{
		{"listed path without label fails", nil, "internal/gateway/call.go\x00", ownersText, ownersText, 1, want},
		{"other labels do not count", []string{"security", "area/ci"}, "internal/gateway/call.go\x00", ownersText, ownersText, 1, want},
		{"listed path with label passes", []string{"security", securityLabel}, "internal/gateway/call.go\x00", ownersText, ownersText, 0, "prcheck: ok"},
		{"unanchored entry at depth", nil, "internal/reader/prompts/s.txt\x00", ownersText, ownersText, 1, `("internal/reader/prompts/s.txt")`},
		{"unlisted path passes", nil, "internal/cli/scan.go\x00", ownersText, ownersText, 0, "prcheck: ok"},
		{"default owner never counts", nil, "README.md\x00", ownersText, ownersText, 0, "prcheck: ok"},
		{"entry after the section does not count", nil, "internal/tools/x.go\x00", ownersText, ownersText, 0, "prcheck: ok"},
		{"entry dropped in the head still counts from the base", nil, "internal/gateway/call.go\x00", ownersText,
			"* @o\n" + codeowners.SectionStart + "\nprompts/ @o\n" + codeowners.SectionEnd + "\n", 1, want},
		{"entry added in the head counts", nil, "internal/mcp/x.go\x00", ownersText,
			strings.Replace(ownersText, "prompts/ @o\n", "prompts/ @o\n/internal/mcp/ @o\n", 1), 1, `("internal/mcp/x.go")`},
		{"base without a section", nil, "internal/gateway/call.go\x00", "* @o\n", ownersText, 1, want},
		{"head without a section fails", nil, "README.md\x00", ownersText, "* @o\n", 1, "needs one"},
		{"head with a glob in the section fails", nil, "README.md\x00", ownersText,
			strings.Replace(ownersText, "prompts/", "/internal/*/", 1), 1, "is not a literal path"},
		{"file entry needs the label", nil, "internal/cli/filerole.go\x00", ownersText, fileOwners, 1, `("internal/cli/filerole.go")`},
		{"file entry does not cover its siblings", nil, "internal/cli/scan.go\x00internal/cli/filerole.go.orig\x00", ownersText, fileOwners, 0, "prcheck: ok"},
		{"file entry is matched without case", nil, "internal/CLI/FileRole.go\x00", ownersText, fileOwners, 1, `("internal/CLI/FileRole.go")`},
		{"list change without label fails", nil, ".github/CODEOWNERS\x00", selfOwners, selfOwners, 1, `(".github/CODEOWNERS")`},
		{"list change with label passes", []string{securityLabel}, ".github/CODEOWNERS\x00", selfOwners, selfOwners, 0, "prcheck: ok"},
		{"list dropping itself still needs the label", nil, ".github/CODEOWNERS\x00", selfOwners, ownersText, 1, `(".github/CODEOWNERS")`},
		{"list entry does not cover other github files", nil, ".github/CODEOWNERS.bak\x00.github/dependabot.yml\x00", selfOwners, selfOwners, 0, "prcheck: ok"},
		{"many paths are cut", nil, strings.Repeat("internal/gateway/a.go\x00", 7), ownersText, ownersText, 1, `"internal/gateway/a.go", …)`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			in := newInputs(t, labeledEvent(t, tt.labels...), tt.files)
			in.baseCodeowners = writeTemp(t, "base-codeowners", tt.base)
			writeTree(t, in.root, codeowners.Path, tt.head)
			var out bytes.Buffer
			code := run(in, &out)
			if code != tt.code || !strings.Contains(out.String(), tt.out) {
				t.Fatalf("run() = %d, %q; want %d and %q", code, out.String(), tt.code, tt.out)
			}
		})
	}
}

// The repository's own CODEOWNERS must hold a valid section, or every pull
// request would fail.
func TestRepositorySection(t *testing.T) {
	if _, err := codeowners.Section([]byte(readRepoFile(t, codeowners.Path))); err != nil {
		t.Fatal(err)
	}
}

// The repository's section must label a change to the file-role rules
// (threat model R31, #602), their own package since #676, without labeling
// the rest of internal/cli, which wires every command and calls them.
func TestRepositorySectionFileRole(t *testing.T) {
	entries, err := codeowners.Section([]byte(readRepoFile(t, codeowners.Path)))
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		file string
		want bool
	}{
		{"internal/filerole/filerole.go", true},
		{"internal/filerole/filerole_test.go", true},
		{"internal/filerole/doc.go", true},
		{"internal/cli/pipeline.go", false},
		{"internal/cli/scan.go", false},
		{"internal/cli/doc.go", false},
	}
	for _, tt := range tests {
		if got := coveredByAny(tt.file, entries); got != tt.want {
			t.Errorf("coveredByAny(%q) = %v, want %v", tt.file, got, tt.want)
		}
	}
}

// The repository's section must list CODEOWNERS itself, so a pull request
// that drops an entry from the list needs the label too (#620).
func TestRepositorySectionListsItself(t *testing.T) {
	entries, err := codeowners.Section([]byte(readRepoFile(t, codeowners.Path)))
	if err != nil {
		t.Fatal(err)
	}
	if !coveredByAny(codeowners.Path, entries) {
		t.Fatalf("the Security-sensitive section does not cover %s", codeowners.Path)
	}
}
