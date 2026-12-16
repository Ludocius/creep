package main

import (
	"bytes"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"

	"github.com/Ludocius/creep/internal/tools/repotree"
)

const (
	// maxFileLines is AGENTS.md's file cap.
	maxFileLines = 400
	// maxReadmeLines keeps README.md a front page: what creep does,
	// install, quick start and links.
	maxReadmeLines = 160
)

// cappedScripts are the CI files the file cap also holds for: shell
// scripts (#680) and workflows (v0.11 review A11).
var cappedScripts = []string{".github/scripts/*.sh", "action/*.sh", ".github/workflows/*.yml"}

// steps run in this order; each returns its problems.
var steps = []func(fs.FS) ([]string, error){goFileProblems, scriptProblems, readmeProblems}

func main() {
	os.Exit(run(os.DirFS("."), os.Stdout))
}

// run prints each problem and exits 1 on any, 2 when a check cannot run.
func run(fsys fs.FS, out io.Writer) int {
	var problems []string
	for _, step := range steps {
		p, err := step(fsys)
		if err != nil {
			fmt.Fprintln(out, "filecaps:", err)
			return 2
		}
		problems = append(problems, p...)
	}
	for _, p := range problems {
		fmt.Fprintln(out, "filecaps:", p)
	}
	if len(problems) > 0 {
		return 1
	}
	fmt.Fprintln(out, "filecaps: ok")
	return 0
}

// goFileProblems applies the file cap to every .go file, including files
// excluded by build constraints, so a foo_plan9.go cannot hide a long one.
func goFileProblems(fsys fs.FS) ([]string, error) {
	var problems []string
	err := fs.WalkDir(fsys, ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if repotree.SkipDir(fsys, name, d) {
			return fs.SkipDir
		}
		if d.IsDir() || path.Ext(name) != ".go" {
			return nil
		}
		p, err := fileProblems(fsys, name, maxFileLines)
		problems = append(problems, p...)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("walk .go files: %w", err)
	}
	return problems, nil
}

// scriptProblems applies the file cap to cappedScripts.
func scriptProblems(fsys fs.FS) ([]string, error) {
	var problems []string
	for _, pattern := range cappedScripts {
		names, err := fs.Glob(fsys, pattern)
		if err != nil {
			return nil, fmt.Errorf("glob %s: %w", pattern, err)
		}
		for _, name := range names {
			p, err := fileProblems(fsys, name, maxFileLines)
			if err != nil {
				return nil, err
			}
			problems = append(problems, p...)
		}
	}
	return problems, nil
}

// readmeProblems applies the README cap; a missing README is an error, not
// a pass.
func readmeProblems(fsys fs.FS) ([]string, error) {
	if _, err := fs.Lstat(fsys, "README.md"); err != nil {
		return nil, fmt.Errorf("read README.md: %w", err)
	}
	return fileProblems(fsys, "README.md", maxReadmeLines)
}

// fileProblems reports name over limit lines. A name that is not a regular
// file is a problem, never opened.
func fileProblems(fsys fs.FS, name string, limit int) ([]string, error) {
	if info, err := fs.Lstat(fsys, name); err != nil || !info.Mode().IsRegular() {
		return []string{name + " is not a regular file"}, nil
	}
	data, err := fs.ReadFile(fsys, name)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", name, err)
	}
	if n := countLines(data); n > limit {
		return []string{fmt.Sprintf("%s is %d lines, cap is %d", name, n, limit)}, nil
	}
	return nil, nil
}

// countLines counts lines as wc -l does, plus a last line with no newline.
func countLines(data []byte) int {
	n := bytes.Count(data, []byte("\n"))
	if len(data) > 0 && data[len(data)-1] != '\n' {
		n++
	}
	return n
}
