package repofile

import (
	"path"
	"strings"
	"testing"
)

// TestNameGlobMatchesPath (#388): the automaton changes what a match
// costs, not its answer. Each pattern is in gitGlob's grammar; the names
// cover the empty name, stars at either end, negated classes, ranges at
// their edges, control and non-ASCII bytes (path.Match's runes), invalid
// UTF-8 and patterns of more than one state word.
func TestNameGlobMatchesPath(t *testing.T) {
	long := strings.Repeat("a", 251) + "0042"
	tests := []struct {
		pattern string
		names   []string
	}{
		{"*", []string{"", "a", long, "é", "\xff"}},
		{"**", []string{"", "a", "é"}},
		{"?", []string{"", "a", "ab", "é", "\xc3", "\x01"}},
		{"*.py", []string{".py", "a.py", "a.pyc", "a.p", "é.py"}},
		{"a*b*c", []string{"abc", "aXbYc", "acb", "abcabc", "ab"}},
		{"*a?", []string{"ab", "a", "xxab", "aé", "a\xe2\x82"}},
		{"[Bb]in", []string{"bin", "Bin", "pin", "bins"}},
		{"[^a-c]x", []string{"ax", "dx", "éx", "\xffx", "x"}},
		{"[a-z0-9_.]", []string{"a", "z", "0", "9", "_", ".", "A", "-"}},
		{"[A-Z]*[0-9]", []string{"A1", "Ax9", "a1", "A", "Aé9"}},
		{"*[b-bb-bb-b]zz", []string{long, "bzz", "abzz", "bz"}},
		{"*" + strings.Repeat("a", 200) + "z", []string{long, strings.Repeat("a", 200) + "z", "z"}},
		{strings.Repeat("?", 130), []string{strings.Repeat("x", 129), strings.Repeat("x", 130), strings.Repeat("x", 131)}},
		{"*" + strings.Repeat("?*", 70) + "0042", []string{long, "0042", strings.Repeat("y", 70) + "0042"}},
		{"plain", []string{"plain", "plai", "plainx"}},
		{"naïve", []string{"naïve", "naive"}},
	}
	for _, tt := range tests {
		g := newNameGlob(tt.pattern)
		for _, name := range tt.names {
			want, err := path.Match(tt.pattern, name)
			if err != nil {
				t.Fatalf("path.Match(%q): %v", tt.pattern, err)
			}
			if got := g.match(name); got != want {
				t.Errorf("match(%.20q, %.20q) = %v, path.Match %v", tt.pattern, name, got, want)
			}
		}
	}
}

// FuzzNameGlobMatchesPath: for any name, the matcher answers as
// path.Match on every pattern name gitGlob accepts.
func FuzzNameGlobMatchesPath(f *testing.F) {
	for _, s := range [][2]string{{"*.py", "a.py"}, {"[!a-c]?*z", "dxyz"}, {"*[Bb]in*", "obin"}, {"a?*", "aé"}} {
		f.Add(s[0], s[1])
	}
	f.Fuzz(func(t *testing.T, raw, name string) {
		glob, ok := gitGlob(raw)
		if !ok || glob == "**" || strings.Contains(name, "/") {
			return
		}
		want, _ := path.Match(glob, name)
		if got := newNameGlob(glob).match(name); got != want {
			t.Fatalf("match(%q, %q) = %v, path.Match %v", glob, name, got, want)
		}
	})
}

// BenchmarkNameGlobLongName is one 255-byte name against 4 KiB of bracket
// classes that never match, the cost #388 bounds.
func BenchmarkNameGlobLongName(b *testing.B) {
	name := strings.Repeat("a", 251) + "0042"
	var globs []*nameGlob
	for range 16 {
		globs = append(globs, newNameGlob("*["+strings.Repeat("b-b", 84)+"]z"))
	}
	for b.Loop() {
		for _, g := range globs {
			if g.match(name) {
				b.Fatal("matched")
			}
		}
	}
}
