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
// match each: "**" runs and wildcards force the matcher through every
// split of the path.
func fillerPatterns(n int) string {
	var b strings.Builder
	for i := range n {
		fmt.Fprintf(&b, "**/d%d/**/*.no\n", i)
	}
	return b.String()
}
