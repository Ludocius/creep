package main

import (
	"errors"
	"fmt"
	"io/fs"
	"path"
	"slices"
	"strings"
)

// layoutRow is one row of the Repository layout table.
type layoutRow struct {
	path    string // slash-separated; only internal/*/<dir> may hold a wildcard
	purpose string
}

// globChars are the fs.Glob metacharacters, plus the backslash, which
// os.DirFS refuses on Windows anyway.
const globChars = `*?[\`

// parseLayout reads "<path> <purpose>" lines; blank lines and lines starting
// with # are skipped. Every bad row is reported at once.
func parseLayout(text string) ([]layoutRow, error) {
	var rows []layoutRow
	var errs []error
	seen := map[string]bool{}
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		p := strings.Fields(line)[0]
		purpose := strings.TrimSpace(line[len(p):])
		switch {
		case purpose == "":
			errs = append(errs, fmt.Errorf("layout row %s has no purpose", p))
		case seen[p]:
			errs = append(errs, fmt.Errorf("layout row %s is duplicated", p))
		default:
			rows = append(rows, layoutRow{path: p, purpose: purpose})
		}
		seen[p] = true
	}
	return rows, errors.Join(errs...)
}

// checkLayout fails when a row names no directory or a tracked top-level
// directory has no row, so the table can neither go stale nor skip one.
func checkLayout(fsys fs.FS, rows []layoutRow, tracked []string) error {
	var errs []error
	listed := map[string]bool{}
	for _, r := range rows {
		listed[r.path] = true
		if err := checkLayoutPath(fsys, r.path); err != nil {
			errs = append(errs, err)
		}
	}
	for _, dir := range tracked {
		if !listed[dir] {
			errs = append(errs, fmt.Errorf("tracked directory %s has no layout row", dir))
		}
	}
	return errors.Join(errs...)
}

// checkLayoutPath allows a wildcard only as the package segment of
// internal/*/<dir>, where every package may keep the same kind of folder.
func checkLayoutPath(fsys fs.FS, p string) error {
	if !fs.ValidPath(p) || p == "." {
		return fmt.Errorf("layout row %q: want a slash-separated path inside the repository", p)
	}
	if !strings.ContainsAny(p, globChars) {
		return isDir(fsys, p, p)
	}
	rest, ok := strings.CutPrefix(p, "internal/*/")
	if !ok || rest == "" || strings.ContainsAny(rest, globChars) {
		return fmt.Errorf("layout row %s: only internal/*/<dir> may use a wildcard", p)
	}
	matches, err := fs.Glob(fsys, p)
	if err != nil {
		return fmt.Errorf("layout row %s: %w", p, err)
	}
	if len(matches) == 0 {
		return fmt.Errorf("layout row %s matches no directory", p)
	}
	for _, m := range matches {
		if err := isDir(fsys, p, m); err != nil {
			return err
		}
	}
	return nil
}

func isDir(fsys fs.FS, row, name string) error {
	info, err := fs.Stat(fsys, name)
	if err != nil {
		return fmt.Errorf("layout row %s names no directory: %w", row, err)
	}
	if !info.IsDir() {
		return fmt.Errorf("layout row %s: %s is not a directory", row, name)
	}
	return nil
}

// topDirs returns the first segment, sorted and unique, of every path in
// NUL-separated `git ls-files -z` output that lies inside a directory.
func topDirs(lsFiles []byte) []string {
	var dirs []string
	for _, name := range strings.Split(string(lsFiles), "\x00") {
		if dir, _, ok := strings.Cut(name, "/"); ok {
			dirs = append(dirs, dir)
		}
	}
	slices.Sort(dirs)
	return slices.Compact(dirs)
}

const layoutHeader = `
## Repository layout

Every git-tracked top-level directory and the folders people and agents look for, from ` + "`internal/tools/pkgmap/layout.txt`" + `. ` + "`make check`" + ` fails when a tracked top-level directory has no row, a row names no directory, or two rows name the same path.

| Path | Purpose |
|---|---|
`

// renderLayout sorts by path, so a folder follows its parent.
func renderLayout(b *strings.Builder, rows []layoutRow) {
	sorted := slices.Clone(rows)
	slices.SortFunc(sorted, func(a, b layoutRow) int { return strings.Compare(a.path, b.path) })
	b.WriteString(layoutHeader)
	for _, r := range sorted {
		name := "`" + r.path + "`"
		if !strings.ContainsAny(r.path, globChars) {
			name = "[" + name + "](" + path.Join("..", r.path) + ")"
		}
		fmt.Fprintf(b, "| %s | %s |\n", name, cell(r.purpose))
	}
}
