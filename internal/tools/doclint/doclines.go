package main

// maxTableLineRune keeps the fitness-function and threat tables reviewable
// in a diff: a cell that grows past it restates an ADR or a test it should
// link instead (#436).
const maxTableLineRune = 2000

// cappedSections are the sections whose every line stays under
// maxTableLineRune. A renamed heading fails the check rather than passing it.
var cappedSections = []struct{ file, heading string }{
	{"docs/architecture.md", "## 9. Fitness functions"},
	{"docs/threat-model.md", "## 4. Threats and mitigations"},
}

func docLineProblems(docs map[string]string) []string {
	var problems []string
	for _, s := range cappedSections {
		lines, ok := sectionLines(docs[s.file], s.heading)
		if !ok {
			problems = append(problems, s.file+": has no "+s.heading+" section")
			continue
		}
		problems = append(problems, longLines(s.file+": "+s.heading, lines, maxTableLineRune)...)
	}
	return problems
}
