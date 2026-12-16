package repotree

import (
	"io/fs"
	"testing"
	"testing/fstest"
)

const gitdirPointer = "gitdir: /elsewhere/.git/worktrees/agent\n"

// Agent worktrees and nested clones (a .git and their own go.mod) are
// skipped, so local checkouts never fail the tooling; a planted .git, a
// go.mod that is a directory or a committable nested go.mod hides nothing;
// testdata is skipped anywhere, bin, dist and vendor only at the root.
func TestSkipDir(t *testing.T) {
	fsys := fstest.MapFS{
		".claude/worktrees/agent/.git":   {Data: []byte(gitdirPointer)},
		".claude/worktrees/agent/go.mod": {Data: []byte("module example.com/m\n")},
		"clone/.git/HEAD":                {Data: []byte("ref: refs/heads/main\n")},
		"clone/go.mod":                   {Data: []byte("module example.com/other\n")},
		"internal/planted/.git":          {Data: []byte(gitdirPointer)},
		"internal/planted/p.go":          {Data: []byte("package planted\n")},
		"internal/gomoddir/.git":         {Data: []byte(gitdirPointer)},
		"internal/gomoddir/go.mod/x":     {Data: []byte("not a go.mod file\n")},
		"sub/go.mod":                     {Data: []byte("module example.com/sub\n")},
		"internal/bin/b.go":              {Data: []byte("package bin\n")},
		"bin/out":                        {},
		"internal/a/testdata/x.go":       {},
		"internal/a/a.go":                {Data: []byte("package a\n")},
	}
	tests := []struct {
		name string
		dir  string
		want bool
	}{
		{"root is always walked", ".", false},
		{"agent worktree: .git file and go.mod", ".claude/worktrees/agent", true},
		{"nested clone: .git dir and go.mod", "clone", true},
		{"planted .git without go.mod stays checked", "internal/planted", false},
		{"go.mod that is a directory is no module", "internal/gomoddir", false},
		{"committable nested go.mod stays checked", "sub", false},
		{"the .claude dir itself stays checked", ".claude", false},
		{"ordinary package", "internal/a", false},
		{"testdata anywhere", "internal/a/testdata", true},
		{"root bin", "bin", true},
		{"nested bin is a package", "internal/bin", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			info, err := fs.Stat(fsys, tt.dir)
			if err != nil {
				t.Fatal(err)
			}
			if got := SkipDir(fsys, tt.dir, fs.FileInfoToDirEntry(info)); got != tt.want {
				t.Errorf("SkipDir(%q) = %v, want %v", tt.dir, got, tt.want)
			}
		})
	}
}
