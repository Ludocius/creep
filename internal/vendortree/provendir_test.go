package vendortree

import (
	"context"
	"testing"

	"github.com/Ludocius/creep/internal/gitindex/gitindextest"
)

// TestProvenDir (#472): a directory is proven only when it is the topmost
// ignored directory and git tracks nothing at, under or above it (a
// submodule), and then every file under it is Proven, so a caller that
// lists it once hides nothing a file-by-file walk would read.
func TestProvenDir(t *testing.T) {
	repo := t.TempDir()
	writeTreeFile(t, repo, ".gitignore", "deps/\n/out\nmixed/\nsm/deps/\né/\n")
	writeTreeFile(t, repo, "web/.gitignore", "node_modules/\n")
	writeTreeFile(t, repo, ".git/info/exclude", "local/\n")
	tracked := []string{".gitignore", "web/.gitignore", "app.zig", "mixed/kept.zig", "sm"}
	writeTreeFile(t, repo, IndexPath, string(gitindextest.Build(gitindextest.Spec{Version: 2, Paths: tracked})))
	files := []string{
		"deps/lib/a.nim", "out/bundle.x", "mixed/other.zig", "sm/deps/x.zig", "é/x.zig",
		"web/node_modules/react/index.js", "local/tool.nim", "node_modules/x/index.js", "src/out/a.zig",
	}
	for _, f := range files {
		writeTreeFile(t, repo, f, "x\n")
	}
	tests := []struct {
		dir  string
		want bool
	}{
		{"deps", true},
		{"out", true},
		{"local", true},            // info/exclude
		{"web/node_modules", true}, // a nested ignore file
		{"deps/lib", false},        // not the topmost ignored directory
		{"web/node_modules/react", false},
		{"mixed", false},        // ignored, but a file in it is tracked
		{"sm/deps", false},      // a tracked path above it may hold it
		{"node_modules", false}, // a well-known name proves nothing
		{"src/out", false},      // /out is anchored at the root
		{"src", false},
		{"é", false}, // not ASCII
		{".", false},
	}
	proofs := openProofs(t, repo)
	for _, tt := range tests {
		for range 2 { // the second answer comes from the cache
			if got := proofs.ProvenDir(tt.dir); got != tt.want {
				t.Errorf("ProvenDir(%q) = %v, want %v", tt.dir, got, tt.want)
			}
		}
	}
	for _, f := range files {
		for _, tt := range tests {
			if tt.want && under(f, tt.dir) && !proofs.Proven(f) {
				t.Errorf("%q is under proven %q but not Proven", f, tt.dir)
			}
		}
	}
}

// TestProvenDirFailsClosed: past the scan deadline, with no index or with a
// catch-all pattern nothing is proven.
func TestProvenDirFailsClosed(t *testing.T) {
	index := string(gitindextest.Build(gitindextest.Spec{Version: 2, Paths: []string{".gitignore"}}))
	tests := []struct {
		name, ignore, index string
		cancel              bool
	}{
		{"deadline passed", "deps/\n", index, true},
		{"no index", "deps/\n", "", false},
		{"catch-all pattern", "*\n", index, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := t.TempDir()
			writeTreeFile(t, repo, ".gitignore", tt.ignore)
			writeTreeFile(t, repo, "deps/a.zig", "x\n")
			if tt.index != "" {
				writeTreeFile(t, repo, IndexPath, tt.index)
			}
			ctx, cancel := context.WithCancel(context.Background())
			if tt.cancel {
				cancel()
			}
			defer cancel()
			if New(ctx, openTree(t, repo)).ProvenDir("deps") {
				t.Error("ProvenDir(deps) = true")
			}
		})
	}
}
