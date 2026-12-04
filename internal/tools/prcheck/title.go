package main

import (
	"fmt"
	"regexp"
	"slices"
)

// conventionalTypes is the standard Conventional Commits set. CONTRIBUTING.md
// asks for the format but lists no types, so these follow the convention
// the history and Dependabot (build, ci) already use.
var conventionalTypes = []string{"build", "chore", "ci", "docs", "feat", "fix", "perf", "refactor", "revert", "style", "test"}

// titleFormat is type(scope)!: subject; a scope may list packages with
// commas, as in fix(report,cli), and the subject starts with a non-space.
var titleFormat = regexp.MustCompile(`^([a-z]+)(?:\([A-Za-z0-9._/,-]+\))?!?: \S.*$`)

// titleProblems checks the title a squash merge turns into the commit
// subject on main.
func titleProblems(title string) []string {
	m := titleFormat.FindStringSubmatch(title)
	if m == nil {
		return []string{fmt.Sprintf("title %q is not a Conventional Commits title: want type(scope)!: subject, as in %q", title, "feat(redact): detect JWTs")}
	}
	if !slices.Contains(conventionalTypes, m[1]) {
		return []string{fmt.Sprintf("title type %q is not one of %v", m[1], conventionalTypes)}
	}
	return nil
}
