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
// command or as code, anywhere in the rest: Perl's qx with any delimiter
// (qx/ls/, qx!id!), and the Perl operators that run a command, code or a
// file named by $_ when they take no argument ("import x as readpipe").
var commandWords = []string{"qx", "readpipe", "eval", "require"}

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
	if rest == "" || !plainNames(rest, extra) || !listsNames(word, rest) {
		return false
	}
	return rows[i].needs == "" || strings.Contains(" "+rest+" ", " "+rows[i].needs+" ")
}

// listsNames reports a rest that names modules and no call: a "use" rest
// is one module path and an alias or quoted strings (moduleList); any
// other rest has no two names or strings side by side (juxtaposed).
func listsNames(word, rest string) bool {
	if word == "use" {
		return moduleList(rest)
	}
	toks, ok := tokenize(rest)
	return ok && !juxtaposed(toks)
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
	return !slices.ContainsFunc(words, func(w string) bool { return slices.Contains(commandWords, w) })
}

// connectorWords may stand next to a name in a declaration ("import a as
// b", "import static a.B", "from x import y"). Two other names or strings
// side by side read as a call ("readpipe readline*STDIN"), so the line is
// no declaration.
var connectorWords = []string{"as", "from", "import", "static", "type", "qualified", "hiding"}

// tokenKind is what one token of a declaration's rest is.
type tokenKind uint8

const (
	tokName      tokenKind = iota // identifier bytes, maybe joined by nameJoiners
	tokString                     // a quoted span
	tokConnector                  // one of connectorWords
	tokComma                      // a list separator: its two sides are not side by side
)

// nameJoiners glue identifier bytes into one dotted, scoped or path name
// ("a.b.C", "a::b", `A\B`, "net/http"). Every other byte but a quote and
// "," separates two words without joining them: a blank, "*", "-", "<"
// and ">", so "readline*STDIN" is two words (#517).
const nameJoiners = `.:/\`

// tokenize splits rest into tokens. A quote with no closing quote on the
// line reports false.
func tokenize(rest string) ([]tokenKind, bool) {
	var toks []tokenKind
	for i := 0; i < len(rest); {
		c := rest[i]
		switch {
		case c == ',':
			toks, i = append(toks, tokComma), i+1
		case c == '"' || c == '\'':
			end := strings.IndexByte(rest[i+1:], c)
			if end < 0 {
				return nil, false
			}
			toks, i = append(toks, tokString), i+end+2
		case isNameByte(c):
			j := i + 1
			for j < len(rest) && isNameByte(rest[j]) {
				j++
			}
			toks, i = append(toks, nameKind(rest[i:j])), j
		default:
			i++
		}
	}
	return toks, true
}

func isNameByte(c byte) bool { return isIdentByte(c) || strings.IndexByte(nameJoiners, c) >= 0 }

func nameKind(w string) tokenKind {
	if slices.Contains(connectorWords, w) {
		return tokConnector
	}
	return tokName
}

// juxtaposed reports two adjacent tokens, names or strings, neither a
// connector nor a comma: Perl reads "readpipe readline*STDIN",
// "readpipe 'id'" and "readpipe-readline" as calls.
func juxtaposed(toks []tokenKind) bool {
	operand := func(k tokenKind) bool { return k == tokName || k == tokString }
	for i := 1; i < len(toks); i++ {
		if operand(toks[i-1]) && operand(toks[i]) {
			return true
		}
	}
	return false
}

// moduleList reports a "use" rest that is one module path and then only
// an alias or a list of quoted strings: Rust's "use a::b as c" and "use
// a::*", PHP's `use function A\b`, Perl's "use lib '/opt/lib'". Perl runs
// any other word after the module name as an operator at compile time
// ("use lib readpipe;", "use lib-readpipe'id'"), so such a rest is no
// declaration (#517).
func moduleList(rest string) bool {
	for _, kw := range []string{"function ", "const "} {
		if r, ok := strings.CutPrefix(rest, kw); ok {
			rest = r
			break
		}
	}
	n := 0
	for n < len(rest) && (isIdentByte(rest[n]) || rest[n] == ':' || rest[n] == '\\') {
		n++
	}
	module, tail := rest[:n], rest[n:]
	switch {
	case !strings.ContainsFunc(module, func(r rune) bool { return isIdentByte(byte(r)) }): //nolint:gosec // G115: ASCII only, checked by plainNames
		return false
	case tail == "":
		return true
	case tail == "*":
		return strings.HasSuffix(module, "::")
	}
	if alias, ok := strings.CutPrefix(tail, " as "); ok {
		return alias != "" && !strings.ContainsFunc(alias, func(r rune) bool { return !isIdentByte(byte(r)) }) //nolint:gosec // G115: ASCII only, checked by plainNames
	}
	return strings.HasPrefix(tail, " ") && quotedList(strings.TrimLeft(tail, " "))
}

// quotedList reports a non-empty list of quoted strings, each closed on
// the line, separated by "," and blanks, and nothing else.
func quotedList(s string) bool {
	for {
		if s == "" || s[0] != '"' && s[0] != '\'' {
			return false
		}
		end := strings.IndexByte(s[1:], s[0])
		if end < 0 {
			return false
		}
		s = strings.TrimLeft(s[end+2:], " ")
		if s == "" {
			return true
		}
		if s[0] != ',' {
			return false
		}
		s = strings.TrimLeft(s[1:], " ")
	}
}
