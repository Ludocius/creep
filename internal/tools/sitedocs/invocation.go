package sitedocs

import (
	"fmt"
	"slices"
	"strings"
)

// shellSeparators end one command and start the next on a shown line.
var shellSeparators = []string{";", "&&", "||", "$", "--"}

// invocationProblems checks each creep command line in one code text: the
// first word after creep, unless it is a flag or a placeholder, must be a
// command, and every --flag must be one creep help lists. creep counts as a
// command line only at the start of the text or after a separator, so
// "scoop bucket add creep <url>" is not one.
func invocationProblems(code string, c CLI) []string {
	tokens := strings.Fields(code)
	var problems []string
	for i, t := range tokens {
		if t != "creep" || (i > 0 && !slices.Contains(shellSeparators, tokens[i-1]) && tokens[i-1] != "|") {
			continue
		}
		problems = append(problems, argsProblems(tokens[i+1:], c)...)
	}
	return problems
}

// argsProblems checks the words of one creep command line up to the end of
// that command: a separator, a pipe outside a [...] synopsis, a redirection
// or a comment.
func argsProblems(args []string, c CLI) []string {
	var problems []string
	sawCommand, skipValue, depth := false, false, 0
	for _, a := range args {
		if endsCommand(a, depth) {
			break
		}
		optional := depth > 0 || isPlaceholder(a)
		depth += strings.Count(a, "[") - strings.Count(a, "]")
		word := strings.Trim(a, "[]")
		switch {
		case strings.HasPrefix(word, "--") && len(word) > 2:
			if why := flagProblem(word, c); why != "" {
				problems = append(problems, why)
			}
			skipValue = !strings.Contains(word, "=") && slices.Contains(c.Valued, word)
			continue
		case skipValue || sawCommand || optional || strings.HasPrefix(word, "-"):
		default:
			sawCommand = true
			if !slices.Contains(c.Commands, word) {
				problems = append(problems, fmt.Sprintf("creep has no command %q", word))
			}
		}
		skipValue = false
	}
	return problems
}

func endsCommand(word string, depth int) bool {
	if slices.Contains(shellSeparators, word) || strings.HasPrefix(word, "#") {
		return true
	}
	if word == "|" {
		return depth == 0
	}
	return strings.HasPrefix(word, ">") || strings.HasPrefix(word, "2>") || strings.HasPrefix(word, "<<")
}

func flagProblem(word string, c CLI) string {
	name, _, _ := strings.Cut(word, "=")
	if name == "--help" || slices.Contains(c.Flags, name) {
		return ""
	}
	return fmt.Sprintf("creep has no flag %s", name)
}

// isPlaceholder reports a synopsis word such as <command>, [global or a
// quoted value.
func isPlaceholder(word string) bool {
	return strings.HasPrefix(word, "<") || strings.HasPrefix(word, "[") ||
		strings.HasPrefix(word, "\"") || strings.HasPrefix(word, "'")
}
