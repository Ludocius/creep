package main

import (
	"fmt"
	"path"
	"strings"
)

// policyNames are the policy files AGENTS.md keeps out of the docs-only
// shortcut, lowercase. They match at any depth because agents also read a
// nested AGENTS.md or CLAUDE.md, and GitHub reads a PR template from the
// root, docs/ or .github/ in any case.
var policyNames = map[string]bool{
	"agents.md":                true,
	"claude.md":                true,
	"contributing.md":          true,
	"pull_request_template.md": true,
	"review-template.md":       true, // ADR 0041
}

// policyPaths are the pages split out of CONTRIBUTING.md, exact lowercase
// paths: they keep its protection (ADR 0052).
var policyPaths = map[string]bool{
	"docs/model-presets.md": true,
	"docs/releasing.md":     true,
}

// policyDir holds GitHub's multiple PR templates.
const policyDir = "pull_request_template"

// buildNames are code or build files that can sit under docs/, lowercase.
var buildNames = map[string]bool{
	"makefile":    true,
	"gnumakefile": true,
	"go.mod":      true,
	"go.sum":      true,
	"go.work":     true,
	"action.yml":  true,
	"action.yaml": true,
}

// settingsDirs hold workflows, rulesets, repository and agent settings.
var settingsDirs = []string{".github/", ".claude/"}

// settingsFiles sit under docs/ but are settings: make budget reads the
// dependency allowlist that backs invariant 6.
var settingsFiles = map[string]bool{"docs/adr/dependencies.txt": true}

// ruleNames carry governance and security policy, lowercase; they match at
// any depth because GitHub also reads SECURITY.md from docs/ and .github/
// (ADR 0018).
var ruleNames = map[string]bool{"governance.md": true, "security.md": true}

// adrDir holds the architecture decisions, through which the loop changes
// (ADR 0018).
const adrDir = "docs/adr/"

// docsOnlyReason says why a changed path is outside the docs-only shortcut,
// or returns "" when it fits: only *.md or docs/, and not code, workflows,
// settings, a Makefile, a policy file, GOVERNANCE.md, SECURITY.md or an ADR.
func docsOnlyReason(p string) string {
	lower := strings.ToLower(p)
	if isPolicyDoc(lower) {
		return "a policy file"
	}
	if settingsFiles[lower] {
		return "a setting make budget reads"
	}
	if ruleNames[path.Base(lower)] || strings.HasPrefix(lower, adrDir) {
		return "governance, security policy or an ADR"
	}
	for _, dir := range settingsDirs {
		if strings.HasPrefix(lower, dir) {
			return "workflows or settings"
		}
	}
	if buildNames[path.Base(lower)] || strings.HasSuffix(lower, ".mk") || strings.HasSuffix(lower, ".go") {
		return "code or a build file"
	}
	if strings.HasSuffix(lower, ".md") || strings.HasPrefix(p, "docs/") {
		return ""
	}
	return "neither *.md nor under docs/"
}

// isPolicyDoc reports whether the lowercase path is a policy document: the
// docs-only shortcut never covers one and a change to one needs an ADR.
func isPolicyDoc(lower string) bool {
	return policyNames[path.Base(lower)] || policyPaths[lower] || hasDir(lower, policyDir)
}

func hasDir(p, dir string) bool {
	parts := strings.Split(p, "/")
	for _, part := range parts[:len(parts)-1] {
		if part == dir {
			return true
		}
	}
	return false
}

// docsOnlyProblems reports each changed path the docs-only shortcut cannot
// cover. An empty list fails too: the shortcut needs files to vouch for.
func docsOnlyProblems(files []string) []string {
	if len(files) == 0 {
		return []string{"the Documentation-only box is ticked but no changed file was listed"}
	}
	var problems []string
	for _, f := range files {
		if reason := docsOnlyReason(f); reason != "" {
			problems = append(problems, fmt.Sprintf("the Documentation-only box is ticked but %q is %s; run the full loop", f, reason))
		}
	}
	return problems
}
