package repofile

import "testing"

// TestGitIgnoreSize: Size counts the pattern names a match walks (a run of
// "**" once, comments and blanks none) and their bytes, so a caller can cap
// the cost of matching, not only the pattern count.
func TestGitIgnoreSize(t *testing.T) {
	tests := []struct {
		data         string
		rules, segs  int
		patternBytes int
	}{
		{"", 0, 0, 0},
		{"# comment\n\n", 0, 0, 0},
		{"deps/\n", 1, 1, 4},
		{"/a/**/**/b\n*.gen\n", 2, 4, 9},
		{"[bad\n", 0, 0, 0},
	}
	for _, tt := range tests {
		g := ParseGitIgnore(".", []byte(tt.data))
		segs, n := g.Size()
		if g.Rules() != tt.rules || segs != tt.segs || n != tt.patternBytes {
			t.Errorf("%q: Rules %d, Size %d, %d; want %d, %d, %d", tt.data, g.Rules(), segs, n, tt.rules, tt.segs, tt.patternBytes)
		}
	}
}
