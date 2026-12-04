package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"strings"
)

// CODEOWNERS is the one list of security-sensitive paths (#434). The threat
// model names the packages that sit on a trust boundary in a fenced block, so
// a new boundary package cannot land without an owner entry, and an owner
// entry for a moved or deleted path cannot linger and hide the gap.
const (
	threatModelPath    = "docs/threat-model.md"
	codeownersPath     = ".github/CODEOWNERS"
	trustBoundaryFence = "```trust-boundary-packages"
)

type ownerEntry struct {
	line    int
	pattern string
}

func securityPathProblems(cfg config) ([]string, error) {
	fsys := os.DirFS(cfg.root)
	model, err := fs.ReadFile(fsys, threatModelPath)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", threatModelPath, err)
	}
	owners, err := fs.ReadFile(fsys, codeownersPath)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", codeownersPath, err)
	}
	return checkSecurityPaths(fsys, model, owners), nil
}

func checkSecurityPaths(fsys fs.FS, model, owners []byte) []string {
	packages, err := trustBoundaryPackages(model)
	if err != nil {
		return []string{fmt.Sprintf("%s: %v", threatModelPath, err)}
	}
	entries := ownerEntries(owners)
	problems := uncoveredPackages(fsys, packages, entries)
	return append(problems, unmatchedEntries(fsys, entries)...)
}

// trustBoundaryPackages reads the first field of each line in the fenced block.
func trustBoundaryPackages(data []byte) ([]string, error) {
	var packages []string
	inside, closed := false, false
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		switch {
		case !inside && line == trustBoundaryFence:
			inside = true
		case inside && line == "```":
			inside, closed = false, true
		case inside && line != "":
			packages = append(packages, strings.Fields(line)[0])
		}
		if closed {
			break
		}
	}
	if !closed || len(packages) == 0 {
		return nil, errors.New("no closed, non-empty " + trustBoundaryFence + " block")
	}
	return packages, nil
}

func ownerEntries(data []byte) []ownerEntry {
	var entries []ownerEntry
	for i, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 0 || strings.HasPrefix(fields[0], "#") {
			continue
		}
		entries = append(entries, ownerEntry{line: i + 1, pattern: fields[0]})
	}
	return entries
}

func uncoveredPackages(fsys fs.FS, packages []string, entries []ownerEntry) []string {
	var problems []string
	for _, pkg := range packages {
		if !fs.ValidPath(pkg) || !isDir(fsys, pkg) {
			problems = append(problems, fmt.Sprintf("%s: trust-boundary package %q is not a directory of this repository", threatModelPath, pkg))
			continue
		}
		if !ownedBy(pkg, entries) {
			problems = append(problems, fmt.Sprintf("%s: trust-boundary package %s has no entry", codeownersPath, pkg))
		}
	}
	return problems
}

// ownedBy accepts only an anchored entry for the package or a parent: the
// default `*` owner and unanchored names do not mark a path security-sensitive.
func ownedBy(pkg string, entries []ownerEntry) bool {
	for _, e := range entries {
		if !strings.HasPrefix(e.pattern, "/") || strings.ContainsAny(e.pattern, "*?[") {
			continue
		}
		dir := strings.Trim(e.pattern, "/")
		if pkg == dir || strings.HasPrefix(pkg, dir+"/") {
			return true
		}
	}
	return false
}

func unmatchedEntries(fsys fs.FS, entries []ownerEntry) []string {
	var problems []string
	for _, e := range entries {
		if e.pattern == "*" || patternMatches(fsys, e.pattern) {
			continue
		}
		problems = append(problems, fmt.Sprintf("%s:%d: %s matches no path", codeownersPath, e.line, e.pattern))
	}
	return problems
}

// patternMatches follows gitignore anchoring: a leading or inner slash anchors
// the pattern at the root, otherwise it matches a name at any depth. `**` is
// not supported, so an entry using it reads as matching nothing.
func patternMatches(fsys fs.FS, pattern string) bool {
	dirOnly := strings.HasSuffix(pattern, "/")
	pattern = strings.TrimSuffix(pattern, "/")
	if strings.Contains(pattern, "**") || pattern == "" {
		return false
	}
	if strings.Contains(pattern, "/") {
		return anchoredMatch(fsys, strings.TrimPrefix(pattern, "/"), dirOnly)
	}
	return nameMatch(fsys, pattern, dirOnly)
}

func anchoredMatch(fsys fs.FS, pattern string, dirOnly bool) bool {
	matches, err := fs.Glob(fsys, pattern)
	if err != nil {
		return false
	}
	for _, m := range matches {
		if !dirOnly || isDir(fsys, m) {
			return true
		}
	}
	return false
}

func nameMatch(fsys fs.FS, pattern string, dirOnly bool) bool {
	found := false
	_ = fs.WalkDir(fsys, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || p == "." {
			return nil
		}
		if d.IsDir() && d.Name() == ".git" {
			return fs.SkipDir
		}
		ok, _ := path.Match(pattern, d.Name())
		if ok && (!dirOnly || d.IsDir()) {
			found = true
			return fs.SkipAll
		}
		return nil
	})
	return found
}

func isDir(fsys fs.FS, name string) bool {
	info, err := fs.Stat(fsys, name)
	return err == nil && info.IsDir()
}
