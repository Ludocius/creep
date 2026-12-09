package sitedocs

import (
	"fmt"
	"io/fs"
	"path"
	"regexp"
	"slices"
	"strings"
)

// DocsDir and CommandsDir are where the site keeps its pages.
const (
	DocsDir     = "website/docs"
	CommandsDir = DocsDir + "/commands"
)

// pagesNotCommands are command-reference pages that name no command.
var pagesNotCommands = []string{"index", "flags"}

// CLI is what `creep help` lists: the command names, the global flags and
// which of those flags take a value.
type CLI struct {
	Commands []string
	Flags    []string
	Valued   []string
}

// ParseHelp reads the commands (two-space indented names under
// "Commands:") and the flags (lines that start with "  --") of the help.
func ParseHelp(help string) CLI {
	var c CLI
	inCommands := false
	for _, line := range strings.Split(help, "\n") {
		switch {
		case line == "Commands:":
			inCommands = true
		case strings.TrimSpace(line) == "":
			inCommands = false
		case inCommands && strings.HasPrefix(line, "  ") && !strings.HasPrefix(line, "   "):
			c.Commands = append(c.Commands, strings.Fields(line)[0])
		case strings.HasPrefix(line, "  --"):
			fields := strings.Fields(line)
			c.Flags = append(c.Flags, fields[0])
			if len(fields) > 1 && strings.HasPrefix(fields[1], "<") {
				c.Valued = append(c.Valued, fields[0])
			}
		}
	}
	return c
}

// Problems lists every way the site disagrees with c.
func Problems(fsys fs.FS, c CLI) ([]string, error) {
	problems := commandPageProblems(fsys, c)
	flagProblems, err := flagPageProblems(fsys, c)
	if err != nil {
		return nil, err
	}
	problems = append(problems, flagProblems...)
	pageProblems, err := strayPageProblems(fsys, c)
	if err != nil {
		return nil, err
	}
	problems = append(problems, pageProblems...)
	shown, err := shownInvocationProblems(fsys, c)
	if err != nil {
		return nil, err
	}
	return append(problems, shown...), nil
}

func commandPageProblems(fsys fs.FS, c CLI) []string {
	var problems []string
	for _, name := range c.Commands {
		page := path.Join(CommandsDir, name+".md")
		data, err := fs.ReadFile(fsys, page)
		if err != nil {
			problems = append(problems, fmt.Sprintf("command %q has no page %s", name, page))
			continue
		}
		if !hasLine(string(data), "# `creep "+name+"`") {
			problems = append(problems, fmt.Sprintf("%s lacks the heading \"# `creep %s`\"", page, name))
		}
	}
	return problems
}

func flagPageProblems(fsys fs.FS, c CLI) ([]string, error) {
	page := path.Join(CommandsDir, "flags.md")
	data, err := fs.ReadFile(fsys, page)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", page, err)
	}
	var problems []string
	for _, flag := range c.Flags {
		if !hasLine(string(data), "## `"+flag+"`") {
			problems = append(problems, fmt.Sprintf("flag %s has no \"## `%s`\" heading in %s", flag, flag, page))
		}
	}
	return problems, nil
}

// strayPageProblems reports a command page for a command creep lacks.
func strayPageProblems(fsys fs.FS, c CLI) ([]string, error) {
	entries, err := fs.ReadDir(fsys, CommandsDir)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", CommandsDir, err)
	}
	var problems []string
	for _, e := range entries {
		name, ok := strings.CutSuffix(e.Name(), ".md")
		if !ok || slices.Contains(pagesNotCommands, name) || slices.Contains(c.Commands, name) {
			continue
		}
		problems = append(problems, fmt.Sprintf("%s documents %q, which creep help does not list", path.Join(CommandsDir, e.Name()), name))
	}
	return problems, nil
}

func hasLine(doc, want string) bool {
	return slices.Contains(strings.Split(doc, "\n"), want)
}

// shownInvocationProblems checks every creep command line in the code of
// every page.
func shownInvocationProblems(fsys fs.FS, c CLI) ([]string, error) {
	var problems []string
	err := fs.WalkDir(fsys, DocsDir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || (!strings.HasSuffix(p, ".md") && !strings.HasSuffix(p, ".mdx")) {
			return err
		}
		data, err := fs.ReadFile(fsys, p)
		if err != nil {
			return err
		}
		for _, code := range codeTexts(string(data)) {
			for _, why := range invocationProblems(code, c) {
				problems = append(problems, fmt.Sprintf("%s: %q: %s", p, code, why))
			}
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("walk %s: %w", DocsDir, err)
	}
	return problems, nil
}

var inlineCode = regexp.MustCompile("`([^`\n]+)`")

// outputFence opens a block of program output, such as the lines creep
// prints, which shows no command line to check.
const outputFence = "```output"

// codeTexts returns each line of a fenced block, except an output block,
// and each inline code span.
func codeTexts(doc string) []string {
	var texts []string
	fenced, output := false, false
	for _, line := range strings.Split(doc, "\n") {
		if fence := strings.TrimSpace(line); strings.HasPrefix(fence, "```") {
			fenced = !fenced
			output = fenced && strings.HasPrefix(fence, outputFence)
			continue
		}
		if fenced {
			if !output {
				texts = append(texts, line)
			}
			continue
		}
		for _, m := range inlineCode.FindAllStringSubmatch(line, -1) {
			texts = append(texts, m[1])
		}
	}
	return texts
}
