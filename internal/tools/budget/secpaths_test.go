package main

import (
	"reflect"
	"testing"
	"testing/fstest"
)

func secPathsRepo() fstest.MapFS {
	return fstest.MapFS{
		"internal/gateway/doc.go":           {Data: []byte("package gateway\n")},
		"internal/mcp/doc.go":               {Data: []byte("package mcp\n")},
		"internal/reader/prompts/s.txt":     {Data: []byte("prompt\n")},
		"internal/tools/budget/doc.go":      {Data: []byte("package main\n")},
		"action.yml":                        {Data: []byte("name: creep\n")},
		".git/prompts/x":                    {Data: []byte("not a match\n")},
		".github/workflows/ci.yml":          {Data: []byte("on: push\n")},
		"testdata/apps/notadir/placeholder": {Data: []byte("x\n")},
	}
}

const secModel = "# Threat model\n\n```trust-boundary-packages\ninternal/gateway   TB4\ninternal/mcp       TB11\n```\n"

func TestCheckSecurityPaths(t *testing.T) {
	const owned = "*  @o\n# comment\n/internal/gateway/ @o\n/internal/mcp/ @o\nprompts/ @o\n/action.yml @o\n"
	tests := []struct {
		name   string
		model  string
		owners string
		want   []string
	}{
		{"every package owned, every entry matches", secModel, owned, nil},
		{"CRLF line endings", "```trust-boundary-packages\r\ninternal/gateway\r\n```\r\n", "/internal/gateway/ @o\r\n", nil},
		{"parent entry covers the package", "```trust-boundary-packages\ninternal/tools/budget\n```\n", "/internal/tools/ @o\n", nil},
		{"glob entry matches a directory", secModel, owned + "/internal/*/ @o\n", nil},
		{"missing package", secModel, "/internal/gateway/ @o\n",
			[]string{".github/CODEOWNERS: trust-boundary package internal/mcp has no entry"}},
		{"default owner does not cover", secModel, "* @o\n/internal/gateway/ @o\n",
			[]string{".github/CODEOWNERS: trust-boundary package internal/mcp has no entry"}},
		{"name prefix is not a parent", secModel, "/internal/gate @o\n/internal/mcp/ @o\n",
			[]string{".github/CODEOWNERS: trust-boundary package internal/gateway has no entry", ".github/CODEOWNERS:1: /internal/gate matches no path"}},
		{"glob entry does not mark a package", secModel, "/internal/*/ @o\n/internal/mcp/ @o\n",
			[]string{".github/CODEOWNERS: trust-boundary package internal/gateway has no entry"}},
		{"extra anchored entry", secModel, owned + "/internal/gone/ @o\n",
			[]string{".github/CODEOWNERS:7: /internal/gone/ matches no path"}},
		{"extra unanchored entry, .git ignored", secModel, owned + "x @o\n",
			[]string{".github/CODEOWNERS:7: x matches no path"}},
		{"directory entry naming a file", secModel, owned + "/action.yml/ @o\n",
			[]string{".github/CODEOWNERS:7: /action.yml/ matches no path"}},
		{"double star unsupported", secModel, owned + "/internal/**/doc.go @o\n",
			[]string{".github/CODEOWNERS:7: /internal/**/doc.go matches no path"}},
		{"listed package is not a directory", "```trust-boundary-packages\ninternal/gone\naction.yml\n../etc\n```\n", "",
			[]string{
				`docs/threat-model.md: trust-boundary package "internal/gone" is not a directory of this repository`,
				`docs/threat-model.md: trust-boundary package "action.yml" is not a directory of this repository`,
				`docs/threat-model.md: trust-boundary package "../etc" is not a directory of this repository`,
			}},
		{"no list", "# Threat model\n", owned,
			[]string{"docs/threat-model.md: no closed, non-empty ```trust-boundary-packages block"}},
		{"unclosed list", "```trust-boundary-packages\ninternal/gateway\n", owned,
			[]string{"docs/threat-model.md: no closed, non-empty ```trust-boundary-packages block"}},
		{"empty list", "```trust-boundary-packages\n\n```\n", owned,
			[]string{"docs/threat-model.md: no closed, non-empty ```trust-boundary-packages block"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := checkSecurityPaths(secPathsRepo(), []byte(tt.model), []byte(tt.owners))
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got %q\nwant %q", got, tt.want)
			}
		})
	}
}

// The repository's own threat model and CODEOWNERS must agree.
func TestSecurityPathsRepository(t *testing.T) {
	problems, err := securityPathProblems(config{root: "../../.."})
	if err != nil {
		t.Fatal(err)
	}
	if len(problems) > 0 {
		t.Errorf("problems: %q", problems)
	}
}
