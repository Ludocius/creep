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

// plainNameBytes are the only bytes besides letters, digits and blanks the
// rest of a declaration may hold: names, paths, quotes and globs. Any
// other byte, a call, an interpolation, a command, a pipe, a block or a
// second statement, makes the line no declaration, so in doubt it stays a
// candidate. A "#" keyword (#include, #import) may also hold "<" and ">".
const (
	plainNameBytes = `_.:,*/-"'\`
	includeBytes   = "<>"
)

// commandWords are words a rest of plain-name bytes may still run as a
// command: Perl's qx with any delimiter (qx/ls/, qx!id!).
var commandWords = []string{"qx"}

// declaration is one row of declarations.txt: a first word and, when set,
// a word the rest of the line must also hold, blank on both sides.
type declaration struct {
	word, needs string
}

//go:embed declarations.txt
var declarationData string

// loadDeclarations parses the embedded keyword table once.
var loadDeclarations = sync.OnceValues(func() ([]declaration, error) {
	return parseDeclarations(declarationData)
})

// parseDeclarations reads one row per line: a keyword, optionally a blank
// and the word the rest must hold. "#" and a blank open a comment, so
// "#include" is a keyword.
func parseDeclarations(data string) ([]declaration, error) {
	var rows []declaration
	for i, line := range strings.Split(data, "\n") {
		line = strings.TrimSuffix(line, "\r")
		if line == "" || line == "#" || strings.HasPrefix(line, "# ") {
			continue
		}
		word, needs, _ := strings.Cut(line, " ")
		if !validDeclarationWord(word) || needs != "" && !validDeclarationWord(needs) {
			return nil, fmt.Errorf("declarations.txt line %d: want a word of %d to %d bytes and at most one more", i+1, minDeclarationBytes, maxDeclarationBytes)
		}
		rows = append(rows, declaration{word: word, needs: needs})
	}
	if len(rows) == 0 || len(rows) > maxDeclarationRows {
		return nil, fmt.Errorf("declarations.txt: %d rows, want 1 to %d", len(rows), maxDeclarationRows)
	}
	return rows, nil
}

func validDeclarationWord(w string) bool {
	return len(w) >= minDeclarationBytes && len(w) <= maxDeclarationBytes && !strings.ContainsAny(w, " \t")
}

// declarationLines returns, in order, the 1-based numbers of the lines of
// text that only import code from elsewhere (#481).
func declarationLines(rows []declaration, text string) []uint32 {
	var out []uint32
	for i, line := range strings.Split(text, "\n") {
		if isDeclaration(rows, line) {
			out = append(out, uint32(i+1)) //nolint:gosec // G115: at most redact.MaxFileBytes lines
		}
	}
	return out
}

// isDeclaration reports a line whose first word is a row's keyword
// followed by a blank, whose rest holds the row's second word if it names
// one, and whose rest is plain names with at most one last ";".
func isDeclaration(rows []declaration, line string) bool {
	line = strings.ReplaceAll(strings.Trim(line, " \t\r"), "\t", " ")
	word, rest, ok := strings.Cut(line, " ")
	i := slices.IndexFunc(rows, func(d declaration) bool { return d.word == word })
	if !ok || i < 0 {
		return false
	}
	rest = strings.TrimSuffix(strings.TrimSpace(rest), ";")
	extra := plainNameBytes
	if strings.HasPrefix(word, "#") {
		extra += includeBytes
	}
	if rest == "" || !plainNames(rest, extra) {
		return false
	}
	return rows[i].needs == "" || strings.Contains(" "+rest+" ", " "+rows[i].needs+" ")
}

// plainNames reports a rest of only identifier bytes, blanks and extra,
// with no command word.
func plainNames(rest, extra string) bool {
	for i := range len(rest) {
		if c := rest[i]; !isIdentByte(c) && c != ' ' && !strings.ContainsRune(extra, rune(c)) {
			return false
		}
	}
	// The loop above let only ASCII through, so each rune is one byte.
	words := strings.FieldsFunc(rest, func(r rune) bool { return !isIdentByte(byte(r)) }) //nolint:gosec // G115: ASCII only, checked above
	if slices.ContainsFunc(words, func(w string) bool { return slices.Contains(commandWords, w) }) {
		return false
	}
	return !callsBareWords(strings.Fields(rest))
}

// connectorWords may stand next to a bare name in a declaration ("import
// a as b", "import static a.B", "use lib x"). Two bare words side by side
// with neither one of these read as a call ("use lib eval readline
// STDIN"), so the line is no declaration.
var connectorWords = []string{
	"as", "from", "import", "static", "type", "function", "const", "qualified", "hiding", "lib",
}

// callsBareWords reports two adjacent fields of identifier bytes only,
// neither a connector word.
func callsBareWords(fields []string) bool {
	bare := func(f string) bool {
		return !slices.Contains(connectorWords, f) && !strings.ContainsFunc(f, func(r rune) bool { return !isIdentByte(byte(r)) }) //nolint:gosec // G115: ASCII only, checked by plainNames
	}
	for i := 1; i < len(fields); i++ {
		if bare(fields[i-1]) && bare(fields[i]) {
			return true
		}
	}
	return false
}
