package repofile

import (
	"path"
	"strings"
	"testing"
)

// TestGlobSetMatchesPath (#388): the set changes what a match costs, not
// its answer. All patterns sit in one set, so each must stay inside its
// own states. Each is in gitGlob's grammar; the names cover the empty
// name, stars at either end, negated classes, ranges at their edges,
// control and non-ASCII bytes (path.Match's runes), invalid UTF-8 and
// patterns spanning more than one state word.
func TestGlobSetMatchesPath(t *testing.T) {
	long := strings.Repeat("a", 251) + "0042"
	patterns := []string{
		"*", "**", "?", "*.py", "a*b*c", "*a?", "[Bb]in", "[^a-c]x", "[a-z0-9_.]",
		"[A-Z]*[0-9]", "*[b-bb-bb-b]zz", "*" + strings.Repeat("a", 200) + "z",
		strings.Repeat("?", 130), "*" + strings.Repeat("?*", 70) + "0042", "ab", "z",
	}
	names := []string{
		"", "a", "ab", "abc", "aXbYc", "acb", "abcabc", ".py", "a.py", "a.pyc", "bin", "Bin", "pin", "bins",
		"ax", "dx", "x", "z", "_", ".", "-", "A1", "Ax9", "a1", "bzz", "abzz", "bz", "0042", long,
		strings.Repeat("a", 200) + "z", strings.Repeat("x", 129), strings.Repeat("x", 130),
		strings.Repeat("y", 70) + "0042", "\x01", "é", "\xff", "\xc3", "aé", "éx", "\xffx", "Aé9", "a\xe2\x82",
	}
	set := &globSet{}
	for _, p := range patterns {
		set.add(p)
	}
	for _, name := range names {
		got := setAnswers(set, name)
		for i, p := range patterns {
			want, err := path.Match(p, name)
			if err != nil {
				t.Fatalf("path.Match(%q): %v", p, err)
			}
			if got[i] != want {
				t.Errorf("set(%.20q, %.20q) = %v, path.Match %v", p, name, got[i], want)
			}
		}
	}
}

// TestGlobSetUnits: a byte and an accepting state per pattern, rounded up
// to whole words, so a file of short patterns pays for the words its pass
// reads.
func TestGlobSetUnits(t *testing.T) {
	tests := []struct {
		patterns []string
		want     int
	}{
		{nil, 0},
		{[]string{"*"}, 64},
		{[]string{strings.Repeat("?", 63)}, 64},
		{[]string{strings.Repeat("?", 64)}, 128},
		{[]string{"*z", "*z"}, 64},
	}
	for _, tt := range tests {
		set := &globSet{}
		for _, p := range tt.patterns {
			set.add(p)
		}
		if got := set.units(); got != tt.want {
			t.Errorf("units(%q) = %d, want %d", tt.patterns, got, tt.want)
		}
	}
}

// FuzzGlobSetMatchesPath: for any name, every pattern name gitGlob
// accepts answers as path.Match, side by side in one set.
func FuzzGlobSetMatchesPath(f *testing.F) {
	for _, s := range [][2]string{{"*.py\n?", "a.py"}, {"[!a-c]?*z\n*", "dxyz"}, {"*[Bb]in*\nb*", "obin"}, {"a?*", "aé"}} {
		f.Add(s[0], s[1])
	}
	f.Fuzz(func(t *testing.T, raw, name string) {
		if strings.Contains(name, "/") {
			return
		}
		set := &globSet{}
		var patterns []string
		for _, line := range strings.Split(raw, "\n") {
			if glob, ok := gitGlob(line); ok && strings.ContainsAny(glob, "*?[") {
				patterns = append(patterns, glob)
				set.add(glob)
			}
		}
		got := setAnswers(set, name)
		for i, p := range patterns {
			if want, _ := path.Match(p, name); got[i] != want {
				t.Fatalf("set(%q, %q) = %v, path.Match %v", p, name, got[i], want)
			}
		}
	})
}

// BenchmarkGlobSetManyRules is one 255-byte name against 2,048 patterns of
// "*z", which never die and never match: the tester's shape for #388.
func BenchmarkGlobSetManyRules(b *testing.B) {
	name := strings.Repeat("a", 251) + "0042"
	set := &globSet{}
	for range 2048 {
		set.add("*z")
	}
	for b.Loop() {
		if hits := set.matches(name); set.hit(hits, 0) {
			b.Fatal("matched")
		}
	}
}

// setAnswers is each pattern of set against name, as the cursor asks.
func setAnswers(set *globSet, name string) []bool {
	m := &nameMatch{name: name, set: set}
	out := make([]bool, len(set.patterns))
	for i, p := range set.patterns {
		out[i] = m.seg(ignoreRule{segs: []string{p}, ids: []int{i}}, 0)
	}
	return out
}
