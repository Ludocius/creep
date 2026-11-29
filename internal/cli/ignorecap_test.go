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
// matching (vendortree.MaxIgnoreRules): a full walk of 2,000 files three
// directories deep, each matched against every pattern. "at the cap"
// holds MaxIgnoreRules patterns that match nothing but force the matcher
// through "**"; "max-size file" is one .gitignore of
// vendortree.MaxIgnoreBytes, past the cap, so the walk proves nothing and
// runs again.
func BenchmarkWalkMaxIgnore(b *testing.B) {
	cases := []struct {
		name   string
		ignore string
	}{
		{"at the cap", "deps/\n" + ignoreFiller(vendortree.MaxIgnoreRules-1)},
		{"max-size file", maxSizeIgnore()},
	}
	for _, c := range cases {
		b.Run(c.name, func(b *testing.B) {
			repo := b.TempDir()
			writeTreeFile(b, repo, ".gitignore", c.ignore)
			for i := range 2000 {
				writeTreeFile(b, repo, fmt.Sprintf("a%d/b%d/c%d/f%d.py", i%10, i%7, i%5, i), "x = 1\n")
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
		})
	}
}

// ignoreFiller is n patterns that match no walked file but cost a full
// match each.
func ignoreFiller(n int) string {
	var s strings.Builder
	for i := range n {
		fmt.Fprintf(&s, "**/d%d/**/*.no\n", i)
	}
	return s.String()
}

// maxSizeIgnore is an ignore file of exactly vendortree.MaxIgnoreBytes,
// filled with patterns.
func maxSizeIgnore() string {
	s := ignoreFiller(vendortree.MaxIgnoreBytes / len("**/d0/**/*.no\n"))
	if len(s) > vendortree.MaxIgnoreBytes {
		s = s[:vendortree.MaxIgnoreBytes]
	}
	return s + strings.Repeat("#", vendortree.MaxIgnoreBytes-len(s))
}
