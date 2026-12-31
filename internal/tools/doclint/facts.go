package main

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/Ludocius/creep/internal/calibrate"
	"github.com/Ludocius/creep/internal/exitcode"
	"github.com/Ludocius/creep/internal/presets"
	"github.com/Ludocius/creep/internal/report"
	"github.com/Ludocius/creep/internal/verify"
)

// facts are what README.md and the wiki state about creep (#808), read from
// the code, the embedded presets and testdata/apps, never listed here.
type facts struct {
	verified     map[string]bool   // preset name: its `verified` value
	commands     map[string]string // preset name: its command line
	classes      []string          // the classes a scan looks for
	pocClasses   []string          // those with a PoC template
	notLookedFor string            // the list the reports print, as Markdown
	exits        map[string]string // exit code: its --help meaning
	apps         int               // apps under testdata/apps
	languages    []string          // their languages, as expected.json names them
}

func loadFacts(fsys fs.FS) (facts, error) {
	f := facts{verified: map[string]bool{}, commands: map[string]string{}}
	for _, name := range presets.Names() {
		p, err := presets.Lookup(name)
		if err != nil {
			return facts{}, err
		}
		line, err := p.CommandLine("MODEL")
		if err != nil {
			return facts{}, err
		}
		f.verified[name] = p.IsVerified()
		f.commands[name] = strings.ReplaceAll(line, "MODEL", "<model.name>")
	}
	for _, c := range calibrate.PlannedClasses() {
		f.classes = append(f.classes, string(c))
		if len(verify.TemplatesFor(string(c))) > 0 {
			f.pocClasses = append(f.pocClasses, string(c))
		}
	}
	for _, c := range report.NotLookedForClasses() {
		f.notLookedFor += fmt.Sprintf("- %s (`%s`, %s)\n", c.Label, c.Class, c.CWE)
	}
	f.exits = exitMeanings(exitcode.Help())
	var err error
	f.apps, f.languages, err = testApps(fsys)
	return f, err
}

var helpExit = regexp.MustCompile(`(?m)^ +(\d+) +(.+)$`)

func exitMeanings(help string) map[string]string {
	exits := map[string]string{}
	for _, m := range helpExit.FindAllStringSubmatch(help, -1) {
		exits[m[1]] = m[2]
	}
	return exits
}

func testApps(fsys fs.FS) (int, []string, error) {
	files, err := fs.Glob(fsys, "testdata/apps/*/expected.json")
	if err != nil {
		return 0, nil, fmt.Errorf("list test apps: %w", err)
	}
	var languages []string
	for _, name := range files {
		data, err := readBoundedFile(fsys, name)
		if err != nil {
			return 0, nil, err
		}
		var app struct {
			Language string `json:"language"`
		}
		if err := json.Unmarshal(data, &app); err != nil {
			return 0, nil, fmt.Errorf("parse %s: %w", name, err)
		}
		languages = append(languages, app.Language)
	}
	slices.Sort(languages)
	return len(files), slices.Compact(languages), nil
}

// historyPage matches the wiki pages that record what was true at a past
// version. Architecture is one: its reviews and "Added in" sections are
// dated, and each release's architecture review updates it (ADR 0005).
var historyPage = regexp.MustCompile(`^(v\d.*-Progress|State-History|Release-History|Roadmap|Architecture)\.md$`)

func factCheck(fsys fs.FS, docs map[string]string) ([]string, error) {
	f, err := loadFacts(fsys)
	if err != nil {
		return nil, err
	}
	return factProblems(f, "README.md", map[string]string{"README.md": docs["README.md"]}), nil
}

// collectWiki checks the pages of a local wiki clone against the facts of
// the repository, and counts the pages it read.
func collectWiki(repo, wiki fs.FS) (problems []string, read int, err error) {
	f, err := loadFacts(repo)
	if err != nil {
		return nil, 0, err
	}
	names, err := fs.Glob(wiki, "*.md")
	if err != nil {
		return nil, 0, fmt.Errorf("list wiki pages: %w", err)
	}
	pages := map[string]string{}
	for _, name := range names {
		if historyPage.MatchString(name) {
			continue
		}
		data, err := readBoundedFile(wiki, name)
		if err != nil {
			return nil, 0, err
		}
		pages[name] = string(data)
	}
	return factProblems(f, "wiki", pages), len(pages), nil
}

// factProblems runs every claim over the pages and names file and line. A
// fact that no page states in a form the claims read is a problem too, and
// so is a preset whose state no page gives.
func factProblems(f facts, where string, pages map[string]string) []string {
	var problems []string
	for _, c := range claims {
		var found []statement
		for _, name := range sortedKeys(pages) {
			lines := strings.Split(strings.ReplaceAll(pages[name], "\r\n", "\n"), "\n")
			for _, s := range c.find(f, lines) {
				found = append(found, s)
				if s.problem != "" {
					problems = append(problems, name+":"+strconv.Itoa(s.line+1)+": "+s.problem)
				}
			}
		}
		if missing := unstated(f, c, found); missing != "" {
			problems = append(problems, fmt.Sprintf("%s: does not state %s in a form doclint reads (internal/tools/doclint/claims.go), such as:\n%s", where, missing, c.example(f)))
		}
	}
	return problems
}

// unstated names what the statements found leave out of c's fact, or "".
func unstated(f facts, c claim, found []statement) string {
	if len(found) == 0 {
		return c.fact
	}
	var presets, missing []string
	for _, s := range found {
		presets = append(presets, s.presets...)
	}
	if len(presets) == 0 {
		return ""
	}
	for _, name := range sortedKeys(f.verified) {
		if !slices.Contains(presets, name) {
			missing = append(missing, name)
		}
	}
	if len(missing) == 0 {
		return ""
	}
	return "whether these presets are verified: " + strings.Join(missing, ", ")
}
