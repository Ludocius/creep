package vendortree

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/sneakercreepers/creep/internal/gitindex/gitindextest"
)

var errScanDeadline = errors.New("scan deadline")

// Past the deadline the vendor-tree proof neither reads the git index nor
// stats the tree, so the walk cannot be held there; nothing is proven, so
// a file under an installed tree is listed like first-party code. Before
// the deadline the same tree is proven, so the check is what changed.
func TestProofsStopAtDeadline(t *testing.T) {
	tests := []struct {
		name string
		cut  bool
		want bool
	}{
		{"before the deadline", false, true},
		{"past the deadline", true, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := installRepo(t, "deps/\n")
			ctx, cancel := context.WithCancelCause(context.Background())
			defer cancel(nil)
			if tt.cut {
				cancel(errScanDeadline)
			}
			proofs := New(ctx, openTree(t, repo))
			if got := proofs.Proven("deps/ok/addon.c"); got != tt.want || proofs.loaded == tt.cut {
				t.Fatalf("Proven = %v (index read %v), want %v (index read %v)", got, proofs.loaded, tt.want, !tt.cut)
			}
		})
	}
}

// TestProofsCapIgnoreRules (v0.6 architecture review): past MaxIgnoreRules
// patterns over every ignore file the walk loads, nothing is proven and
// Overflowed says so, so the caller reads every file (fail safe). At the
// cap the install is still proven. The patterns past the cap may sit in a
// nested .gitignore read late in the walk.
func TestProofsCapIgnoreRules(t *testing.T) {
	tests := []struct {
		name     string
		root     int // filler patterns in the root .gitignore, beside deps/
		nested   int // filler patterns in web/.gitignore
		want     bool
		overflow bool
	}{
		{"under the cap", 10, 0, true, false},
		{"at the cap", MaxIgnoreRules - 1, 0, true, false},
		{"past the cap at the root", MaxIgnoreRules, 0, false, true},
		{"past the cap in a nested file", MaxIgnoreRules - 1, 1, false, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := installRepo(t, "deps/\n"+fillerPatterns(tt.root))
			if tt.nested > 0 {
				writeTreeFile(t, repo, "web/.gitignore", fillerPatterns(tt.nested))
				writeTreeFile(t, repo, "web/x.py", "x\n")
			}
			proofs := openProofs(t, repo)
			if tt.nested > 0 {
				proofs.Proven("web/x.py")
			}
			if got := proofs.Proven("deps/ok/addon.c"); got != tt.want || proofs.Overflowed() != tt.overflow {
				t.Errorf("Proven = %v, Overflowed = %v; want %v, %v", got, proofs.Overflowed(), tt.want, tt.overflow)
			}
		})
	}
}

// TestProofsCapIgnoreSegmentsAndBytes (v0.6 tester and auditor reviews):
// one pattern can cost as much as thousands, so the pattern names, their
// bytes, the bytes of wildcard names and the longest name are capped too.
// "deps/" is one literal name of 4 bytes; the other patterns fill the rest
// of a cap or go one past it.
func TestProofsCapIgnoreSegmentsAndBytes(t *testing.T) {
	tests := []struct {
		name     string
		pattern  string
		want     bool
		overflow bool
	}{
		{"at the segment cap", segmentPattern(MaxIgnoreSegments - 1), true, false},
		{"past the segment cap", segmentPattern(MaxIgnoreSegments), false, true},
		{"at the byte cap", literalNames(MaxIgnorePatternBytes - len("deps")), true, false},
		{"past the byte cap", literalNames(MaxIgnorePatternBytes - len("deps") + 1), false, true},
		{"at the wildcard cap", wildcardNames(MaxIgnoreWildcardBytes), true, false},
		{"past the wildcard cap", wildcardNames(MaxIgnoreWildcardBytes + 1), false, true},
		{"longest name at the cap", "/" + strings.Repeat("l", MaxIgnoreNameBytes), true, false},
		{"one name past the cap", "/" + strings.Repeat("l", MaxIgnoreNameBytes+1), false, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			proofs := openProofs(t, installRepo(t, "deps/\n"+tt.pattern+"\n"))
			if got := proofs.Proven("deps/ok/addon.c"); got != tt.want || proofs.Overflowed() != tt.overflow {
				t.Errorf("Proven = %v, Overflowed = %v; want %v, %v", got, proofs.Overflowed(), tt.want, tt.overflow)
			}
		})
	}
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

// literalNames is anchored one-name patterns of MaxIgnoreNameBytes or
// fewer bytes, n name bytes in all.
func literalNames(n int) string {
	return namesOf(n, func(k int) string { return "/" + strings.Repeat("l", k) })
}

// wildcardNames is unanchored one-name patterns, a star then letters, n
// name bytes in all.
func wildcardNames(n int) string {
	return namesOf(n, func(k int) string { return "*" + strings.Repeat("a", k-1) })
}

func namesOf(n int, name func(k int) string) string {
	var lines []string
	for ; n > 0; n -= MaxIgnoreNameBytes {
		lines = append(lines, name(min(n, MaxIgnoreNameBytes)))
	}
	return strings.Join(lines, "\n")
}

// installRepo is a repository with an ignored, untracked install at
// deps/ok and one tracked file.
func installRepo(t *testing.T, ignore string) string {
	t.Helper()
	repo := t.TempDir()
	writeTreeFile(t, repo, ".gitignore", ignore)
	writeTreeFile(t, repo, "deps/ok/addon.c", "int x;\n")
	writeTreeFile(t, repo, "app.py", "print(1)\n")
	writeTreeFile(t, repo, IndexPath, string(gitindextest.Build(gitindextest.Spec{Version: 2, Paths: []string{"app.py"}})))
	return repo
}

// fillerPatterns are n patterns that match no walked file but cost a full
// match each: "**" runs force the matcher through every split of the
// path. The last name is literal, so the fillers stay under the wildcard
// cap.
func fillerPatterns(n int) string {
	var b strings.Builder
	for i := range n {
		fmt.Fprintf(&b, "**/d%d/**/n%d.no\n", i, i)
	}
	return b.String()
}
