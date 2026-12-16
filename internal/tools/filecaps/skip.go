package main

import (
	"io/fs"
	"path"
)

// skipDir reports directories the cap does not own, as the budget's import
// checks skip them: .git and testdata anywhere (the go command never builds
// testdata), the build outputs and vendor tree only at the root, so a
// package named internal/bin is still checked, and nested git checkouts of
// other Go modules.
func skipDir(fsys fs.FS, name string, d fs.DirEntry) bool {
	if !d.IsDir() || name == "." {
		return false
	}
	switch d.Name() {
	case ".git", "testdata":
		return true
	case "bin", "dist", "vendor":
		return path.Dir(name) == "."
	}
	return isNestedCheckout(fsys, name)
}

// isNestedCheckout reports a directory holding both a .git entry and its own
// go.mod, such as an agent worktree under .claude/worktrees: git refuses to
// track any path named .git, so such a directory never reaches a commit or
// CI. A .git alone would let a local file hide a long one.
func isNestedCheckout(fsys fs.FS, name string) bool {
	if _, err := fs.Stat(fsys, path.Join(name, ".git")); err != nil {
		return false
	}
	info, err := fs.Stat(fsys, path.Join(name, "go.mod"))
	return err == nil && !info.IsDir()
}
