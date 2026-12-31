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
	os.Exit(start(".", os.Args[1:], os.Stdout))
}

// start reads the arguments. Anything it does not know exits 2: a wiki
// named the wrong way must not pass because the repository's docs do.
func start(root string, args []string, out io.Writer) int {
	flags := flag.NewFlagSet("doclint", flag.ContinueOnError)
	flags.SetOutput(out)
	wiki := flags.String("wiki", "", "check the pages of this local wiki clone against the code, instead of the repository's docs")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	wikiSet := false
	flags.Visit(func(*flag.Flag) { wikiSet = true })
	if flags.NArg() > 0 || (wikiSet && *wiki == "") {
		fmt.Fprintln(out, "doclint: usage: doclint [-wiki <directory of a wiki clone>]")
		return 2
	}
	return run(root, *wiki, out)
}

// run prints each problem and exits 1 on any, 2 when a check cannot run.
// With wiki it checks only that directory's pages.
func run(root, wiki string, out io.Writer) int {
	problems, checked, err := collectFrom(root, wiki)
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
	fmt.Fprintf(out, "doclint: ok (%s)\n", checked)
	return 0
}

// collectFrom returns the problems and what it checked.
func collectFrom(root, wiki string) (problems []string, checked string, err error) {
	if wiki == "" {
		problems, err = collect(root)
		return problems, "repository docs", err
	}
	problems, pages, err := collectWiki(os.DirFS(root), os.DirFS(wiki))
	return problems, fmt.Sprintf("wiki, %d pages", pages), err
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
