package vendortree

import (
	"fmt"
	"strings"
	"testing"

	"github.com/sneakercreepers/creep/internal/repofile"
)

// BenchmarkMatchLongNames (#388) is the matching cost per entry, without
// the walk's own file system cost, of the worst cases for long names:
// entry names of 255 bytes, the most a file system allows, against
// wildcard names filling MaxIgnoreWildcardUnits that never match.
// "brackets" are names of MaxIgnoreNameBytes, a star then a class of b-b
// ranges; "star chunks" a star then a run of the letter the entry names
// repeat, ending in one they lack; "?-led chunks" the same behind a "?";
// "many *z" as many two-byte names as MaxIgnoreRules allows, which never
// die; "files of *z" one "*z" in each of as many ignore files as the cap
// allows (64 units each; "files of two words" 128), all applying to the
// entry, as a chain of nested .gitignore files would; "chain of anchored
// *z" the same with "/**/*z" stepped 15 levels down. Anchored names behind "**" are stepped through 15
// directories of long names first, as the walk steps them. The ms/entry
// metric is what the acceptance of #388 bounds (≤ 1 ms); cli
// BenchmarkWalkLongNames times the same patterns with the walk.
func BenchmarkMatchLongNames(b *testing.B) {
	manyZ := (MaxIgnoreRules - 1) * 3 // "*z" is 3 units; the rule cap binds first
	cases := []struct {
		name   string
		ignore []string
		depth  int
	}{
		{"brackets, unanchored", fill("", bracketName, MaxIgnoreWildcardUnits), 0},
		{"brackets, anchored", fill("/**/", bracketName, MaxIgnoreWildcardUnits), 0},
		{"brackets, 15 levels", fill("/**/", bracketName, MaxIgnoreWildcardUnits), 15},
		{"star chunks", fill("", starChunk, MaxIgnoreWildcardUnits), 0},
		{"?-led chunks", fill("", questionChunk, MaxIgnoreWildcardUnits), 0},
		{"many *z", fill("", shortStar, min(manyZ, MaxIgnoreWildcardUnits)), 0},
		{"many anchored *z", fill("/**/", shortStar, min(manyZ, MaxIgnoreWildcardUnits)), 0},
		{"files of *z", filesOf("*z", MaxIgnoreWildcardUnits/64), 0},
		{"files of two words", filesOf(starChunk(64), MaxIgnoreWildcardUnits/128), 0},
		{"chain of anchored *z", filesOf("/**/*z", MaxIgnoreWildcardUnits/64), 15},
	}
	names := make([]string, 200)
	for i := range names {
		names[i] = longName(i)
	}
	for _, c := range cases {
		b.Run(c.name, func(b *testing.B) {
			ignores := parseAll(b, c.ignore)
			benchEntries(b, ignores, names, c.depth)
		})
	}
}

// parseAll parses each ignore file and fails unless together they pass no
// cap and fill the wildcard cap to within one file's rounding.
func parseAll(b *testing.B, files []string) []repofile.GitIgnore {
	var all repofile.IgnoreSize
	var ignores []repofile.GitIgnore
	for _, data := range files {
		g := repofile.ParseGitIgnore(".", []byte(data))
		all.Add(g.Size())
		ignores = append(ignores, g)
	}
	if capped := exceededCap(all); capped != "" || all.WildcardUnits+256 < MaxIgnoreWildcardUnits && all.Rules < MaxIgnoreRules-1 {
		b.Fatalf("patterns pass %q or miss the caps: %+v", capped, all)
	}
	return ignores
}

// benchEntries steps a cursor per ignore file through depth long
// directory names, then matches every name in that directory against
// each cursor, as Proofs.ignores does when none matches, and reports the
// cost per entry.
func benchEntries(b *testing.B, ignores []repofile.GitIgnore, names []string, depth int) {
	for b.Loop() {
		cursors := make([]repofile.IgnoreCursor, len(ignores))
		for i, g := range ignores {
			cursors[i] = g.Cursor()
		}
		for i := range depth {
			matchNone(b, cursors, longName(i), true)
			for j := range cursors {
				cursors[j] = cursors[j].Step(longName(i))
			}
		}
		for _, n := range names {
			matchNone(b, cursors, n, false)
		}
	}
	entries := float64(b.N * (depth + len(names)))
	b.ReportMetric(float64(b.Elapsed().Nanoseconds())/1e6/entries, "ms/entry")
}

func matchNone(b *testing.B, cursors []repofile.IgnoreCursor, name string, dir bool) {
	for _, c := range cursors {
		if matched, _ := c.Match(name, dir); matched {
			b.Fatalf("%.20q matched", name)
		}
	}
}

// longName is a 255-byte name of "a" ending in i.
func longName(i int) string {
	tail := fmt.Sprintf("%04d", i)
	return strings.Repeat("a", 255-len(tail)) + tail
}

// fill is one ignore file of wildcard names after prefix, each of k bytes
// (k+1 units) for the longest k name allows, until units are spent.
func fill(prefix string, name func(k int) string, units int) []string {
	var s strings.Builder
	k := len(name(MaxIgnoreNameBytes))
	for ; units >= k+1; units -= k + 1 {
		fmt.Fprintf(&s, "%s%s\n", prefix, name(MaxIgnoreNameBytes))
	}
	return []string{s.String()}
}

// filesOf is n ignore files of one name each.
func filesOf(name string, n int) []string {
	files := make([]string, n)
	for i := range files {
		files[i] = name + "\n"
	}
	return files
}

func bracketName(k int) string {
	name := "*[" + strings.Repeat("b-b", (k-3)/3) + "]"
	return name + strings.Repeat("z", k-len(name))
}

func starChunk(k int) string { return "*" + strings.Repeat("a", k-2) + "z" }

func questionChunk(k int) string { return "*?" + strings.Repeat("a", k-3) + "z" }

func shortStar(int) string { return "*z" }
