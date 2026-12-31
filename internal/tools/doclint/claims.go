package main

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// statement is one place a page states a fact: its 0-based line, and why it
// is stale, or "" when it holds. presets are the ones whose state it gives.
type statement struct {
	line    int
	problem string
	presets []string
}

// claim finds every statement of one fact in a page. example is text that
// states it correctly, for the message when no page does.
type claim struct {
	fact    string
	find    func(f facts, lines []string) []statement
	example func(f facts) string
}

var claims = []claim{
	{"which presets are verified", presetClaims, func(f facts) string {
		return "Verified with the real CLI: " + spans(f.presetsWith(true)) + ". Unverified: " + spans(f.presetsWith(false)) + "."
	}},
	{"the classes creep looks for", perLine(classClaim), func(f facts) string {
		return "creep looks for " + spans(f.classes) + ", plus the optional scanners' classes."
	}},
	{"the classes creep does not look for", notLookedForClaim, func(f facts) string {
		return notLookedForStart + "\n" + f.notLookedFor + notLookedForEnd
	}},
	{"the classes with a PoC template", perLine(pocClaim), func(f facts) string {
		return "Only " + spans(f.pocClasses) + " have a PoC template."
	}},
	{"the exit codes", exitClaims, func(f facts) string {
		var items []string
		for _, code := range sortedKeys(f.exits) {
			items = append(items, "`"+code+"` "+f.exits[code])
		}
		return "Exit codes: " + strings.Join(items, ", ")
	}},
	{"the number of test apps and languages", perLine(appClaim), func(f facts) string {
		return fmt.Sprintf("%d test apps in %d languages.", f.apps, len(f.languages))
	}},
}

const (
	notLookedForStart = "<!-- not-looked-for:start -->"
	notLookedForEnd   = "<!-- not-looked-for:end -->"
)

func spans(names []string) string { return "`" + strings.Join(names, "`, `") + "`" }

// releaseNote starts the README line that announces a version (ADR 0045):
// it says what was true at that release.
const releaseNote = "> **[`v"

// perLine lifts a check of one line: stated is false when the line does not
// state the fact.
func perLine(check func(f facts, line string) (stated bool, problem string)) func(facts, []string) []statement {
	return func(f facts, lines []string) []statement {
		var out []statement
		for i, line := range lines {
			if strings.HasPrefix(line, releaseNote) {
				continue
			}
			if stated, problem := check(f, line); stated {
				out = append(out, statement{line: i, problem: problem})
			}
		}
		return out
	}
}

var (
	presetLists   = regexp.MustCompile(`(?i)Verified with the real CLI: (.+?)\. Unverified: (.+?)\.(?: |$)`)
	presetState   = regexp.MustCompile("`([a-z-]+)`(?: preset)? (?:is|stays) (?:also |still )?(unverified|not verified|verified)\\b")
	presetHeader  = regexp.MustCompile(`^\| Preset \|.*\| Verified with the real CLI \|$`)
	classList     = regexp.MustCompile("creep looks for (?:these classes: )?(`.+?),? plus the optional scanners")
	pocList       = regexp.MustCompile("[Oo]nly (`[^.;]+?) have (?:a PoC template|PoC templates)")
	noPoCList     = regexp.MustCompile("no PoC template \\((`[^)]+)\\)")
	exitList      = regexp.MustCompile("^Exit codes: (`\\d.*)$")
	exitItem      = regexp.MustCompile("`(\\d+)` ([^`]*(?:`[^`\\d][^`]*`[^`]*)*)")
	appCount      = regexp.MustCompile(`(\d+) (?:small |test )*apps,? (?:in|across) (\d+) languages(?:(?:: | \()([^.)]+))?`)
	languageCount = regexp.MustCompile(`test apps cover (\d+) languages`)
	parenthetical = regexp.MustCompile(`\([^)]*\)`)
	codeName      = regexp.MustCompile("`([a-z_-]+)`")
	word          = regexp.MustCompile(`[a-z]+`)
)

func presetClaims(f facts, lines []string) []statement {
	var out []statement
	for i, line := range lines {
		if !strings.HasPrefix(line, releaseNote) {
			out = append(out, presetLine(f, i, line)...)
		}
	}
	return append(out, presetTable(f, lines)...)
}

// presetLine reads the two lists and then every single state, so a sentence
// after the lists cannot contradict them unread.
func presetLine(f facts, i int, line string) []statement {
	var out []statement
	if m := presetLists.FindStringSubmatch(line); m != nil {
		for _, l := range []struct {
			what, text string
			verified   bool
		}{{"verified presets", m[1], true}, {"unverified presets", m[2], false}} {
			out = append(out, statement{i, listProblem(l.what, l.text, f.presetsWith(l.verified)), codeNames(l.text)})
		}
	}
	for _, m := range presetState.FindAllStringSubmatch(line, -1) {
		verified, known := f.verified[m[1]]
		if !known {
			continue
		}
		problem := ""
		if (m[2] == "verified") != verified {
			problem = fmt.Sprintf("says preset %s is %s, but its YAML says verified: %t", m[1], m[2], verified)
		}
		out = append(out, statement{i, problem, m[1:2]})
	}
	return out
}

func (f facts) presetsWith(verified bool) []string {
	var names []string
	for _, name := range sortedKeys(f.verified) {
		if f.verified[name] == verified {
			names = append(names, name)
		}
	}
	return names
}

// presetTable reads the table whose last column says whether a preset is
// verified and whose second starts with its command line.
func presetTable(f facts, lines []string) []statement {
	header := slices.IndexFunc(lines, presetHeader.MatchString)
	if header < 0 {
		return nil
	}
	out := []statement{{line: header}}
	var rows []string
	for i := header + 2; i < len(lines) && strings.HasPrefix(lines[i], "|"); i++ {
		cells := tableCells(lines[i])
		name := strings.Join(codeNames(cells[0]), " ")
		rows = append(rows, "`"+name+"`")
		out = append(out, statement{i, presetRowProblem(f, name, cells), []string{name}})
	}
	out[0].problem = listProblem("presets", strings.Join(rows, " "), sortedKeys(f.verified))
	return out
}

func presetRowProblem(f facts, name string, cells []string) string {
	verified, known := f.verified[name]
	if !known || len(cells) < 3 {
		return fmt.Sprintf("%q is not a row of an embedded preset", name)
	}
	if !strings.HasPrefix(cells[1], "`"+f.commands[name]+"`") {
		return fmt.Sprintf("the command line of preset %s is not the embedded one: %s", name, f.commands[name])
	}
	if want := map[bool]string{true: "yes", false: "no"}[verified]; firstWord(cells[len(cells)-1]) != want {
		return fmt.Sprintf("the verified column of preset %s must start with %q, as its YAML says verified: %t", name, want, verified)
	}
	return ""
}

func classClaim(f facts, line string) (bool, string) {
	m := classList.FindStringSubmatch(line)
	if m == nil {
		return false, ""
	}
	return true, listProblem("classes looked for", m[1], f.classes)
}

func pocClaim(f facts, line string) (bool, string) {
	if m := pocList.FindStringSubmatch(line); m != nil {
		return true, listProblem("classes with a PoC template", m[1], f.pocClasses)
	}
	if m := noPoCList.FindStringSubmatch(line); m != nil {
		var without []string
		for _, c := range f.classes {
			if !slices.Contains(f.pocClasses, c) {
				without = append(without, c)
			}
		}
		return true, listProblem("classes without a PoC template", m[1], without)
	}
	return false, ""
}

func notLookedForClaim(f facts, lines []string) []statement {
	start := slices.Index(lines, notLookedForStart)
	if start < 0 {
		return nil
	}
	n := slices.Index(lines[start:], notLookedForEnd)
	if n < 0 {
		return []statement{{line: start, problem: "the not-looked-for list has no end marker"}}
	}
	if strings.Join(lines[start+1:start+n], "\n")+"\n" != f.notLookedFor {
		return []statement{{line: start, problem: "the not-looked-for list is not the one every report prints:\n" + f.notLookedFor}}
	}
	return []statement{{line: start}}
}

// exitClaims reads the sentence "Exit codes: `0` ..., `1` ..." and the
// table under "| Code | Meaning |".
func exitClaims(f facts, lines []string) []statement {
	var out []statement
	for i, line := range lines {
		if m := exitList.FindStringSubmatch(line); m != nil {
			out = append(out, statement{line: i, problem: exitProblem(f, exitItem.FindAllStringSubmatch(m[1], -1))})
		}
		if line != "| Code | Meaning |" {
			continue
		}
		var items [][]string
		for j := i + 2; j < len(lines) && strings.HasPrefix(lines[j], "|"); j++ {
			cells := append(tableCells(lines[j]), "")
			items = append(items, []string{"", strings.Trim(cells[0], "`"), cells[1]})
		}
		out = append(out, statement{line: i, problem: exitProblem(f, items)})
	}
	return out
}

// exitProblem compares (_, code, meaning) items with the --help table. The
// docs may say more than --help: each word of its meaning up to a colon has
// to be there.
func exitProblem(f facts, items [][]string) string {
	stated := map[string]string{}
	for _, m := range items {
		stated[m[1]] = strings.ToLower(m[2])
	}
	if got, want := sortedKeys(stated), sortedKeys(f.exits); !slices.Equal(got, want) {
		return fmt.Sprintf("lists exit codes %v, but the code has %v", got, want)
	}
	for _, code := range sortedKeys(f.exits) {
		meaning, _, _ := strings.Cut(f.exits[code], ":")
		words := word.FindAllString(stated[code], -1)
		for _, w := range word.FindAllString(strings.ToLower(meaning), -1) {
			if len(w) > 2 && w != "that" && w != "was" && !slices.Contains(words, w) {
				return fmt.Sprintf("exit code %s does not say %q; --help says %q", code, w, f.exits[code])
			}
		}
	}
	return ""
}

func appClaim(f facts, line string) (bool, string) {
	want := strconv.Itoa(len(f.languages))
	if m := languageCount.FindStringSubmatch(line); m != nil && m[1] != want {
		return true, fmt.Sprintf("%q, but testdata/apps has %s languages", m[0], want)
	}
	m := appCount.FindStringSubmatch(line)
	if m == nil {
		return false, ""
	}
	if m[1] != strconv.Itoa(f.apps) || m[2] != want {
		return true, fmt.Sprintf("says %s apps in %s languages, but testdata/apps has %d in %s", m[1], m[2], f.apps, want)
	}
	if m[3] == "" {
		return true, ""
	}
	var names []string
	for _, n := range strings.FieldsFunc(strings.ReplaceAll(m[3], " and ", ","), func(r rune) bool { return r == ',' }) {
		names = append(names, "`"+strings.ReplaceAll(strings.ToLower(strings.TrimSpace(n)), "#", "sharp")+"`")
	}
	return true, listProblem("languages", strings.Join(names, " "), f.languages)
}

// listProblem compares the names in code spans of text, parentheses aside,
// with want in any order.
func listProblem(what, text string, want []string) string {
	got, want := codeNames(text), slices.Sorted(slices.Values(want))
	slices.Sort(got)
	if slices.Equal(got, want) {
		return ""
	}
	return fmt.Sprintf("%s are %s, but the code has %s", what, strings.Join(got, ", "), strings.Join(want, ", "))
}

func codeNames(text string) []string {
	var names []string
	for _, m := range codeName.FindAllStringSubmatch(parenthetical.ReplaceAllString(text, ""), -1) {
		names = append(names, m[1])
	}
	return names
}

func tableCells(row string) []string {
	cells := strings.Split(strings.Trim(row, "| "), " | ")
	for i := range cells {
		cells[i] = strings.TrimSpace(cells[i])
	}
	return cells
}
