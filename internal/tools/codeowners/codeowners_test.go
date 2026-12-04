package codeowners

import (
	"reflect"
	"strings"
	"testing"
)

const sample = "* @o\n" + SectionStart + "\n# comment\n/internal/gateway/ @o\nprompts/ @o\n/action.yml @o\n" + SectionEnd + "\n/internal/tools/ @o\n"

func TestSection(t *testing.T) {
	tests := []struct {
		name    string
		data    string
		want    []string
		wantErr string
	}{
		{"entries between the markers only", sample, []string{"/internal/gateway/", "prompts/", "/action.yml"}, ""},
		{"CRLF", strings.ReplaceAll(sample, "\n", "\r\n"), []string{"/internal/gateway/", "prompts/", "/action.yml"}, ""},
		{"no end marker", SectionStart + "\n/a/ @o\n", nil, "needs one"},
		{"no start marker", "/a/ @o\n" + SectionEnd + "\n", nil, "needs one"},
		{"two start markers", SectionStart + "\n" + SectionStart + "\n/a/ @o\n" + SectionEnd + "\n", nil, "needs one"},
		{"end before start", SectionEnd + "\n/a/ @o\n" + SectionStart + "\n", nil, "needs one"},
		{"marker with a suffix is not a marker", SectionStart + "\n/a/ @o\n" + SectionEnd + " here\n", nil, "needs one"},
		{"empty section", SectionStart + "\n# nothing\n" + SectionEnd + "\n", nil, "is empty"},
		{"glob entry", SectionStart + "\n/internal/*/ @o\n" + SectionEnd + "\n", nil, "not a literal path"},
		{"negation entry", SectionStart + "\n!/a/ @o\n" + SectionEnd + "\n", nil, "not a literal path"},
		{"root entry", SectionStart + "\n/ @o\n" + SectionEnd + "\n", nil, "not a literal path"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Section([]byte(tt.data))
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("err = %v, want %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			var patterns []string
			for _, e := range got {
				patterns = append(patterns, e.Pattern)
			}
			if !reflect.DeepEqual(patterns, tt.want) {
				t.Errorf("got %q, want %q", patterns, tt.want)
			}
		})
	}
}

func TestCovers(t *testing.T) {
	tests := []struct {
		pattern, file string
		want          bool
	}{
		{"/internal/gateway/", "internal/gateway/call.go", true},
		{"/internal/gateway/", "internal/gateway/sub/x.go", true},
		{"/internal/gateway/", "internal/gateway", false},
		{"/internal/gateway/", "internal/gatewayx/a.go", false},
		{"/internal/gateway/", "x/internal/gateway/a.go", false},
		{"/action.yml", "action.yml", true},
		{"/action.yml", "action.yml.bak", false},
		{"/action.yml", "sub/action.yml", false},
		{"prompts/", "internal/reader/prompts/s.txt", true},
		{"prompts/", "prompts/a", true},
		{"prompts/", "internal/prompts", false},
		{"prompts/", "internal/promptsx/a", false},
		{"Makefile", "sub/Makefile", true},
		{".github/workflows/", ".github/workflows/ci.yml", true},
		{".github/workflows/", "x/.github/workflows/ci.yml", false},
		{"/Casks/", "casks/creep.rb", true},
		{"/Casks/", "CASKS/creep.rb", true},
		{"/internal/gateway/", "Internal/Gateway/call.go", true},
		{"prompts/", "internal/reader/Prompts/s.txt", true},
		{"/action.yml", "Action.YML", true},
		{"/internal/gateway/", "internal/gateway\u212a/a.go", false},
	}
	for _, tt := range tests {
		t.Run(tt.pattern+" "+tt.file, func(t *testing.T) {
			if got := (Entry{Pattern: tt.pattern}).Covers(tt.file); got != tt.want {
				t.Errorf("Covers = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestPackage(t *testing.T) {
	tests := []struct {
		pattern string
		want    bool
	}{
		{"/internal/mcp/", true},
		{"/internal/", false},
		{"/internal/mcp", false},
		{"internal/mcp/", false},
		{"/internal/mcpx/", false},
	}
	for _, tt := range tests {
		if got := (Entry{Pattern: tt.pattern}).Package("internal/mcp"); got != tt.want {
			t.Errorf("%s: Package = %v, want %v", tt.pattern, got, tt.want)
		}
	}
}
