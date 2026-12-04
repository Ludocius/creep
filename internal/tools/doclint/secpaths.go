package main

import (
	"errors"
	"fmt"
	"io/fs"
	"path"
	"strings"

	"github.com/Ludocius/creep/internal/tools/codeowners"
)

// The Security-sensitive section of CODEOWNERS is the one list of
// security-sensitive paths (#434). The threat model names the packages that
// sit on a trust boundary in a fenced block, so a new boundary package cannot
// land without its own section entry, and an entry for a moved or deleted
// path cannot linger and hide the gap.
const (
	threatModelPath    = "docs/threat-model.md"
	trustBoundaryFence = "```trust-boundary-packages"
)

func securityPathCheck(fsys fs.FS, docs map[string]string) ([]string, error) {
	owners, err := readBoundedFile(fsys, codeowners.Path)
	if err != nil {
		return nil, err
	}
	return securityPathProblems(fsys, docs[threatModelPath], owners), nil
}

func securityPathProblems(fsys fs.FS, model string, owners []byte) []string {
	problems := unmatchedEntries(fsys, codeowners.Entries(owners))
	section, err := codeowners.Section(owners)
	if err != nil {
		return append(problems, err.Error())
	}
	packages, err := trustBoundaryPackages(model)
	if err != nil {
		return append(problems, fmt.Sprintf("%s: %v", threatModelPath, err))
	}
	return append(problems, unlistedPackages(fsys, packages, section)...)
}

// trustBoundaryPackages reads the first field of each line in the fenced block.
func trustBoundaryPackages(model string) ([]string, error) {
	var packages []string
	inside, closed := false, false
	for _, line := range strings.Split(model, "\n") {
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

// unlistedPackages wants each package's exact entry in the section: a parent
// such as /internal/tools/ or an entry outside the section does not count.
func unlistedPackages(fsys fs.FS, packages []string, section []codeowners.Entry) []string {
	var problems []string
	for _, pkg := range packages {
		if !fs.ValidPath(pkg) || !isDir(fsys, pkg) {
			problems = append(problems, fmt.Sprintf("%s: trust-boundary package %q is not a directory of this repository", threatModelPath, pkg))
			continue
		}
		if !listed(pkg, section) {
			problems = append(problems, fmt.Sprintf("%s: trust-boundary package %s has no /%s/ entry in the Security-sensitive section", codeowners.Path, pkg, pkg))
		}
	}
	return problems
}

func listed(pkg string, section []codeowners.Entry) bool {
	for _, e := range section {
		if e.Package(pkg) {
			return true
		}
	}
	return false
}

func unmatchedEntries(fsys fs.FS, entries []codeowners.Entry) []string {
	var problems []string
	for _, e := range entries {
		if e.Pattern == "*" || patternMatches(fsys, e.Pattern) {
			continue
		}
		problems = append(problems, fmt.Sprintf("%s:%d: %q matches no path", codeowners.Path, e.Line, e.Pattern))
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
		if d.IsDir() && hiddenCopy(d.Name()) {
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

// hiddenCopy skips .git and hidden trees such as .claude worktrees, whose
// stale copies must not satisfy an entry; .github is the one hidden tree
// CODEOWNERS names.
func hiddenCopy(name string) bool {
	return strings.HasPrefix(name, ".") && name != ".github"
}

func isDir(fsys fs.FS, name string) bool {
	info, err := fs.Stat(fsys, name)
	return err == nil && info.IsDir()
}
