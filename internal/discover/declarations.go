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
	return ok && !juxtaposed(toks) && !slices.Contains(toks, tokBuiltin)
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
	tokBuiltin                    // one of perlBuiltins, alone: never a declaration
)

// perlBuiltins are Perl builtins that read, delete or run something when
// they stand alone as a list item, taking $_ or a default handle
// ("import Foo, unlink;" deletes the file $_ names; #532 T2). A dotted
// or scoped name holding one ("os.system") is not one of these tokens.
var perlBuiltins = []string{
	"readline", "unlink", "rmdir", "glob", "readpipe", "system", "exec", "eval", "require", "qx", "do",
}

// nameJoiners glue identifier bytes into one dotted, scoped or path name
// ("a.b.C", "a::b", `A\B`, "net/http"). Every other byte but a quote and
// "," separates two words without joining them: a blank, "*", "-", "<"
// and ">", so "readline*STDIN" is two words (#517).
const nameJoiners = `.:/\`

// quotedSpan returns the length of the quoted string s starts with,
// quotes included. A string not closed on the line, or holding a "\",
// reports false: in Perl "\'" escapes the quote, so the string would run
// on past where creep ends it ("'a\', ' . system ..."; #532 A2).
func quotedSpan(s string) (int, bool) {
	end := strings.IndexByte(s[1:], s[0])
	if end < 0 || strings.Contains(s[1:end+1], `\`) {
		return 0, false
	}
	return end + 2, true
}

// tokenize splits rest into tokens. A quoted string that quotedSpan
// refuses reports false.
func tokenize(rest string) ([]tokenKind, bool) {
	var toks []tokenKind
	for i := 0; i < len(rest); {
		c := rest[i]
		switch {
		case c == ',':
			toks, i = append(toks, tokComma), i+1
		case c == '"' || c == '\'':
			n, ok := quotedSpan(rest[i:])
			if !ok {
				return nil, false
			}
			toks, i = append(toks, tokString), i+n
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
	switch {
	case slices.Contains(connectorWords, w):
		return tokConnector
	case slices.Contains(perlBuiltins, w):
		return tokBuiltin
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

// moduleList reports a "use" rest that is one module path and then
// nothing, "::*", an alias or a list of quoted strings: Rust's "use a::b
// as C" and "use a::*", PHP's `use function A\b`, Perl's "use lib
// '/opt/lib'". Perl runs a lowercase word after the module name as a
// builtin at compile time ("use lib readpipe;", "use lib-readpipe'id'",
// "use function readline;"), so no lowercase word may follow it and
// such a rest is no declaration (#517, #532).
func moduleList(rest string) bool {
	prefixed := false
	for _, kw := range []string{"function ", "const "} {
		// Only PHP's shape takes the prefix: in Perl "function" and
		// "const" are the module and the path is its import list.
		if r, ok := strings.CutPrefix(rest, kw); ok && strings.Contains(r, `\`) {
			rest, prefixed = r, true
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
	case prefixed && (tail != "" || !strings.Contains(module, `\`)):
		return false
	case strings.Contains(module, `\`):
		return phpPath(module, tail, prefixed)
	case tail == "":
		return true
	case tail == "*":
		return strings.HasSuffix(module, "::")
	}
	if alias, ok := strings.CutPrefix(tail, " as "); ok {
		return capitalWord(alias)
	}
	return strings.HasPrefix(tail, " ") && quotedList(strings.TrimLeft(tail, " "))
}

// phpPath reports a "use" path holding "\" in PHP's shape only. Perl
// reads "lib\system 'id'" as module lib and then \system('id'), a builtin
// run at compile time (#532 A1). Perl builtins are lowercase and PHP
// namespaces are capitalized, so every segment Perl could read as a call
// must start with an uppercase letter: each one after the module name,
// or, after "function " or "const " (where Perl's module is that word),
// each one but the last, with no leading "\". The path never holds ":"
// and takes at most an alias, never quoted strings.
func phpPath(module, tail string, prefixed bool) bool {
	segs := strings.Split(module, `\`)
	if strings.Contains(module, ":") || prefixed && segs[0] == "" {
		return false
	}
	capitalized := segs[1:]
	if prefixed {
		capitalized = segs[:len(segs)-1]
	}
	if slices.ContainsFunc(capitalized, func(s string) bool { return s == "" || !isUpper(s[0]) }) {
		return false
	}
	if tail == "" {
		return true
	}
	alias, ok := strings.CutPrefix(tail, " as ")
	return ok && capitalWord(alias)
}

// capitalWord reports a word of identifier bytes that starts with an
// uppercase letter, so never a Perl builtin ("as unlink" would run
// unlink($_)).
func capitalWord(w string) bool {
	return w != "" && isUpper(w[0]) && !strings.ContainsFunc(w, func(r rune) bool { return !isIdentByte(byte(r)) }) //nolint:gosec // G115: ASCII only, checked by plainNames
}

func isUpper(c byte) bool { return c >= 'A' && c <= 'Z' }

// quotedList reports a non-empty list of quoted strings that quotedSpan
// accepts, separated by "," and blanks, and nothing else.
func quotedList(s string) bool {
	for {
		if s == "" || s[0] != '"' && s[0] != '\'' {
			return false
		}
		n, ok := quotedSpan(s)
		if !ok {
			return false
		}
		s = strings.TrimLeft(s[n:], " ")
		if s == "" {
			return true
		}
		if s[0] != ',' {
			return false
		}
		s = strings.TrimLeft(s[1:], " ")
	}
}
