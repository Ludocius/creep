package main

// maxTableLineRune keeps the fitness-function and threat tables reviewable
// in a diff: a cell that grows past it restates an ADR or a test it should
// link instead (#436).
const maxTableLineRune = 2000

// wholeDoc marks a capped entry that covers every line of its file. The
// threat model is capped whole because its tables live in several sections
// (TB rows in §2, threat rows in §4) and a §4-only cap let TB2 reach 2,352
// characters (#584).
const wholeDoc = ""

// cappedSections are the sections whose every line stays under
// maxTableLineRune. A renamed heading or a missing file fails the check
// rather than passing it.
var cappedSections = []struct{ file, heading string }{
	{"docs/architecture.md", "## 9. Fitness functions"},
	{"docs/threat-model.md", wholeDoc},
}

func docLineProblems(docs map[string]string) []string {
	var problems []string
	for _, s := range cappedSections {
		what, lines, problem := cappedLines(docs, s.file, s.heading)
		if problem != "" {
			problems = append(problems, problem)
			continue
		}
		problems = append(problems, longLines(what, lines, maxTableLineRune)...)
	}
	return problems
}

// cappedLines returns the label and lines one capped entry measures, or the
// problem that stops it from being measured.
func cappedLines(docs map[string]string, file, heading string) (string, []string, string) {
	doc, ok := docs[file]
	if !ok || doc == "" {
		return "", nil, file + ": is missing or empty"
	}
	if heading == wholeDoc {
		return file, allLines(doc), ""
	}
	lines, found := sectionLines(doc, heading)
	if !found {
		return "", nil, file + ": has no " + heading + " section"
	}
	return file + ": " + heading, lines, ""
}
