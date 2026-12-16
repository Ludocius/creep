package repotree

import (
	"io/fs"
	"path"
)

// SkipDir reports directories the tooling does not own: .git and testdata
// anywhere (the go command never builds testdata), the build outputs and
// vendor tree only at the root, so a package named internal/bin is still
// checked, and nested git checkouts of other Go modules. A root vendor/
// fails the budget's workspace check instead.
func SkipDir(fsys fs.FS, name string, d fs.DirEntry) bool {
	if !d.IsDir() || name == "." {
		return false
	}
	switch d.Name() {
	case ".git", "testdata":
		return true
	case "bin", "dist", "vendor":
		return path.Dir(name) == "."
	}
	return IsNestedCheckout(fsys, name)
}

// IsNestedCheckout reports a directory holding both a .git entry and its own
// go.mod, such as an agent worktree under .claude/worktrees. Both are
// needed: git refuses to track any path named .git, so such a directory
// never reaches a commit or CI, and go.mod makes it a separate module the go
// command does not build into this one. A .git alone would let a local file
// hide a product package, and a go.mod alone is committable and could hide
// an action.yml.
func IsNestedCheckout(fsys fs.FS, name string) bool {
	if _, err := fs.Stat(fsys, path.Join(name, ".git")); err != nil {
		return false
	}
	info, err := fs.Stat(fsys, path.Join(name, "go.mod"))
	return err == nil && !info.IsDir()
}
