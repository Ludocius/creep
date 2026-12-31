package main

import (
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"sort"
)

// check is one doc-consistency rule: it reads the loaded docs and, when it
// needs them, other repository files through fsys, and returns problems.
type check func(fsys fs.FS, docs map[string]string) ([]string, error)

// checks run in this order; a new doc-consistency rule is one more entry.
var checks = []check{
	func(fsys fs.FS, docs map[string]string) ([]string, error) { return linkProblems(fsys, docs), nil },
	citedTestCheck,
	func(fsys fs.FS, docs map[string]string) ([]string, error) {
		return adrIndexProblems(fsys, docs["docs/architecture.md"])
	},
	func(fsys fs.FS, docs map[string]string) ([]string, error) {
		return requiredCountProblems(fsys, docs["AGENTS.md"])
	},
	func(_ fs.FS, docs map[string]string) ([]string, error) {
		return currentStateProblems(docs["AGENTS.md"]), nil
	},
	func(_ fs.FS, docs map[string]string) ([]string, error) { return docLineProblems(docs), nil },
	securityPathCheck,
	matrixCheck,
	factCheck,
}

func main() {
	wiki := flag.String("wiki", "", "check the pages of this local wiki clone against the code, instead of the repository's docs")
	flag.Parse()
	os.Exit(run(".", *wiki, os.Stdout))
}

// run prints each problem and exits 1 on any, 2 when a check cannot run.
// With wiki it checks only that directory's pages.
func run(root, wiki string, out io.Writer) int {
	problems, err := collectFrom(root, wiki)
	if err != nil {
		fmt.Fprintln(out, "doclint:", err)
		return 2
	}
	for _, p := range problems {
		fmt.Fprintln(out, "doclint:", p)
	}
	if len(problems) > 0 {
		return 1
	}
	fmt.Fprintln(out, "doclint: ok")
	return 0
}

func collectFrom(root, wiki string) ([]string, error) {
	if wiki != "" {
		return collectWiki(os.DirFS(root), os.DirFS(wiki))
	}
	return collect(root)
}

func collect(root string) ([]string, error) {
	fsys := os.DirFS(root)
	docs, err := loadDocs(fsys)
	if err != nil {
		return nil, err
	}
	var problems []string
	for _, c := range checks {
		p, err := c(fsys, docs)
		if err != nil {
			return nil, err
		}
		problems = append(problems, p...)
	}
	return problems, nil
}

func citedTestCheck(fsys fs.FS, docs map[string]string) ([]string, error) {
	tests, err := testFuncNames(fsys)
	if err != nil {
		return nil, err
	}
	return citedTestProblems(docs, tests), nil
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
