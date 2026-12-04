package main

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/Ludocius/creep/internal/tools/codeowners"
)

// securityLabel marks what the release pentest covers first; only
// maintainers apply it, so a pull request cannot satisfy the check alone.
const securityLabel = "security-sensitive"

// maxListedPaths keeps the message short on a large pull request.
const maxListedPaths = 5

// labelProblems fails a pull request that changes a path in the
// Security-sensitive section of CODEOWNERS without the label (#445). The
// section is read from the base as well as the head, so a pull request
// cannot drop an entry and change that path unlabeled in one go. A base
// without the section (before #434) contributes nothing.
func labelProblems(in inputs, pr pullRequest, files []string) ([]string, error) {
	if pr.hasLabel(securityLabel) {
		return nil, nil
	}
	base, err := readBounded(in.baseCodeowners)
	if err != nil {
		return nil, fmt.Errorf("read base CODEOWNERS: %w", err)
	}
	entries, _ := codeowners.Section(base)
	head, problem := headSection(in.root)
	listed := sensitiveFiles(files, append(entries, head...))
	var problems []string
	if problem != "" {
		problems = append(problems, problem)
	}
	if len(listed) > 0 {
		problems = append(problems, fmt.Sprintf("changes security-sensitive paths (%s) without the %q label: a maintainer adds it (.github/CODEOWNERS, #445)", strings.Join(listed, ", "), securityLabel))
	}
	return problems, nil
}

// headSection reads the pull request's own section; a head that breaks it
// is a problem, not a pass.
func headSection(root string) ([]codeowners.Entry, string) {
	data, err := readBounded(filepath.Join(root, filepath.FromSlash(codeowners.Path)))
	if err != nil {
		return nil, fmt.Sprintf("read %s: %v", codeowners.Path, err)
	}
	entries, err := codeowners.Section(data)
	if err != nil {
		return nil, err.Error()
	}
	return entries, ""
}

// sensitiveFiles returns the first changed paths a section entry covers,
// quoted so an odd file name prints as data.
func sensitiveFiles(files []string, entries []codeowners.Entry) []string {
	var listed []string
	for _, f := range files {
		if coveredByAny(f, entries) {
			listed = append(listed, fmt.Sprintf("%q", f))
		}
	}
	if len(listed) > maxListedPaths {
		listed = append(listed[:maxListedPaths], "…")
	}
	return listed
}

func coveredByAny(file string, entries []codeowners.Entry) bool {
	for _, e := range entries {
		if e.Covers(file) {
			return true
		}
	}
	return false
}

func (pr pullRequest) hasLabel(name string) bool {
	for _, l := range pr.labels {
		if l == name {
			return true
		}
	}
	return false
}
