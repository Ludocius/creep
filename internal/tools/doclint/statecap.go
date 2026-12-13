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
	maxRowNameRune   = 40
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

// allLines returns every line of doc, blank ones included, so a line's
// index plus one is its line number in the file.
func allLines(doc string) []string {
	return strings.Split(strings.ReplaceAll(doc, "\r\n", "\n"), "\n")
}

// longLines counts runes, not bytes, so a line of non-ASCII text is held to
// the same visible length. A table row is named by its first cell, so the
// message points at the row ID a reviewer searches for.
func longLines(what string, lines []string, limit int) []string {
	var problems []string
	for i, line := range lines {
		n := utf8.RuneCountInString(line)
		if n <= limit {
			continue
		}
		problems = append(problems, fmt.Sprintf("%s line %d%s is %d characters, cap is %d", what, i+1, rowName(line), n, limit))
	}
	return problems
}

// rowName returns ` (row "<first cell>")` for a Markdown table row, or ""
// for any other line. The cell comes from a file a pull request can change,
// so it is cut short (a broken row cannot flood the log) and quoted with %q
// (a control byte cannot rewrite the CI terminal).
func rowName(line string) string {
	rest, ok := strings.CutPrefix(strings.TrimLeft(line, " \t"), "|")
	if !ok {
		return ""
	}
	cell, _, _ := strings.Cut(rest, "|")
	cell = strings.TrimSpace(cell)
	if cell == "" {
		return ""
	}
	if r := []rune(cell); len(r) > maxRowNameRune {
		cell = string(r[:maxRowNameRune]) + "…"
	}
	return fmt.Sprintf(" (row %q)", cell)
}
