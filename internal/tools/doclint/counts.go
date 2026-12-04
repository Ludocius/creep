package main

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"regexp"
	"strconv"
)

var requiredStat = regexp.MustCompile(`(\d+) required (?:CI jobs|checks|status checks)`)

// requiredCountProblems checks every "N required CI jobs|checks" in
// AGENTS.md against the required status checks in the main ruleset.
func requiredCountProblems(fsys fs.FS, agents string) ([]string, error) {
	want, err := requiredCheckCount(fsys)
	if err != nil {
		return nil, err
	}
	stated := requiredStat.FindAllStringSubmatch(agents, -1)
	if len(stated) == 0 {
		return []string{"AGENTS.md: states no number of required checks"}, nil
	}
	var problems []string
	for _, m := range stated {
		if n, _ := strconv.Atoi(m[1]); n != want {
			problems = append(problems, fmt.Sprintf("AGENTS.md: %q, but .github/rulesets/main.json requires %d checks", m[0], want))
		}
	}
	return problems, nil
}

func requiredCheckCount(fsys fs.FS) (int, error) {
	const name = ".github/rulesets/main.json"
	data, err := readBoundedFile(fsys, name)
	if err != nil {
		return 0, err
	}
	var rs struct {
		Rules []struct {
			Type       string `json:"type"`
			Parameters struct {
				Checks []json.RawMessage `json:"required_status_checks"`
			} `json:"parameters"`
		} `json:"rules"`
	}
	if err := json.Unmarshal(data, &rs); err != nil {
		return 0, fmt.Errorf("decode %s: %w", name, err)
	}
	count := 0
	for _, r := range rs.Rules {
		if r.Type == "required_status_checks" {
			count += len(r.Parameters.Checks)
		}
	}
	return count, nil
}
