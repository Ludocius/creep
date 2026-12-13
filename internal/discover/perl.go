package discover

import (
	_ "embed" // Perl's keywords are data in perlwords.txt
	"fmt"
	"slices"
	"strings"
)

// Bounds of the Perl keyword table: perl 5.38 has 266 keywords.
const (
	maxPerlWords     = 512
	maxPerlWordBytes = 24
)

//go:embed perlwords.txt
var perlWordData string

// parsePerlWords reads perlwords.txt: "#" comment lines and words
// separated by blanks.
func parsePerlWords(data string) (map[string]bool, error) {
	words := map[string]bool{}
	for i, line := range strings.Split(data, "\n") {
		if strings.HasPrefix(line, "#") {
			continue
		}
		for _, w := range strings.Fields(line) {
			if len(w) > maxPerlWordBytes || strings.ContainsFunc(w, notIdentRune) {
				return nil, fmt.Errorf("perlwords.txt line %d: %q is no word of 1 to %d identifier bytes", i+1, w, maxPerlWordBytes)
			}
			words[w] = true
		}
	}
	if len(words) == 0 || len(words) > maxPerlWords {
		return nil, fmt.Errorf("perlwords.txt: %d words, want 1 to %d", len(words), maxPerlWords)
	}
	return words, nil
}

func notIdentRune(r rune) bool { return r < 0 || r > 0x7f || !isIdentByte(byte(r)) } //nolint:gosec // G115: 0 to 0x7f, checked first

// perlInert reports a declaration rest that perl 5.38, reading the line
// as Perl, runs no builtin on (#541). Every line may be Perl, whatever
// its file's name, so every declaration is read this way too. Only
// blanks may come before a "#" keyword, so Perl reads that line as a
// comment. Otherwise, outside quoted strings:
//   - no word is a Perl keyword (perlwords.txt): builtins ("a.unlink" is
//     concatenation and unlink($_)), quote-like operators (q, qq, qw, qx,
//     m, s, tr, y) and CORE ("CORE::system");
//   - no word starting with a digit holds a letter ("0xsystem");
//   - no one-letter word follows "-" (a file test: "-e" stats $_);
//   - no "/", which may open a regex whose end perl finds elsewhere;
//   - a quote opens a string only at the start, after a blank or ",",
//     and its string ends at the end, a blank or ",": perl reads "a'b"
//     as a::b and "*'x" as a glob, so a quote glued to a word may not
//     open a string there;
//   - a string holds only letters, digits and _ : . / - and no Perl
//     keyword word: an importer may run its strings as code (core "ok"
//     evals "use <first string>", so "use ok 'POSIX; unlink $f'" deletes
//     a file; #593 T1), and a name or path never needs more; in a "use"
//     list of any module but lib, only a module name or ":tag"
//     (perlModuleString).
//
// Strings and the rules above make perl split the line where creep does,
// so the shape rules (listsNames) see perl's terms. A word that is no
// keyword is a class, a string or a sub the program defines or imports
// elsewhere, called with no argument: that code is a candidate where it
// is written.
func perlInert(words map[string]bool, keyword, rest string) bool {
	if strings.HasPrefix(keyword, "#") {
		return true
	}
	module, _, _ := strings.Cut(rest, " ")
	useList := keyword == "use" && module != "lib"
	for i := 0; i < len(rest); {
		c := rest[i]
		switch {
		case c == '\'' || c == '"':
			n, ok := perlString(rest, i)
			if !ok || !perlNameString(words, rest[i+1:i+n-1]) || useList && !perlModuleString(rest[i+1:i+n-1]) {
				return false
			}
			i += n
		case c == '/':
			return false
		case isIdentByte(c):
			j := i + 1
			for j < len(rest) && isIdentByte(rest[j]) {
				j++
			}
			if !perlBareword(words, rest, i, j) {
				return false
			}
			i = j
		default:
			i++
		}
	}
	return true
}

// perlNameString reports a string body of only letters, digits and
// _ : . / - in which no identifier run is a Perl keyword, so no importer
// that evaluates it can run a builtin or a second statement.
func perlNameString(words map[string]bool, s string) bool {
	if strings.ContainsFunc(s, func(r rune) bool { return notIdentRune(r) && !strings.ContainsRune(":./-", r) }) {
		return false
	}
	return !slices.ContainsFunc(strings.FieldsFunc(s, notIdentRune), func(w string) bool { return words[w] })
}

// perlModuleString reports a string in a Perl "use" list of any module
// but lib: "::"-joined identifiers only. Core "ok" evals "use <first
// string> @args": "-", "." or "/" after the module name opens an
// expression that calls a sub ("use ok 'File::Path-rmtree', 'dir'"
// deletes dir), and a leading ":" calls a loaded sub ("use ok
// ':POSIX::remove', 'f'" deletes f; #593 T1). So an export tag such as
// ':sys_wait_h' keeps its line a candidate: noise, never a hidden sink.
// perlNameString has already refused keyword words.
func perlModuleString(s string) bool {
	return s != "" && !slices.ContainsFunc(strings.Split(s, "::"), func(seg string) bool {
		return seg == "" || strings.ContainsFunc(seg, notIdentRune)
	})
}

// perlString returns the length of the quoted string at rest[i], which
// must stand alone: after the start, a blank or "," and before the end, a
// blank or ",".
func perlString(rest string, i int) (int, bool) {
	if i > 0 && rest[i-1] != ' ' && rest[i-1] != ',' {
		return 0, false
	}
	n, ok := quotedSpan(rest[i:])
	if !ok {
		return 0, false
	}
	if j := i + n; j < len(rest) && rest[j] != ' ' && rest[j] != ',' {
		return 0, false
	}
	return n, true
}

// perlBareword reports a word rest[i:j] outside strings that perl reads
// as no keyword, number trick or file test.
func perlBareword(words map[string]bool, rest string, i, j int) bool {
	w := rest[i:j]
	switch {
	case words[w]:
		return false
	case isDigit(w[0]):
		return !strings.ContainsFunc(w, func(r rune) bool { return r != '_' && (r < '0' || r > '9') })
	case len(w) == 1 && i > 0 && rest[i-1] == '-':
		return false
	}
	return true
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

// perlHeaderLines returns the declaration lines of a file the inventory
// labels perl: only the file's header counts, the lines before the first
// that is neither blank, a "#" comment nor a strict declaration
// (perlDeclaration). Perl starts a file outside any string, and each of
// those lines ends outside one, so no line of the header can be the end
// of a string, a regex or a q{} opened earlier ("q X" on one line makes
// "use Xunlink;" on the next run unlink). Later lines are never
// declarations in a Perl file.
func perlHeaderLines(words map[string]bool, text string) []uint32 {
	var out []uint32
	for i, line := range strings.Split(text, "\n") {
		line = strings.Trim(line, " \t\r")
		switch {
		case line == "" || line[0] == '#':
			continue
		case !perlDeclaration(words, line):
			return out
		}
		out = append(out, uint32(i+1)) //nolint:gosec // G115: at most redact.MaxFileBytes lines
	}
	return out
}

// perlShebang reports a text whose "#!" line names perl, with or without
// version digits ("perl", "perl5.38"), directly or through env, whatever
// the file's name: perl runs such a file, so it is read as a Perl file.
func perlShebang(text string) bool {
	name, ok := strings.CutPrefix(interpreter([]byte(text)), "perl")
	return ok && !strings.ContainsFunc(name, func(r rune) bool { return r != '.' && (r < '0' || r > '9') })
}

// perlDeclaration reports one of the four strict Perl declaration shapes,
// ending in ";": "use Module::Name;", "use Module::Name LIST;" with LIST
// only quoted strings that perlNameString accepts,
// "package Name;" and "package Name VERSION;". No part of the name may
// be a Perl keyword ("use if" evaluates its condition, "use open").
func perlDeclaration(words map[string]bool, line string) bool {
	body, ok := strings.CutSuffix(line, ";")
	if !ok || strings.ContainsFunc(body, func(r rune) bool { return r < ' ' || r > '~' || r == '$' || r == '@' }) {
		return false
	}
	word, rest, _ := strings.Cut(body, " ")
	name, tail, _ := strings.Cut(strings.TrimLeft(rest, " "), " ")
	if !perlModule(words, name) {
		return false
	}
	tail = strings.Trim(tail, " ")
	switch word {
	case "use":
		return tail == "" || quotedList(tail) && perlInert(words, word, name+" "+tail)
	case "package":
		return tail == "" || perlVersion(tail)
	}
	return false
}

// perlModule reports a name of "::"-joined identifiers, none a keyword
// nor starting with a digit.
func perlModule(words map[string]bool, name string) bool {
	for _, seg := range strings.Split(name, "::") {
		if seg == "" || isDigit(seg[0]) || words[seg] || strings.ContainsFunc(seg, notIdentRune) {
			return false
		}
	}
	return true
}

// perlVersion reports a version of digits and single dots ("1.02"), or a
// v-string with at least two dots ("v1.2.3").
func perlVersion(v string) bool {
	s, vstring := strings.CutPrefix(v, "v")
	parts := strings.Split(s, ".")
	if vstring && len(parts) < 3 {
		return false
	}
	for _, p := range parts {
		if p == "" || strings.ContainsFunc(p, func(r rune) bool { return r < '0' || r > '9' }) {
			return false
		}
	}
	return true
}
