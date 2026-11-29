package cli

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/sneakercreepers/creep/internal/gitindex/gitindextest"
	"github.com/sneakercreepers/creep/internal/report"
	"github.com/sneakercreepers/creep/internal/vendortree"
)

// TestWalkUnreadableIgnoreFileReadsEverything (v0.6 release pentest): a
// nested .gitignore that exists but cannot be read whole without
// following a link (over vendortree.MaxIgnoreBytes, a symbolic link,
// which git 2.32 and later refuses to read, a directory link, a junction
// on Windows, or a directory) proves nothing: read as empty or through
// the link, it could drop git's negation of src/app.js or ignore more
// than git does. Every file is read and the report names why.
func TestWalkUnreadableIgnoreFileReadsEverything(t *testing.T) {
	tests := []struct {
		name  string
		setup func(t *testing.T, repo string)
	}{
		{"oversized", func(t *testing.T, repo string) {
			writeTreeFile(t, repo, "src/.gitignore", "!app.js\n#"+strings.Repeat("x", vendortree.MaxIgnoreBytes))
		}},
		{"symbolic link", func(t *testing.T, repo string) {
			writeTreeFile(t, repo, "patterns.txt", "*.zig\n")
			symlinkOrSkip(t, filepath.Join("..", "patterns.txt"), filepath.Join(repo, "src", ".gitignore"))
		}},
		{"directory link", func(t *testing.T, repo string) {
			linkDir(t, filepath.Join(repo, "docs"), filepath.Join(repo, "src", ".gitignore"))
		}},
		{"directory", func(t *testing.T, repo string) { writeTreeFile(t, repo, "src/.gitignore/x", "y\n") }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := t.TempDir()
			writeTreeFile(t, repo, ".gitignore", "*.js\n")
			writeTreeFile(t, repo, "main.zig", "pub fn main() void {}\n")
			writeTreeFile(t, repo, "src/app.js", "let a = 1;\n")
			writeTreeFile(t, repo, "src/b.js", "let b = 1;\n")
			writeTreeFile(t, repo, "docs/readme.txt", "hello\n")
			writeTreeFile(t, repo, gitIndexPath, string(gitindextest.Build(gitindextest.Spec{Version: 2, Paths: []string{".gitignore", "main.zig", "docs/readme.txt"}})))
			tt.setup(t, repo)
			got := walkTree(t, repo)
			if hasVendor(got.gaps) || !slices.Contains(got.paths, "src/app.js") || !slices.Contains(got.paths, "src/b.js") {
				t.Errorf("paths %v gaps %+v: want every file read", got.paths, got.gaps)
			}
			if got.vendorCap != string(report.VendorCapUnreadable) {
				t.Errorf("vendorCap = %q, want %q", got.vendorCap, report.VendorCapUnreadable)
			}
		})
	}
}

// TestReadInRootNoFollow: an ignore file is read only as a regular file
// named directly, never through a final link; a missing one keeps
// fs.ErrNotExist, so it is told apart from one creep cannot read.
func TestReadInRootNoFollow(t *testing.T) {
	repo := t.TempDir()
	writeTreeFile(t, repo, "plain", "a\n")
	writeTreeFile(t, repo, "big", "abc\n")
	root, err := os.OpenRoot(repo)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if data, err := readInRootNoFollow(root, "plain", 8); err != nil || string(data) != "a\n" {
		t.Errorf("plain = %q, %v", data, err)
	}
	if _, err := readInRootNoFollow(root, "missing", 8); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("missing = %v, want fs.ErrNotExist", err)
	}
	if _, err := readInRootNoFollow(root, "big", 3); !errors.Is(err, errFileTooLarge) {
		t.Errorf("big = %v, want errFileTooLarge", err)
	}
	symlinkOrSkip(t, "plain", filepath.Join(repo, "link"))
	if _, err := readInRootNoFollow(root, "link", 8); !errors.Is(err, errNotRegular) {
		t.Errorf("link = %v, want errNotRegular", err)
	}
}

// TestIgnoreFileSwapRefused (v0.6 release pentest tester review): a
// .gitignore swapped for another file between the Lstat and the open is
// refused, not read, so the swap cannot drop git's negation of
// src/app.js; the walk proves nothing and names why. Renaming a regular
// file over it needs no symlink privilege, so this runs everywhere.
func TestIgnoreFileSwapRefused(t *testing.T) {
	repo := t.TempDir()
	writeTreeFile(t, repo, ".gitignore", "*.js\n")
	writeTreeFile(t, repo, "main.zig", "pub fn main() void {}\n")
	writeTreeFile(t, repo, "src/app.js", "let a = 1;\n")
	writeTreeFile(t, repo, "src/.gitignore", "!app.js\n")
	writeTreeFile(t, repo, "swap.txt", "\n")
	writeTreeFile(t, repo, gitIndexPath, string(gitindextest.Build(gitindextest.Spec{Version: 2, Paths: []string{".gitignore", "main.zig"}})))
	open := openNoFollowed
	t.Cleanup(func() { openNoFollowed = open })
	openNoFollowed = func(root *os.Root, name string) (*os.File, os.FileInfo, error) {
		if name == "src/.gitignore" {
			if err := os.Rename(filepath.Join(repo, "swap.txt"), filepath.Join(repo, "src", ".gitignore")); err != nil {
				t.Fatal(err)
			}
		}
		return open(root, name)
	}
	got := walkTree(t, repo)
	if hasVendor(got.gaps) || !slices.Contains(got.paths, "src/app.js") {
		t.Errorf("paths %v gaps %+v: the swapped file must not prove vendor", got.paths, got.gaps)
	}
	if got.vendorCap != string(report.VendorCapUnreadable) {
		t.Errorf("vendorCap = %q, want %q", got.vendorCap, report.VendorCapUnreadable)
	}
}
