package reader

import (
	"bytes"
	"path"
	"regexp"
	"strings"
	"unicode/utf8"
)

// languages are the ones whose comments, strings and function headers
// signatureLine reads for sure, by file extension. The list is short on
// purpose: in a language with string interpolation, regular expression
// literals, heredocs or a preprocessor a repository can write text that
// passes for code, so those get no signature (ADR 0051).
var languages = map[string]string{".java": "java", ".go": "go", ".rs": "rs"}

// Java reads a \u escape before anything else, so one can end a comment or a
// string; so can a carriage return, which EscapeLines wrote out. A lone
// backslash in code is refused in step.
var (
	endsComment = regexp.MustCompile(`\\x0d|\\u+00(?i:0[ad]|2[af])`)
	endsString  = regexp.MustCompile(`\\u+00(?i:0[ad]|2[27]|5c)`)
)

// codeMap is a file with every comment and string blanked, so a brace or a
// declaration in it is code. Lines from bad on are not trusted: the masker
// met something it does not model.
type codeMap struct {
	text   []byte
	starts []int // offset of each line
	bad    int   // first untrusted line, 1-based; past the file when none
	lang   string
}

type masker struct {
	src, out []byte
	i        int
	bad      int // offset of the first doubt, the text's length when none
	lang     string
}

// maskCode blanks the lines of file; ok is false for a language it does not
// read.
func maskCode(lines []string, file string) (codeMap, bool) {
	lang, ok := languages[strings.ToLower(path.Ext(file))]
	if !ok {
		return codeMap{}, false
	}
	m := masker{src: []byte(strings.Join(lines, "\n") + "\n"), lang: lang}
	m.out, m.bad = bytes.Clone(m.src), len(m.src)
	for m.i < m.bad {
		m.step()
	}
	c := codeMap{text: m.out, bad: len(lines) + 1, lang: lang}
	at := 0
	for n, l := range lines {
		c.starts = append(c.starts, at)
		at += len(l) + 1
		if m.bad < at && c.bad > n+1 {
			c.bad = n + 1
		}
	}
	return c, true
}

// step reads one token: a comment, a string, or one byte of code.
func (m *masker) step() {
	switch c := m.src[m.i]; {
	case m.has("//"):
		m.blankComment(m.i + bytes.IndexByte(m.src[m.i:], '\n'))
	case m.has("/*"):
		m.blockComment()
	case m.lang == "java" && m.has(`"""`):
		m.quoted(`"""`)
	case c == '"' && m.lang == "rs" && m.i > 0 && strings.IndexByte("r#", m.src[m.i-1]) >= 0:
		m.lost() // a raw string: its end follows other rules
	case c == '"', c == '`' && m.lang == "go":
		m.quoted(string(c))
	case c == '\\':
		m.lost()
	case c == '\'':
		m.character()
	default:
		m.i++
	}
}

// structure is what maskCode and signatureLine read a file by.
var structure = []string{"/*", "*/", "//", `"`, "'", "`", `\`, "{", "}", "(", ")", "[", "]", ";"}

// keepsStructure reports whether redaction took none of the structure of
// content, as it does when a secret runs into the end of its comment. A
// marker holds none, so equal counts mean that nothing is missing.
func keepsStructure(content []byte, text string) bool {
	for _, s := range structure {
		if bytes.Count(content, []byte(s)) != strings.Count(text, s) {
			return false
		}
	}
	return true
}

func (m *masker) lost() { m.bad = min(m.bad, m.i) }

func (m *masker) has(s string) bool { return bytes.HasPrefix(m.src[m.i:], []byte(s)) }

// blankTo blanks up to end, keeping line ends, and moves there.
func (m *masker) blankTo(end int) {
	for ; m.i < end; m.i++ {
		if m.src[m.i] != '\n' {
			m.out[m.i] = ' '
		}
	}
}

func (m *masker) blankComment(end int) {
	if m.lang == "java" && endsComment.Match(m.src[m.i:end]) {
		m.lost()
		return
	}
	m.blankTo(end)
}

// blankString is blankTo for a string, whose first quote stays: a call with
// a string argument must not look like a declaration with no parameter.
func (m *masker) blankString(end int) {
	if m.lang == "java" && endsString.Match(m.src[m.i:end]) {
		m.lost()
		return
	}
	m.i++
	m.blankTo(end)
}

// blockComment blanks a comment, which only Rust nests.
func (m *masker) blockComment() {
	depth := 1
	for j := m.i + 2; j+1 < len(m.src); j++ {
		switch {
		case m.src[j] == '*' && m.src[j+1] == '/':
			if depth--; depth == 0 {
				m.blankComment(j + 2)
				return
			}
			j++
		case m.lang == "rs" && m.src[j] == '/' && m.src[j+1] == '*':
			depth++
			j++
		}
	}
	m.lost()
}

// quoted blanks a string that starts and ends with end. Only a Java "…" and
// a Go "…" must end on their line.
func (m *masker) quoted(end string) {
	for j := m.i + len(end); j < len(m.src); j++ {
		switch {
		case m.src[j] == '\n' && end == `"` && m.lang != "rs":
			m.lost()
			return
		case bytes.HasPrefix(m.src[j:], []byte(end)):
			m.blankString(j + len(end))
			return
		case m.src[j] == '\\' && end != "`" && (m.lang == "rs" || m.src[j+1] != '\n'):
			j++
		}
	}
	m.lost()
}

// character reads 'x' or '\…'; in Rust a lone ' is a lifetime, and stays
// code.
func (m *masker) character() {
	rest := m.src[m.i+1:]
	_, n := utf8.DecodeRune(rest)
	escape := rest[0] == '\\'
	if escape && len(rest) > 2 {
		n = 2 + max(0, bytes.IndexByte(rest[2:min(12, len(rest))], '\''))
	}
	switch {
	case n < len(rest) && rest[n] == '\'' && rest[0] != '\n':
		m.blankString(m.i + 1 + n + 1)
	case m.lang == "rs" && !escape:
		m.i++
	default:
		m.lost()
	}
}
