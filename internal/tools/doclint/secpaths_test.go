package main

import (
	"os"
	"reflect"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/Ludocius/creep/internal/tools/codeowners"
)

func secPathsRepo() fstest.MapFS {
	return fstest.MapFS{
		"internal/gateway/doc.go":       {Data: []byte("package gateway\n")},
		"internal/mcp/doc.go":           {Data: []byte("package mcp\n")},
		"internal/reader/prompts/s.txt": {Data: []byte("prompt\n")},
		"internal/tools/budget/doc.go":  {Data: []byte("package main\n")},
		"action.yml":                    {Data: []byte("name: creep\n")},
		".git/x":                        {Data: []byte("hidden copy\n")},
		".claude/wt/y/doc.go":           {Data: []byte("hidden copy\n")},
		".github/workflows/ci.yml":      {Data: []byte("on: push\n")},
	}
}

const (
	secModel  = "# Threat model\n\n```trust-boundary-packages\ninternal/gateway   TB4\ninternal/mcp       TB11\n```\n"
	secStart  = codeowners.SectionStart + "\n"
	secEnd    = codeowners.SectionEnd + "\n"
	secOwned  = "*  @o\n" + secStart + "# comment\n/internal/gateway/ @o\n/internal/mcp/ @o\nprompts/ @o\n/action.yml @o\n" + secEnd
	noSection = ".github/CODEOWNERS: needs one \"" + codeowners.SectionStart + "\" line, then one \"" + codeowners.SectionEnd + "\" line"
	badFence  = "docs/threat-model.md: no closed, non-empty ```trust-boundary-packages block"
)

func TestSecurityPathProblems(t *testing.T) {
	tests := []struct {
		name   string
		model  string
		owners string
		want   []string
	}{
		{"every package listed, every entry matches", secModel, secOwned, nil},
		{"CRLF line endings", strings.ReplaceAll(secModel, "\n", "\r\n"), strings.ReplaceAll(secOwned, "\n", "\r\n"), nil},
		{"entry after the section may use a glob", secModel, secOwned + "/internal/*/ @o\n", nil},
		{"missing package", secModel, secStart + "/internal/gateway/ @o\n" + secEnd,
			[]string{".github/CODEOWNERS: trust-boundary package internal/mcp has no /internal/mcp/ entry in the Security-sensitive section"}},
		{"entry outside the section does not count", secModel, secStart + "/internal/gateway/ @o\n" + secEnd + "/internal/mcp/ @o\n",
			[]string{".github/CODEOWNERS: trust-boundary package internal/mcp has no /internal/mcp/ entry in the Security-sensitive section"}},
		{"parent entry does not count", "```trust-boundary-packages\ninternal/tools/budget\n```\n", secStart + "/internal/tools/ @o\n" + secEnd,
			[]string{".github/CODEOWNERS: trust-boundary package internal/tools/budget has no /internal/tools/budget/ entry in the Security-sensitive section"}},
		{"entry without the trailing slash does not count", secModel, secStart + "/internal/gateway/ @o\n/internal/mcp @o\n" + secEnd,
			[]string{".github/CODEOWNERS: trust-boundary package internal/mcp has no /internal/mcp/ entry in the Security-sensitive section"}},
		{"name prefix is neither a match nor a package", secModel, secStart + "/internal/gate @o\n/internal/mcp/ @o\n" + secEnd,
			[]string{`.github/CODEOWNERS:2: "/internal/gate" matches no path`, ".github/CODEOWNERS: trust-boundary package internal/gateway has no /internal/gateway/ entry in the Security-sensitive section"}},
		{"extra anchored entry", secModel, secOwned + "/internal/gone/ @o\n",
			[]string{`.github/CODEOWNERS:9: "/internal/gone/" matches no path`}},
		{"extra unanchored entry, hidden copies ignored", secModel, secOwned + "x @o\ny/ @o\n",
			[]string{`.github/CODEOWNERS:9: "x" matches no path`, `.github/CODEOWNERS:10: "y/" matches no path`}},
		{"directory entry naming a file", secModel, secOwned + "/action.yml/ @o\n",
			[]string{`.github/CODEOWNERS:9: "/action.yml/" matches no path`}},
		{"double star unsupported", secModel, secOwned + "/internal/**/doc.go @o\n",
			[]string{`.github/CODEOWNERS:9: "/internal/**/doc.go" matches no path`}},
		{"no section", secModel, "/internal/gateway/ @o\n/internal/mcp/ @o\n", []string{noSection}},
		{"glob inside the section", secModel, secStart + "/internal/*/ @o\n" + secEnd,
			[]string{`.github/CODEOWNERS:2: "/internal/*/" is not a literal path`}},
		{"listed package is not a directory", "```trust-boundary-packages\ninternal/gone\naction.yml\n../etc\n```\n", secOwned,
			[]string{
				`docs/threat-model.md: trust-boundary package "internal/gone" is not a directory of this repository`,
				`docs/threat-model.md: trust-boundary package "action.yml" is not a directory of this repository`,
				`docs/threat-model.md: trust-boundary package "../etc" is not a directory of this repository`,
			}},
		{"no list", "# Threat model\n", secOwned, []string{badFence}},
		{"unclosed list", "```trust-boundary-packages\ninternal/gateway\n", secOwned, []string{badFence}},
		{"empty list", "```trust-boundary-packages\n\n```\n", secOwned, []string{badFence}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := securityPathProblems(secPathsRepo(), tt.model, []byte(tt.owners))
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got %q\nwant %q", got, tt.want)
			}
		})
	}
}

// A CODEOWNERS that cannot be read stops the lint (exit 2), never passes.
func TestSecurityPathCheckNeedsCodeowners(t *testing.T) {
	if _, err := securityPathCheck(fstest.MapFS{}, map[string]string{threatModelPath: secModel}); err == nil {
		t.Fatal("no error without .github/CODEOWNERS")
	}
}

// The repository's own threat model and CODEOWNERS must agree.
func TestSecurityPathsRepository(t *testing.T) {
	fsys := os.DirFS("../../..")
	model, err := readBoundedFile(fsys, threatModelPath)
	if err != nil {
		t.Fatal(err)
	}
	problems, err := securityPathCheck(fsys, map[string]string{threatModelPath: string(model)})
	if err != nil {
		t.Fatal(err)
	}
	if len(problems) > 0 {
		t.Errorf("problems: %q", problems)
	}
}
