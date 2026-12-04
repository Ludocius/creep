package main

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// AGENTS.md Current state is read by every agent on every run, so it keeps
// only what an agent needs now; release history lives on the wiki Roadmap
// page. Without a cap it grew to 20 KB that repeated the ADRs (#436).
const (
	stateHeading     = "## Current state"
	maxStateLines    = 10
	maxStateLineRune = 400
)

func currentStateProblems(agents string) []string {
	lines, ok := sectionLines(agents, stateHeading)
	if !ok {
		return []string{"AGENTS.md: has no " + stateHeading + " section"}
	}
	// Every non-blank line counts as a bullet, so a wrapped continuation
	// line or a stray paragraph cannot slip past the cap.
	var problems []string
	if len(lines) > maxStateLines {
		problems = append(problems, fmt.Sprintf("AGENTS.md: Current state is %d lines, cap is %d", len(lines), maxStateLines))
	}
	return append(problems, longLines("AGENTS.md: Current state", lines, maxStateLineRune)...)
}

// sectionLines returns the non-blank lines between heading and the next
// level-2 heading; deeper headings stay inside the section.
func sectionLines(doc, heading string) ([]string, bool) {
	var lines []string
	found := false
	for _, line := range strings.Split(strings.ReplaceAll(doc, "\r\n", "\n"), "\n") {
		if found && strings.HasPrefix(line, "## ") {
			break
		}
		if strings.TrimSpace(line) == heading {
			found = true
			continue
		}
		if found && strings.TrimSpace(line) != "" {
			lines = append(lines, line)
		}
	}
	return lines, found
}

// longLines counts runes, not bytes, so a line of non-ASCII text is held to
// the same visible length.
func longLines(what string, lines []string, limit int) []string {
	var problems []string
	for i, line := range lines {
		if n := utf8.RuneCountInString(line); n > limit {
			problems = append(problems, fmt.Sprintf("%s line %d is %d characters, cap is %d", what, i+1, n, limit))
		}
	}
	return problems
}
