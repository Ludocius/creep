package discover

import (
	_ "embed" // the declaration keywords are data in declarations.txt
	"fmt"
	"slices"
	"strings"
	"sync"
)

// Bounds of the declaration keyword table: a short list of words.
const (
	maxDeclarationRows  = 32
	minDeclarationBytes = 2
	maxDeclarationBytes = 16
)

//go:embed declarations.txt
var declarationData string

// loadDeclarations parses the embedded keyword table once.
var loadDeclarations = sync.OnceValues(func() ([]string, error) {
	return parseDeclarations(declarationData)
})

// parseDeclarations reads one keyword per line; "#" and a blank open a
// comment, so "#include" is a keyword.
func parseDeclarations(data string) ([]string, error) {
	var words []string
	for i, line := range strings.Split(data, "\n") {
		line = strings.TrimSuffix(line, "\r")
		if line == "" || line == "#" || strings.HasPrefix(line, "# ") {
			continue
		}
		if len(line) < minDeclarationBytes || len(line) > maxDeclarationBytes || strings.ContainsAny(line, " \t") {
			return nil, fmt.Errorf("declarations.txt line %d: want one word of %d to %d bytes", i+1, minDeclarationBytes, maxDeclarationBytes)
		}
		words = append(words, line)
	}
	if len(words) == 0 || len(words) > maxDeclarationRows {
		return nil, fmt.Errorf("declarations.txt: %d rows, want 1 to %d", len(words), maxDeclarationRows)
	}
	return words, nil
}

// declarationLines returns, in order, the 1-based numbers of the lines of
// text that only declare an import, package or namespace (#481).
func declarationLines(words []string, text string) []uint32 {
	var out []uint32
	for i, line := range strings.Split(text, "\n") {
		if isDeclaration(words, line) {
			out = append(out, uint32(i+1)) //nolint:gosec // G115: at most redact.MaxFileBytes lines
		}
	}
	return out
}

// isDeclaration reports a line whose first word is a keyword followed by a
// blank and whose rest holds no call, assignment or second statement: no
// "(", ")" or "=", and no ";" but a last one.
func isDeclaration(words []string, line string) bool {
	line = strings.Trim(line, " \t\r")
	word, rest, ok := strings.Cut(strings.ReplaceAll(line, "\t", " "), " ")
	if !ok || !slices.Contains(words, word) {
		return false
	}
	rest = strings.TrimSuffix(strings.TrimSpace(rest), ";")
	return rest != "" && !strings.ContainsAny(rest, "()=;")
}
