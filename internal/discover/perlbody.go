package discover

import "strings"

// bodyStep reads a delimited body as perl's scan_str does: a backslash
// escapes the next byte unless it is the delimiter, and bracketing
// delimiters nest. A heredoc in a body perl may run code from (an
// interpolated "@{[ <<EOF ]}" or an s///e replacement) takes its body
// from the lines below, which the scanner does not follow: it reports
// false (#613 A1).
func bodyStep(t plThread, line string) (plThread, bool) {
	st := t.st
	for i := t.pos; i < len(line); i++ {
		c := line[i]
		switch {
		case c == '\\' && st.close != '\\':
			i++
		case st.interp && c == '<' && heredocAhead(line, i):
			return t, false
		case st.open != 0 && c == st.open:
			st.depth++
		case c == st.close && st.depth > 0:
			st.depth--
		case c == st.close:
			return bodyEnd(st, line, i+1), true
		}
	}
	return plThread{st, len(line)}, true
}

// heredocAhead reports "<<" at line[i] followed by what may start a
// heredoc terminator: a word, a quote, "~", "\" or a blank.
func heredocAhead(line string, i int) bool {
	if !strings.HasPrefix(line[i:], "<<") || i+2 >= len(line) {
		return false
	}
	c := line[i+2]
	return isPerlIdentStart(c) || isPerlBlank(c) || strings.IndexByte("\"'~\\", c) >= 0
}

// holdsHeredoc reports any heredoc start in line.
func holdsHeredoc(line string) bool {
	for i := strings.Index(line, "<<"); i >= 0; i = strings.Index(line, "<<") {
		if heredocAhead(line, i) {
			return true
		}
		line = line[i+1:]
	}
	return false
}

// bodyEnd closes a body at line[i]: s, tr and y read a second body, with
// its own delimiter after bracketing ones; then modifiers follow.
func bodyEnd(st plState, line string, i int) plThread {
	if st.parts > 0 {
		st.parts--
		if st.open != 0 {
			st.mode, st.blank = plDelim, false
		}
		return plThread{st, i}
	}
	st.mode, st.after = plCode, plValue
	switch st.kind {
	case plRegex:
		for i < len(line) && isPerlWordByte(line[i]) {
			i++
		}
	case plTrans:
		for i < len(line) && strings.IndexByte("cdsr", line[i]) >= 0 {
			i++
		}
	case plProto:
		st.after = plTerm
	}
	st.open, st.close, st.kind, st.depth, st.interp = 0, 0, plPlain, 0, false
	return plThread{st, i}
}

// delimStep finds a quote-like operator's delimiter: blanks and, after a
// blank, "#" comments may come first, on this line or the next.
func delimStep(t plThread, line string, out []plThread) ([]plThread, bool) {
	st := t.st
	for i := t.pos; i < len(line); i++ {
		c := line[i]
		switch {
		case isPerlBlank(c):
			st.blank = true
		case c == '#' && st.blank:
			return append(out, plThread{st, len(line)}), true
		case c >= 0x80:
			return out, false // a UTF-8 delimiter may pair with another character
		default:
			parts, kind := st.parts, st.kind
			st = openBody(st, c, kind)
			st.parts = parts
			// A ' delimiter keeps interp: qq'' interpolates, and code
			// blocks in m'', qr'' and s''' still compile (#613 A9).
			return append(out, plThread{st, i + 1}), true
		}
	}
	return append(out, plThread{st, len(line)}), true
}

// subStep reads what follows "sub": blanks, comments, an optional name
// and an optional prototype, which perl scans as a body.
func subStep(t plThread, line string, out []plThread) []plThread {
	st, i := t.st, t.pos
	c := line[i]
	switch {
	case isPerlBlank(c):
		return append(out, plThread{st, skipPerlBlanks(line, i)})
	case c == '#':
		return append(out, plThread{st, len(line)})
	case st.mode == plSub && (isPerlIdentStart(c) || strings.HasPrefix(line[i:], "::")):
		st.mode = plSubNamed
		end, alts := perlIdent(line, i, nil)
		for _, e := range append(alts, end) {
			out = append(out, plThread{st, e})
		}
		return out
	case c == '(':
		proto := openBody(st, '(', plProto)
		st.mode, st.after = plCode, plTerm
		return append(out, plThread{proto, i + 1}, plThread{st, i})
	}
	st.mode, st.after = plCode, plTerm
	return append(out, plThread{st, i})
}

// openBody starts a body closed by c, or by its pair if c brackets.
func openBody(st plState, c, kind byte) plState {
	st.mode, st.open, st.close, st.kind, st.depth, st.parts = plBody, 0, c, kind, 0, 0
	if cl := perlCloser(c); cl != 0 {
		st.open, st.close = c, cl
	}
	return st
}

func perlCloser(c byte) byte {
	switch c {
	case '(':
		return ')'
	case '[':
		return ']'
	case '{':
		return '}'
	case '<':
		return '>'
	}
	return 0
}

// perlIdent returns the end of the identifier at line[i], taking every
// "::" and "'" join, and the ends before each "'" join: perl 5.38 reads
// "a'b" as a::b, a perl without the old package separator does not.
func perlIdent(line string, i int, alts []int) (int, []int) {
	for {
		for i < len(line) && isPerlWordByte(line[i]) {
			i++
		}
		switch {
		case strings.HasPrefix(line[i:], "::"):
			i += 2
		case i+1 < len(line) && line[i] == '\'' && isPerlIdentStart(line[i+1]):
			alts = append(alts, i)
			i++
		default:
			return i, alts
		}
	}
}
