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
	rows, problem := matrixRows(docs[matrixFile])
	if problem != "" {
		return []string{problem}, nil
	}
	sizes, err := packageSourceLines(fsys)
	if err != nil {
		return nil, err
	}
	return matrixProblems(rows, sizes), nil
}

// matrixRows returns the package rows of §6, or the problem that stops the
// section from being read; a renamed heading fails rather than passes.
func matrixRows(doc string) ([]matrixRow, string) {
	lines, found := sectionLines(doc, matrixHead)
	if !found {
		return nil, matrixFile + ": has no " + matrixHead + " section"
	}
	var rows []matrixRow
	for _, line := range lines {
		cells := strings.Split(strings.Trim(strings.TrimSpace(line), "|"), "|")
		first := strings.TrimSpace(cells[0])
		if len(cells) < 2 || !strings.HasPrefix(first, "`") {
			continue
		}
		name, _, ok := strings.Cut(first[1:], "`")
		if !ok || name == "" {
			continue
		}
		rows = append(rows, matrixRow{name: name, decision: strings.TrimSpace(cells[len(cells)-1])})
	}
	return rows, ""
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
	m := capStated.FindStringSubmatch(r.decision)
	if m == nil {
		return []string{fmt.Sprintf("%s: §6 row %q decides %s but states no \"cap is N source lines\"", matrixFile, r.name, verdict[1])}
	}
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
