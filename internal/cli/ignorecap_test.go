package cli

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/sneakercreepers/creep/internal/gitindex/gitindextest"
	"github.com/sneakercreepers/creep/internal/report"
	"github.com/sneakercreepers/creep/internal/vendortree"
)

// TestWalkPastIgnoreCapReadsEverything (v0.6 architecture review): a
// repository with more ignore patterns than vendortree.MaxIgnoreRules
// proves nothing, so the walk runs again and every file is read, not only
// those met after the cap. Under the cap the install is vendor and its
// bytes, whatever their names, are totalled for the report (threat model
// R9).
func TestWalkPastIgnoreCapReadsEverything(t *testing.T) {
	tests := []struct {
		name   string
		filler int
		vendor bool
	}{
		{"under the cap", 10, true},
		{"past the cap", vendortree.MaxIgnoreRules, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := t.TempDir()
			writeTreeFile(t, repo, ".gitignore", "deps/\n"+ignoreFiller(tt.filler))
			writeTreeFile(t, repo, "main.zig", "pub fn main() void {}\n")
			writeTreeFile(t, repo, "deps/lib/x.zig", "const x = 1;\n")
			writeTreeFile(t, repo, "deps/lib/notes.txt", "hello\n")
			writeTreeFile(t, repo, gitIndexPath, string(gitindextest.Build(gitindextest.Spec{Version: 2, Paths: []string{".gitignore", "main.zig"}})))
			got := walkTree(t, repo)
			if !tt.vendor {
				if hasVendor(got.gaps) || !slices.Contains(got.paths, "deps/lib/x.zig") || got.vendorBytes != 0 {
					t.Errorf("paths %v gaps %+v vendorBytes %d: want every file read", got.paths, got.gaps, got.vendorBytes)
				}
				if got.vendorCap != string(report.VendorCapRules) {
					t.Errorf("vendorCap = %q, want %q for the report", got.vendorCap, vendortree.CapIgnoreRules)
				}
				return
			}
			if got.vendorCap != "" {
				t.Errorf("vendorCap = %q under the cap", got.vendorCap)
			}
			if !slices.ContainsFunc(got.gaps, func(g report.NotEvaluated) bool { return g.Path == "deps/lib/x.zig" }) {
				t.Errorf("gaps %+v: the install must stay listed", got.gaps)
			}
			if want := int64(len("const x = 1;\n") + len("hello\n")); got.vendorBytes != want {
				t.Errorf("vendorBytes = %d, want %d", got.vendorBytes, want)
			}
		})
	}
}

// BenchmarkWalkMaxIgnore is the worst case of the vendor proof's pattern
// matching at each cap of vendortree (MaxIgnoreRules, MaxIgnoreSegments,
// MaxIgnorePatternBytes, MaxIgnoreWildcardUnits): a full walk of 2,000
// files three directories deep, each matched against every pattern.
// "at the pattern cap" holds MaxIgnoreRules patterns that match nothing
// but force the matcher through "**"; the segment case one pattern of
// MaxIgnoreSegments names ("x" and "**" in turn); the byte case literal
// names of MaxIgnorePatternBytes in all; the wildcard case bracket classes
// of MaxIgnoreWildcardUnits, which path.Match rescanned at every position;
// "max-size file" is one .gitignore of vendortree.MaxIgnoreBytes, past the
// caps, so the walk proves nothing and runs again.
func BenchmarkWalkMaxIgnore(b *testing.B) {
	for _, c := range ignoreCapCases() {
		b.Run(c.name, func(b *testing.B) {
			files := make([]string, 2000)
			for i := range files {
				files[i] = fmt.Sprintf("a%d/b%d/c%d/f%d.py", i%10, i%7, i%5, i)
			}
			benchWalk(b, c.ignore, files)
		})
	}
}

// BenchmarkWalkLongNames (v0.6 auditor review) is the worst case of long
// names: file and directory names of 255 bytes, the most a file system
// allows, against MaxIgnoreWildcardUnits of bracket classes that never
// match (path.Match rescanned them at every position, #388), unanchored or behind
// "**", or literal names of MaxIgnorePatternBytes; 200 files in one
// directory, or 50 files 15 directories deep. "no patterns" is the
// walk's own cost.
func BenchmarkWalkLongNames(b *testing.B) {
	long := func(i int) string {
		name := fmt.Sprintf("%04d", i)
		return strings.Repeat("a", 255-len(name)) + name
	}
	files := make([]string, 200)
	for i := range files {
		files[i] = "d/" + long(i)
	}
	var dir string
	for i := range 15 {
		dir += long(i) + "/"
	}
	deepFiles := make([]string, 50)
	for i := range deepFiles {
		deepFiles[i] = dir + long(i)
	}
	cases := []struct {
		name, ignore string
		files        []string
	}{
		{"wildcard cap, unanchored", "deps/\n" + bracketNames("", vendortree.MaxIgnoreWildcardUnits), files},
		{"star chunks at the wildcard cap", "deps/\n" + starChunks(vendortree.MaxIgnoreWildcardUnits), files},
		{"wildcard cap, anchored", "deps/\n" + bracketNames("/**/", vendortree.MaxIgnoreWildcardUnits), files},
		{"wildcard cap, 15 levels", "deps/\n" + bracketNames("/**/", vendortree.MaxIgnoreWildcardUnits), deepFiles},
		{"byte cap, 15 levels", "deps/\n" + literalNames(vendortree.MaxIgnorePatternBytes-len("deps")), deepFiles},
		{"no patterns, 15 levels", "", deepFiles},
	}
	for _, c := range cases {
		b.Run(c.name, func(b *testing.B) { benchWalk(b, c.ignore, c.files) })
	}
}

// BenchmarkWalkDeepChain (v0.6 auditor review): a chain of one-byte
// directories, each holding one file, against one pattern at the segment
// cap. Each directory is matched once, so the pattern's cost per entry does
// not grow with the depth; "no patterns" is the walk's own cost, which
// does (os.Root resolves each path name by name).
func BenchmarkWalkDeepChain(b *testing.B) {
	for _, depth := range []int{200, 1000} {
		files := make([]string, depth)
		dir := ""
		for i := range files {
			dir += "a/"
			files[i] = dir + "f"
		}
		for _, c := range []struct{ name, ignore string }{
			{"no patterns", ""},
			{"segment cap", "deps/\n" + segmentPattern(vendortree.MaxIgnoreSegments-1) + "\n"},
		} {
			b.Run(fmt.Sprintf("%s, depth %d", c.name, depth), func(b *testing.B) { benchWalk(b, c.ignore, files) })
		}
	}
}

func benchWalk(b *testing.B, ignore string, files []string) {
	repo := b.TempDir()
	writeTreeFile(b, repo, ".gitignore", ignore)
	for _, f := range files {
		writeTreeFile(b, repo, f, "x = 1\n")
	}
	writeTreeFile(b, repo, gitIndexPath, string(gitindextest.Build(gitindextest.Spec{Version: 2, Paths: []string{".gitignore"}})))
	root, err := os.OpenRoot(repo)
	if err != nil {
		b.Fatal(err)
	}
	defer root.Close()
	for b.Loop() {
		if _, err := walkRepo(context.Background(), root); err != nil {
			b.Fatal(err)
		}
	}
}

type ignoreCapCase struct{ name, ignore string }

func ignoreCapCases() []ignoreCapCase {
	return []ignoreCapCase{
		{"at the pattern cap", "deps/\n" + ignoreFiller(vendortree.MaxIgnoreRules-1)},
		{"one pattern at the segment cap", "deps/\n" + segmentPattern(vendortree.MaxIgnoreSegments-1) + "\n"},
		{"names at the byte cap", "deps/\n" + literalNames(vendortree.MaxIgnorePatternBytes-len("deps"))},
		{"brackets at the wildcard cap", "deps/\n" + bracketNames("", vendortree.MaxIgnoreWildcardUnits)},
		{"max-size file", maxSizeIgnore()},
	}
}

// ignoreFiller is n patterns that match no walked file but cost a full
// match each; the last name is literal, so they stay under the wildcard
// cap.
func ignoreFiller(n int) string {
	var s strings.Builder
	for i := range n {
		fmt.Fprintf(&s, "**/d%d/**/n%d.no\n", i, i)
	}
	return s.String()
}

// segmentPattern is one anchored pattern of n names, "x" and "**" in
// turn, so no run of "**" folds into one.
func segmentPattern(n int) string {
	parts := make([]string, n)
	for i := range parts {
		parts[i] = "x"
		if i%2 == 1 {
			parts[i] = "**"
		}
	}
	return "/" + strings.Join(parts, "/")
}

// literalNames is anchored one-name patterns of at most
// vendortree.MaxIgnoreNameBytes, n name bytes in all.
func literalNames(n int) string {
	var s strings.Builder
	for ; n > 0; n -= vendortree.MaxIgnoreNameBytes {
		fmt.Fprintf(&s, "/%s\n", strings.Repeat("l", min(n, vendortree.MaxIgnoreNameBytes)))
	}
	return s.String()
}

// bracketNames is patterns of one name each after prefix, a star then a
// bracket class of b-b ranges no file name matches, as long as
// vendortree.MaxIgnoreNameBytes allows, n wildcard units in all.
func bracketNames(prefix string, n int) string {
	var s strings.Builder
	for ; n > 0; n -= vendortree.MaxIgnoreNameBytes + 1 {
		k := min(n, vendortree.MaxIgnoreNameBytes+1) - 1 // a name of k bytes is k+1 wildcard units
		ranges := strings.Repeat("b-b", (k-3)/3)
		name := "*[" + ranges + "]"
		name += strings.Repeat("z", k-len(name))
		fmt.Fprintf(&s, "%s%s\n", prefix, name)
	}
	return s.String()
}

// starChunks is unanchored names of a star then a run of the letter the
// long file names repeat, ending in one they lack: each position of a
// name compares the run almost whole before it fails.
func starChunks(n int) string {
	var s strings.Builder
	for ; n > 0; n -= vendortree.MaxIgnoreNameBytes + 1 {
		k := min(n, vendortree.MaxIgnoreNameBytes+1) - 1 // a name of k bytes is k+1 wildcard units
		fmt.Fprintf(&s, "*%sz\n", strings.Repeat("a", max(k-2, 0)))
	}
	return s.String()
}

// maxSizeIgnore is an ignore file of exactly vendortree.MaxIgnoreBytes,
// filled with patterns.
func maxSizeIgnore() string {
	s := ignoreFiller(vendortree.MaxIgnoreBytes / len("**/d0/**/n0.no\n"))
	if len(s) > vendortree.MaxIgnoreBytes {
		s = s[:vendortree.MaxIgnoreBytes]
	}
	return s + strings.Repeat("#", vendortree.MaxIgnoreBytes-len(s))
}
