package vendortree

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sneakercreepers/creep/internal/gitindex/gitindextest"
)

// TestVendorProofsIgnoreFileBounds (v0.6 release pentest): an ignore file
// that exists but creep cannot read whole without following a link (over
// MaxIgnoreBytes, a link, a directory) proves nothing and names why: read
// as empty, src/.gitignore would drop git's negation of app.js and prove
// vendor git does not ignore. A missing file, one at the cap and one
// behind a UTF-8 byte order mark, which git skips, are read as git reads
// them: app.js is taken back, b.js stays proven.
func TestVendorProofsIgnoreFileBounds(t *testing.T) {
	tests := []struct {
		name  string
		setup func(t *testing.T, repo string)
		cap   string
	}{
		{"no nested file", func(*testing.T, string) {}, ""},
		{"nested file", nested("!app.js\n"), ""},
		{"nested file at the cap", nested(padIgnore("!app.js\n", MaxIgnoreBytes)), ""},
		{"nested file behind a byte order mark", nested("\xef\xbb\xbf!app.js\n"), ""},
		{"nested file past the cap", nested(padIgnore("!app.js\n", MaxIgnoreBytes+1)), CapIgnoreUnreadable},
		{"nested directory", func(t *testing.T, repo string) { mkdirTree(t, repo, "src/.gitignore") }, CapIgnoreUnreadable},
		{"nested link", func(t *testing.T, repo string) {
			writeTreeFile(t, repo, "patterns.txt", "!app.js\n")
			linkOrSkip(t, filepath.Join("..", "patterns.txt"), filepath.Join(repo, "src", ".gitignore"))
		}, CapIgnoreUnreadable},
		{"exclude past the cap", func(t *testing.T, repo string) {
			writeTreeFile(t, repo, ExcludePath, padIgnore("", MaxIgnoreBytes+1))
		}, CapIgnoreUnreadable},
		{"exclude link", func(t *testing.T, repo string) {
			writeTreeFile(t, repo, "patterns.txt", "x\n")
			mkdirTree(t, repo, ".git/info")
			linkOrSkip(t, filepath.Join("..", "..", "patterns.txt"), filepath.Join(repo, ".git", "info", "exclude"))
		}, CapIgnoreUnreadable},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := negationRepo(t)
			tt.setup(t, repo)
			proofs := openProofs(t, repo)
			app, b := proofs.Proven("src/app.js"), proofs.Proven("src/b.js")
			if proofs.CapExceeded() != tt.cap {
				t.Errorf("CapExceeded = %q, want %q", proofs.CapExceeded(), tt.cap)
			}
			taken := tt.name != "no nested file" && tt.cap == ""
			if app != (tt.cap == "" && !taken) || b != (tt.cap == "") {
				t.Errorf("proven app.js %v, b.js %v", app, b)
			}
		})
	}
}

// negationRepo ignores every .js file from the root; git tracks only
// app.py and the root .gitignore.
func negationRepo(t *testing.T) string {
	t.Helper()
	repo := t.TempDir()
	writeTreeFile(t, repo, ".gitignore", "*.js\n")
	writeTreeFile(t, repo, "src/app.js", "x\n")
	writeTreeFile(t, repo, "src/b.js", "x\n")
	writeTreeFile(t, repo, "app.py", "x\n")
	writeTreeFile(t, repo, IndexPath, string(gitindextest.Build(gitindextest.Spec{Version: 2, Paths: []string{".gitignore", "app.py"}})))
	return repo
}

func nested(content string) func(t *testing.T, repo string) {
	return func(t *testing.T, repo string) { writeTreeFile(t, repo, "src/.gitignore", content) }
}

// padIgnore pads patterns with one comment line to n bytes.
func padIgnore(patterns string, n int) string {
	return patterns + "#" + strings.Repeat("x", n-len(patterns)-2) + "\n"
}

// linkOrSkip makes a symbolic link, skipping where the platform or
// account cannot (Windows without Developer Mode).
func linkOrSkip(t *testing.T, target, link string) {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}
}
