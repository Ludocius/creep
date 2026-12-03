package main

import (
	"strings"
	"testing"
)

// README.md stays a front page: at the cap passes, one line over fails,
// CRLF and a missing final newline count the same lines, and a missing
// README is an error, not a pass.
func TestReadmeProblems(t *testing.T) {
	lines := func(n int, eol string) string { return strings.Repeat("x"+eol, n) }
	tests := []struct {
		name    string
		readme  *string
		want    string // substring of the single problem; "" means no problem
		wantErr bool
	}{
		{"empty", ptr(""), "", false},
		{"at the cap", ptr(lines(maxReadmeLines, "\n")), "", false},
		{"one over", ptr(lines(maxReadmeLines+1, "\n")), "README.md is 161 lines, cap is 160", false},
		{"one over with CRLF", ptr(lines(maxReadmeLines+1, "\r\n")), "README.md is 161 lines", false},
		{"last line without newline", ptr(lines(maxReadmeLines, "\n") + "tail"), "README.md is 161 lines", false},
		{"blank lines count", ptr(strings.Repeat("\n", maxReadmeLines+1)), "README.md is 161 lines", false},
		{"missing", nil, "", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			files := map[string]string{"go.mod": "module example.com/m\n"}
			if tt.readme != nil {
				files["README.md"] = *tt.readme
			}
			got, err := readmeProblems(config{root: writeTree(t, files)})
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tt.wantErr)
			}
			assertOneProblem(t, got, tt.want)
		})
	}
}

func ptr(s string) *string { return &s }
