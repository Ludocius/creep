package reader

import (
	"bytes"
	"regexp"
	"strings"
	"unicode/utf8"
)

// syntax says how one language writes comments and strings, as far as
// maskCode needs: enough to blank them, and to notice when it is lost.
type syntax struct {
	hash    bool   // "#" opens a comment; otherwise "//" and "/*" do
	nested  bool   // block comments nest
	triple  bool   // """ strings; with hash also '''
	single  byte   // what ' opens: 's' a string, 'c' a character, 'l' a character or a lifetime
	tick    bool   // ` opens a string over several lines
	lines   bool   // a "…" string may span lines
	interp  string // opens code inside a "…" string
	regex   bool   // "/" may open a regular expression
	braces  bool   // blocks are braces, not indentation
	newline bool   // a statement may end at a line's end with no ";"
}

// codeMap is a file with every comment and string blanked, so a brace or a
// declaration in it is code. Lines from bad on are not trusted: the masker
// met something it cannot read for sure.
type codeMap struct {
	text   []byte
	starts []int // offset of each line
	bad    int   // first untrusted line, 1-based; past the file when none
	lang   string
	syn    syntax
}

type masker struct {
	src, out []byte
	i        int
	bad      int // offset of the first doubt, -1 when none
	syn      syntax
	lang     string
}

// maskCode blanks lines of a language whose syntax is known; ok is false
// for any other, which gets no signature.
func maskCode(lines []string, lang string) (codeMap, bool) {
	syn, ok := syntaxes[lang]
	if !ok {
		return codeMap{}, false
	}
	m := masker{src: []byte(strings.Join(lines, "\n") + "\n"), bad: -1, syn: syn, lang: lang}
	m.out = bytes.Clone(m.src)
	for m.i < len(m.src) && m.bad < 0 {
		m.step()
	}
	c := codeMap{text: m.out, bad: len(lines) + 1, lang: lang, syn: syn}
	at := 0
	for n, l := range lines {
		c.starts = append(c.starts, at)
		at += len(l) + 1
		if m.bad >= 0 && m.bad < at && c.bad > n+1 {
			c.bad = n + 1
		}
	}
	return c, true
}

// step reads one token: a comment, a string, or one byte of code.
func (m *masker) step() {
	c := m.src[m.i]
	switch {
	case m.lang == "php" && m.i == 0:
		if !m.has("<?php") {
			m.bad = 0 // HTML comes first
			return
		}
		m.blankTo(len("<?php"))
	case m.syn.hash && c == '#', m.lang == "php" && c == '#' && !m.has("#["), !m.syn.hash && m.has("//"):
		m.blankTo(m.lineEnd())
	case !m.syn.hash && m.has("/*"):
		m.blockComment()
	case m.opaque():
		m.bad = m.i
	case m.syn.triple && (m.has(`"""`) || m.syn.hash && m.has("'''")):
		m.quoted(m.i+3, string(m.src[m.i:m.i+3]), true)
	case c == '"':
		m.doubleQuoted()
	case c == '`' && m.syn.tick:
		m.quoted(m.i+1, "`", true)
	case c == '\'' && m.syn.single == 's':
		m.quoted(m.i+1, "'", m.syn.lines)
	case c == '\'' && m.syn.single != 0:
		m.character()
	case c == '/' && m.syn.regex && m.opensRegex():
		m.regexp()
	default:
		m.i++
	}
}

// literals are the ones maskCode does not read: a heredoc, a percent
// literal, a sigil, a block comment of Ruby, and HTML after PHP.
var literals = map[string]*regexp.Regexp{
	"rb":  regexp.MustCompile(`^(?:<<[~-]?["'\x60A-Z_]|%[wWiIqQrsx]?[\[({<|!/]|=begin\b)`),
	"ex":  regexp.MustCompile(`^~[a-zA-Z]`),
	"php": regexp.MustCompile(`^(?:<<<|\?>)`),
}

func (m *masker) opaque() bool {
	re := literals[m.lang]
	return re != nil && strings.IndexByte("<%=~?", m.src[m.i]) >= 0 && re.Match(m.src[m.i:min(m.i+8, len(m.src))])
}

func (m *masker) has(s string) bool { return bytes.HasPrefix(m.src[m.i:], []byte(s)) }

func (m *masker) lineEnd() int { return m.i + bytes.IndexByte(m.src[m.i:], '\n') }

// blankTo blanks up to end, keeping line ends, and moves there.
func (m *masker) blankTo(end int) {
	for ; m.i < end; m.i++ {
		if m.src[m.i] != '\n' {
			m.out[m.i] = ' '
		}
	}
}

// blankString is blankTo for a string, whose first quote stays: a call with
// a string argument must not look like a declaration with no parameter.
func (m *masker) blankString(end int) {
	m.i++
	m.blankTo(end)
}

func (m *masker) blockComment() {
	depth := 1
	for j := m.i + 2; j+1 < len(m.src); j++ {
		switch {
		case m.src[j] == '*' && m.src[j+1] == '/':
			if depth--; depth == 0 {
				m.blankTo(j + 2)
				return
			}
			j++
		case m.syn.nested && m.src[j] == '/' && m.src[j+1] == '*':
			depth++
			j++
		}
	}
	m.bad = m.i
}

// doubleQuoted reads a "…" string, with C#'s @"…" and Rust's r#"…"#.
func (m *masker) doubleQuoted() {
	before := m.src[max(0, m.i-2):m.i]
	if m.lang == "cs" && bytes.ContainsRune(before, '@') || m.lang == "rs" && bytes.HasSuffix(before, []byte("#")) ||
		m.lang == "rs" && bytes.HasSuffix(before, []byte("r")) || m.lang == "swift" && bytes.HasSuffix(before, []byte("#")) {
		m.bad = m.i // a raw string: its end follows other rules
		return
	}
	m.quoted(m.i+1, `"`, m.syn.lines)
}

// quoted blanks a string whose text starts at j and ends at end. A string
// that does not end where it may, or that holds a quote inside an
// interpolation, leaves the masker lost.
func (m *masker) quoted(j int, end string, multi bool) {
	interp := m.syn.interp
	if end == "`" && m.lang != "js" {
		interp = ""
	}
	if m.lang == "cs" && !bytes.ContainsRune(m.src[max(0, m.i-4):m.i], '$') {
		interp = ""
	}
	raw := end == "`" && m.lang == "go"
	inner := 0 // brackets open inside an interpolation
	for ; j < len(m.src); j++ {
		c := m.src[j]
		switch {
		case c == '\n' && !multi:
			m.bad = m.i
			return
		case inner > 0 && c == end[0]:
			m.bad = m.i
			return
		case inner > 0 && (c == '{' || c == '('):
			inner++
		case inner > 0 && (c == '}' || c == ')'):
			inner--
		case inner == 0 && bytes.HasPrefix(m.src[j:], []byte(end)):
			m.blankString(j + len(end))
			return
		case interp != "" && inner == 0 && bytes.HasPrefix(m.src[j:], []byte(interp)):
			inner, j = 1, j+len(interp)-1
		case c == '\\' && !raw:
			j++
		}
	}
	m.bad = m.i
}

// character reads 'x' or '\…'; in Rust and Scala a lone ' is a lifetime or
// a symbol, and stays code.
func (m *masker) character() {
	rest := m.src[m.i+1:]
	_, n := utf8.DecodeRune(rest)
	if len(rest) > 2 && rest[0] == '\\' {
		n = 2
		if k := bytes.IndexByte(rest[2:min(12, len(rest))], '\''); k >= 0 {
			n += k
		}
	}
	switch {
	case n < len(rest) && rest[n] == '\'' && rest[0] != '\n':
		m.blankString(m.i + 1 + n + 1)
	case m.syn.single == 'l':
		m.i++
	default:
		m.bad = m.i
	}
}

// opensRegex reports whether a "/" stands where a value may start.
func (m *masker) opensRegex() bool {
	before := bytes.TrimRight(m.out[:m.i], " \t\n")
	if len(before) == 0 || strings.IndexByte("(,=:[!&|?{};+-*%<>~^", before[len(before)-1]) >= 0 {
		return true
	}
	return bytes.HasSuffix(before, []byte("return")) || bytes.HasSuffix(before, []byte("typeof"))
}

func (m *masker) regexp() {
	class := false
	for j := m.i + 1; m.src[j] != '\n'; j++ {
		switch c := m.src[j]; {
		case c == '\\' && m.src[j+1] != '\n':
			j++
		case c == '[':
			class = true
		case c == ']':
			class = false
		case c == '/' && !class:
			m.blankString(j + 1)
			return
		}
	}
	m.bad = m.i
}
