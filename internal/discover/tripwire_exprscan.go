package discover

import (
	"bytes"
	"unicode/utf8"
)

// exprClose ends a GitHub Actions expression.
const exprClose = "}}"

// exprScan gives, in one forward pass over text, the offsets where path
// rows are tried (#621): the start of each name that does not follow "."
// inside an expression, which runs from "${{" to the next "}}" outside a
// '…' string or the end of the file, and that neither follows another name
// byte or "-". A context after an operator or a parenthesis, inside a
// function call or second in the expression is thus read the way the
// runner reads it, while a property (".github") is not. Strings are read
// as the runner's template reader reads them (#634): each "'" opens or
// closes one, so two quotes in a string are an escaped one, a "}}" in one
// does not end the expression and no name in one is offered. Unlike the
// runner, which reads one YAML value at a time, the pass reads the whole
// file, so a "${{" inside a string starts an expression afresh: a stray
// quote (in a comment, or a quote never closed) cannot hide the
// expressions after it. An expression that opens on an if: key keeps the
// #585 rule, only the name right after each "${{" and its whitespace, and
// its end, the next "}}", ignores strings as before #634: a condition
// pastes no text into a script, and keeping that rule there leaves no hit
// of the earlier rule out. The pass reads each byte once, an if: key's
// expression a second time for its "}}", and the line prefix of each line
// with an expression once more.
type exprScan struct {
	text    []byte
	pos     int       // next byte the pass reads
	end     int       // where the open expression ends, its "}}" (the file end until it is read); -1 when none is open
	cond    bool      // the open expression starts on an if: key
	open    int       // the last "${{" read, whose line a hit takes as #585's did
	dot     bool      // the last byte read that is not whitespace is "."
	seen    int       // how far onIfKey looked for line breaks
	line    int       // where the line of the last "${{" starts
	ifKey   bool      // that line is an if: key
	ifKnown bool      // ifKey was computed for line
	first   [256]bool // the first bytes of the rows' first names, in either case
}

// newExprScan offers only names that start with the first byte of a
// row's first name: no other can match, and most are skipped unwalked.
func newExprScan(text []byte, rows []signature) *exprScan {
	s := &exprScan{text: text, end: -1}
	for _, r := range rows {
		c := r.path[0][0]
		s.first[c], s.first[upperASCII(c)] = true, true
	}
	return s
}

// next returns the next offset where the rows are tried, or -1.
func (s *exprScan) next() int {
	for {
		if s.end < 0 && !s.openNext() {
			return -1
		}
		if at := s.inside(); at >= 0 {
			return at
		}
		s.pos, s.end = s.end+len(exprClose), -1
	}
}

// openNext finds the next "${{" and the "}}" that ends its expression.
func (s *exprScan) openNext() bool {
	if s.pos >= len(s.text) {
		return false
	}
	i := bytes.Index(s.text[s.pos:], []byte(exprOpen))
	if i < 0 {
		return false
	}
	o := s.pos + i
	s.end = len(s.text)
	s.cond = s.onIfKey(o)
	if !s.cond {
		s.enter(o)
		return true
	}
	if k := bytes.Index(s.text[o+len(exprOpen):], []byte(exprClose)); k >= 0 {
		s.end = o + len(exprOpen) + k
	}
	s.enter(o)
	return true
}

// enter starts reading after the "${{" at o.
func (s *exprScan) enter(o int) {
	s.open, s.pos, s.dot = o, o+len(exprOpen), false
}

// inside returns the next offset in the open expression where the rows
// are tried, or -1 when the expression has none left; it sets end at the
// "}}" outside a string that closes the expression.
func (s *exprScan) inside() int {
	if s.cond {
		return s.insideCond()
	}
	for s.pos < s.end {
		c := s.text[s.pos]
		switch {
		case c == '}' && hasAt(s.text, s.pos, exprClose):
			s.end = s.pos
		case c == '\'':
			s.skipString()
		case c == '$' && hasAt(s.text, s.pos, exprOpen):
			s.enter(s.pos)
		case isExprSpace(c):
			s.pos++
		case c >= utf8.RuneSelf:
			r, n := utf8.DecodeRune(s.text[s.pos:])
			s.pos += n
			s.dot = s.dot && isWideSpace(r)
		case isIdentByte(c):
			at, afterDot := s.pos, s.dot
			for s.pos++; s.pos < s.end && (isIdentByte(s.text[s.pos]) || s.text[s.pos] == '-'); s.pos++ {
			}
			s.dot = false
			if !afterDot && s.first[s.text[at]] {
				return at
			}
		default:
			s.dot = c == '.'
			s.pos++
		}
	}
	return -1
}

// skipString reads past the string whose "'" is at pos: up to its closing
// "'", or to a "${{", which starts an expression afresh, or to the end.
// Two quotes in a row close the string and open it again at once, as the
// runner reads it, so each byte is read once.
func (s *exprScan) skipString() {
	s.dot = false
	for s.pos++; s.pos < len(s.text); s.pos++ {
		switch c := s.text[s.pos]; {
		case c == '\'':
			s.pos++
			return
		case c == '$' && hasAt(s.text, s.pos, exprOpen):
			s.enter(s.pos)
			return
		}
	}
}

// insideCond returns the name right after the next "${{" and its
// whitespace in an expression on an if: key, as #585 read every "${{".
func (s *exprScan) insideCond() int {
	for s.pos < s.end {
		if s.pos == s.open+len(exprOpen) {
			j := skipSpace(s.text, s.pos)
			if j < s.end && s.first[s.text[j]] {
				s.pos = j + 1
				return j
			}
			s.pos = j
		}
		i := bytes.Index(s.text[s.pos:s.end], []byte(exprOpen))
		if i < 0 {
			return -1
		}
		s.enter(s.pos + i)
	}
	return -1
}

// onIfKey reports whether the line that holds text[o] is an if: key:
// its first token, after blanks and an optional "- ", is "if:" followed
// by a blank or the line end. It reads each line's prefix once.
func (s *exprScan) onIfKey(o int) bool {
	if i := bytes.LastIndexByte(s.text[s.seen:o], '\n'); i >= 0 {
		s.line, s.ifKnown = s.seen+i+1, false
	}
	s.seen = o
	if !s.ifKnown {
		s.ifKey, s.ifKnown = isIfKey(s.text[s.line:]), true
	}
	return s.ifKey
}

func isIfKey(line []byte) bool {
	j := skipBlanks(line, 0)
	if hasAt(line, j, "-") && (hasAt(line, j+1, " ") || hasAt(line, j+1, "\t")) {
		j = skipBlanks(line, j+1)
	}
	if !hasAt(line, j, "if:") {
		return false
	}
	j += len("if:")
	return j == len(line) || line[j] == ' ' || line[j] == '\t' || line[j] == '\r' || line[j] == '\n'
}
