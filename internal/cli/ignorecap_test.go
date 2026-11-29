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
				return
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
// MaxIgnorePatternBytes, MaxIgnoreWildcardBytes): a full walk of 2,000
// files three directories deep, each matched against every pattern.
// "at the pattern cap" holds MaxIgnoreRules patterns that match nothing
// but force the matcher through "**"; the segment case one pattern of
// MaxIgnoreSegments names ("x" and "**" in turn); the byte case literal
// names of MaxIgnorePatternBytes in all; the wildcard case bracket classes
// of MaxIgnoreWildcardBytes, rescanned at every position of each name;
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

// BenchmarkWalkLongNames (v0.6 auditor review) is the wildcard cap's worst
// case: 200 files whose names are 255 bytes, the most a file system
// allows, against MaxIgnoreWildcardBytes of bracket classes that never
// match, unanchored (matched against the file name) and anchored behind
// "**" (matched against every name of the path).
func BenchmarkWalkLongNames(b *testing.B) {
	files := make([]string, 200)
	for i := range files {
		name := fmt.Sprintf("%04d.py", i)
		files[i] = "d/" + strings.Repeat("a", 255-len(name)) + name
	}
	for _, c := range []struct{ name, prefix string }{{"unanchored", ""}, {"anchored", "/**/"}} {
		b.Run(c.name, func(b *testing.B) {
			benchWalk(b, "deps/\n"+bracketNames(c.prefix, vendortree.MaxIgnoreWildcardBytes), files)
		})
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
		{"brackets at the wildcard cap", "deps/\n" + bracketNames("", vendortree.MaxIgnoreWildcardBytes)},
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
// vendortree.MaxIgnoreNameBytes allows, n wildcard bytes in all.
func bracketNames(prefix string, n int) string {
	var s strings.Builder
	for ; n > 0; n -= vendortree.MaxIgnoreNameBytes {
		k := min(n, vendortree.MaxIgnoreNameBytes)
		ranges := strings.Repeat("b-b", (k-3)/3)
		name := "*[" + ranges + "]"
		name += strings.Repeat("z", k-len(name))
		fmt.Fprintf(&s, "%s%s\n", prefix, name)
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
