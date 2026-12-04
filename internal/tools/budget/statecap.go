package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

// AGENTS.md Current state is read by every agent on every run, so it keeps
// only what an agent needs now; release history lives on the wiki Roadmap
// page. Without a cap it grew to 20 KB that repeated the ADRs (#436).
const (
	stateHeading     = "## Current state"
	maxStateBullets  = 10
	maxStateBulletCh = 400
)

func currentStateProblems(cfg config) ([]string, error) {
	data, err := os.ReadFile(filepath.Join(cfg.root, "AGENTS.md"))
	if err != nil {
		return nil, fmt.Errorf("read AGENTS.md: %w", err)
	}
	lines, ok := stateSection(string(data))
	if !ok {
		return []string{"AGENTS.md has no " + stateHeading + " section"}, nil
	}
	return stateLineProblems(lines), nil
}

// stateSection returns the non-blank lines between the Current state heading
// and the next level-2 heading.
func stateSection(doc string) ([]string, bool) {
	var lines []string
	found := false
	for _, line := range strings.Split(strings.ReplaceAll(doc, "\r\n", "\n"), "\n") {
		if found && strings.HasPrefix(line, "## ") {
			break
		}
		if strings.TrimSpace(line) == stateHeading {
			found = true
			continue
		}
		if found && strings.TrimSpace(line) != "" {
			lines = append(lines, line)
		}
	}
	return lines, found
}

// stateLineProblems counts every non-blank line as a bullet, so a wrapped
// continuation line or a stray paragraph cannot slip past the cap.
func stateLineProblems(lines []string) []string {
	problems := checkCap("AGENTS.md Current state", int64(len(lines)), maxStateBullets, "lines")
	for i, line := range lines {
		what := fmt.Sprintf("AGENTS.md Current state line %d", i+1)
		problems = append(problems, checkCap(what, int64(utf8.RuneCountInString(line)), maxStateBulletCh, "characters")...)
	}
	return problems
}
