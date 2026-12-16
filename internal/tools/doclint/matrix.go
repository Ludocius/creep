package main

import (
	"bytes"
	"fmt"
	"io/fs"
	"path"
	"regexp"
	"strconv"
	"strings"
)

// The maintainability matrix (docs/architecture.md §6) is measured by hand,
// so two facts it rests on are checked here instead: a large product
// package has a row (#678), and a package the matrix decides to Simplify or
// Trim stays under the source-line cap its row states, so its growth is a
// visible change in the pull request that causes it (#674).
const (
	matrixFile   = "docs/architecture.md"
	matrixHead   = "## 6. Maintainability matrix"
	packageRoot  = "internal"
	toolsPrefix  = "tools/"
	largePackage = 1500 // source lines; a product package above it needs a row
)

var (
	capStated     = regexp.MustCompile(`cap is (\d+) source lines`)
	cappedVerdict = regexp.MustCompile(`^\*\*(Simplify|Trim)\b`)
)

// matrixRow is one §6 row that names a package: the first backticked word
// of its first cell, relative to internal/, and its last cell, the decision.
type matrixRow struct {
	name, decision string
}

func matrixCheck(fsys fs.FS, docs map[string]string) ([]string, error) {
	rows, problems, found := matrixRows(docs[matrixFile])
	if !found {
		return problems, nil
	}
	sizes, err := packageSourceLines(fsys)
	if err != nil {
		return nil, err
	}
	return append(problems, matrixProblems(rows, sizes)...), nil
}

// matrixRows returns the package rows of §6 and the problems that make a
// row unreadable; found is false when the section is missing, so a renamed
// heading fails rather than passes. Every table line must have the header's
// cell count: an escaped \| splits a cell in two, which would move the
// decision and hide a cap, so such a row fails instead of being read.
func matrixRows(doc string) (rows []matrixRow, problems []string, found bool) {
	lines, found := sectionLines(doc, matrixHead)
	if !found {
		return nil, []string{matrixFile + ": has no " + matrixHead + " section"}, false
	}
	header := 0
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, "|") {
			continue
		}
		cells := strings.Split(strings.Trim(trimmed, "|"), "|")
		if header == 0 {
			header = len(cells)
			continue
		}
		if len(cells) != header {
			problems = append(problems, fmt.Sprintf("%s: §6 table line%s has %d cells, the header has %d", matrixFile, rowName(line), len(cells), header))
			continue
		}
		first := strings.TrimSpace(cells[0])
		if !strings.HasPrefix(first, "`") {
			continue
		}
		name, _, ok := strings.Cut(first[1:], "`")
		if !ok || name == "" {
			continue
		}
		rows = append(rows, matrixRow{name: name, decision: strings.TrimSpace(cells[len(cells)-1])})
	}
	return rows, problems, true
}

// matrixProblems reports each product package over largePackage source
// lines without a row, and each Simplify or Trim row whose cap is missing,
// names no package, or is exceeded. Names from the doc are quoted with %q,
// so a control byte in a pull request's row cannot rewrite the CI log.
func matrixProblems(rows []matrixRow, sizes map[string]int64) []string {
	var problems []string
	named := map[string]bool{}
	for _, r := range rows {
		named[r.name] = true
		problems = append(problems, capProblems(r, sizes)...)
	}
	for _, name := range sortedKeys(sizes) {
		if named[name] || strings.HasPrefix(name, toolsPrefix) || sizes[name] <= largePackage {
			continue
		}
		problems = append(problems, fmt.Sprintf("%s: §6 has no row for `%s` (%d source lines, over %d)", matrixFile, name, sizes[name], largePackage))
	}
	return problems
}

func capProblems(r matrixRow, sizes map[string]int64) []string {
	verdict := cappedVerdict.FindStringSubmatch(r.decision)
	if verdict == nil {
		return nil
	}
	caps := capStated.FindAllStringSubmatch(r.decision, -1)
	switch {
	case len(caps) == 0:
		return []string{fmt.Sprintf("%s: §6 row %q decides %s but states no \"cap is N source lines\"", matrixFile, r.name, verdict[1])}
	case len(caps) > 1:
		// Two caps leave a reader to guess which one holds.
		return []string{fmt.Sprintf("%s: §6 row %q states %d caps, want one", matrixFile, r.name, len(caps))}
	}
	m := caps[0]
	limit, err := strconv.ParseInt(m[1], 10, 64)
	if err != nil {
		return []string{fmt.Sprintf("%s: §6 row %q states an unreadable cap %q", matrixFile, r.name, m[1])}
	}
	n, ok := sizes[r.name]
	if !ok {
		return []string{fmt.Sprintf("%s: §6 row %q caps a package that has no source under %s/", matrixFile, r.name, packageRoot)}
	}
	if n > limit {
		return []string{fmt.Sprintf("%s/%s is %d source lines, over its §6 cap of %d", packageRoot, r.name, n, limit)}
	}
	return nil
}

// packageSourceLines counts, per package under internal/, the newlines of
// its own non-test .go files, as §6 measures it: no subpackages, no
// testdata. A .go entry that is not a plain file fails the read, never
// counts as smaller.
func packageSourceLines(fsys fs.FS) (map[string]int64, error) {
	sizes := map[string]int64{}
	err := fs.WalkDir(fsys, packageRoot, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && (d.Name() == "testdata" || strings.HasPrefix(d.Name(), ".")) {
			return fs.SkipDir
		}
		if d.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
			return nil
		}
		data, err := readBoundedFile(fsys, p)
		if err != nil {
			return err
		}
		name := strings.TrimPrefix(path.Dir(p), packageRoot+"/")
		sizes[name] += int64(countLines(data))
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("count package lines: %w", err)
	}
	return sizes, nil
}

// countLines counts newlines, plus one for a last line without one.
func countLines(data []byte) int {
	n := bytes.Count(data, []byte("\n"))
	if len(data) > 0 && data[len(data)-1] != '\n' {
		n++
	}
	return n
}
