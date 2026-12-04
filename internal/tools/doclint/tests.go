package main

import (
	"fmt"
	"io/fs"
	"regexp"
	"strings"
)

var (
	testFuncDecl = regexp.MustCompile(`(?m)^func ((?:Test|Fuzz|Benchmark)\w*)\(`)
	citedTest    = regexp.MustCompile(`(?:^|[^A-Za-z0-9_])((?:Test|Fuzz|Benchmark)[A-Z0-9_]\w*)`)
	superseded   = regexp.MustCompile(`(?m)^- \*\*Status:\*\* Superseded`)
)

// testFuncNames collects every Test, Fuzz and Benchmark func declared in a
// _test.go file, skipping hidden directories such as .git and worktrees.
func testFuncNames(fsys fs.FS) (map[string]bool, error) {
	names := map[string]bool{}
	err := fs.WalkDir(fsys, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && p != "." && strings.HasPrefix(d.Name(), ".") {
			return fs.SkipDir
		}
		if !d.Type().IsRegular() || !strings.HasSuffix(p, "_test.go") {
			return nil
		}
		data, err := readBoundedFile(fsys, p)
		if err != nil {
			return err
		}
		for _, m := range testFuncDecl.FindAllSubmatch(data, -1) {
			names[string(m[1])] = true
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("collect test funcs: %w", err)
	}
	return names, nil
}

// citedTestProblems reports each backticked Test, Fuzz or Benchmark name
// that no _test.go declares; a name may carry a path or a /subtest. A
// superseded ADR is a record of removed code, so its citations are skipped.
func citedTestProblems(docs map[string]string, tests map[string]bool) []string {
	var problems []string
	for _, name := range sortedKeys(docs) {
		if superseded.MatchString(docs[name]) {
			continue
		}
		reported := map[string]bool{}
		for _, span := range codeSpan.FindAllString(fencedBlock.ReplaceAllString(docs[name], ""), -1) {
			for _, m := range citedTest.FindAllStringSubmatch(span, -1) {
				if tests[m[1]] || reported[m[1]] {
					continue
				}
				reported[m[1]] = true
				problems = append(problems, fmt.Sprintf("%s: cites %s, which no _test.go declares", name, m[1]))
			}
		}
	}
	return problems
}
