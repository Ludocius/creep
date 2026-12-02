package vendortree

import (
	"fmt"
	"strings"
	"testing"

	"github.com/sneakercreepers/creep/internal/repofile"
)

// BenchmarkMatchLongNames (#388) is the matching cost per entry, without
// the walk's own file system cost, of the worst case for long names:
// entry names of 255 bytes, the most a file system allows, against
// MaxIgnoreWildcardBytes of wildcard names as long as MaxIgnoreNameBytes
// allows that never match. "brackets" are a star then a class of b-b
// ranges; "star chunks" a star then a run of the letter the names repeat,
// ending in one they lack; "?-led chunks" the same behind a "?", so no
// literal search can skip ahead. Unanchored names are matched against
// each entry's own name; anchored ones behind "**" are stepped through 15
// directories of long names first, as the walk steps them. The ms/entry
// metric is what the acceptance of #388 bounds (≤ 1 ms); cli
// BenchmarkWalkLongNames times the same patterns with the walk.
func BenchmarkMatchLongNames(b *testing.B) {
	cases := []struct {
		name, ignore string
		depth        int
	}{
		{"brackets, unanchored", wildcardLines("", bracketName), 0},
		{"brackets, anchored", wildcardLines("/**/", bracketName), 0},
		{"brackets, 15 levels", wildcardLines("/**/", bracketName), 15},
		{"star chunks", wildcardLines("", starChunk), 0},
		{"?-led chunks", wildcardLines("", questionChunk), 0},
	}
	names := make([]string, 200)
	for i := range names {
		names[i] = longName(i)
	}
	for _, c := range cases {
		b.Run(c.name, func(b *testing.B) {
			g := repofile.ParseGitIgnore(".", []byte(c.ignore))
			if capped := exceededCap(g.Size()); capped != "" || g.Size().WildcardBytes != MaxIgnoreWildcardBytes {
				b.Fatalf("patterns pass %q or miss the wildcard cap: %+v", capped, g.Size())
			}
			benchEntries(b, g, names, c.depth)
		})
	}
}

// benchEntries steps a cursor through depth long directory names, then
// matches every name in that directory, and reports the cost per entry.
func benchEntries(b *testing.B, g repofile.GitIgnore, names []string, depth int) {
	for b.Loop() {
		c := g.Cursor()
		for i := range depth {
			if matched, _ := c.Match(longName(i), true); matched {
				b.Fatal("a directory matched")
			}
			c = c.Step(longName(i))
		}
		for _, n := range names {
			if matched, _ := c.Match(n, false); matched {
				b.Fatal("a file matched")
			}
		}
	}
	entries := float64(b.N * (depth + len(names)))
	b.ReportMetric(float64(b.Elapsed().Nanoseconds())/1e6/entries, "ms/entry")
}

// longName is a 255-byte name of "a" ending in i.
func longName(i int) string {
	tail := fmt.Sprintf("%04d", i)
	return strings.Repeat("a", 255-len(tail)) + tail
}

// wildcardLines is patterns of one name of k bytes each after prefix,
// MaxIgnoreWildcardBytes in all.
func wildcardLines(prefix string, name func(k int) string) string {
	var s strings.Builder
	for n := MaxIgnoreWildcardBytes; n > 0; n -= MaxIgnoreNameBytes {
		fmt.Fprintf(&s, "%s%s\n", prefix, name(min(n, MaxIgnoreNameBytes)))
	}
	return s.String()
}

func bracketName(k int) string {
	name := "*[" + strings.Repeat("b-b", (k-3)/3) + "]"
	return name + strings.Repeat("z", k-len(name))
}

func starChunk(k int) string { return "*" + strings.Repeat("a", k-2) + "z" }

func questionChunk(k int) string { return "*?" + strings.Repeat("a", k-3) + "z" }
