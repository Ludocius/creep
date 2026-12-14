package discover

import "strings"

// perlQuoteOp reports whether w is one of Perl's quote-like operators
// and the kind of its body; the three that take a second body are s, tr
// and y.
func perlQuoteOp(w string) (byte, bool) {
	switch w {
	case "q", "qq", "qw", "qx":
		return plPlain, true
	case "m", "qr", "s":
		return plRegex, true
	case "tr", "y":
		return plTrans, true
	}
	return 0, false
}

// expects reports whether perl may read a term, an operator, or either
// after a.
func expects(a plAfter) (term, op bool) {
	switch a {
	case plValue:
		return false, true
	case plWord:
		return true, true
	}
	return true, false
}

// codeStep reads one code token at t.pos.
func codeStep(t plThread, line string, globs []int32, out []plThread) ([]plThread, bool) {
	st, i := t.st, t.pos
	c := line[i]
	switch {
	case isPerlBlank(c):
		return append(out, plThread{st, skipPerlBlanks(line, i)}), true
	case c == '#':
		return append(out, plThread{st, len(line)}), true
	case c == 0x04 || c == 0x1a:
		return out, false // perl stops reading here; the rest is data
	case c == '\'' || c == '"' || c == '`':
		st.interp = c != '\''
		return append(out, plThread{openBody(st, c, plPlain), i + 1}), true
	case isDigit(c):
		st.after = plValue
		return append(out, plThread{st, numberEnd(line, i)}), true
	case quoteOpUTF8(line, i):
		return out, false // a UTF-8 delimiter may pair with another character
	case isPerlIdentStart(c) || strings.HasPrefix(line[i:], "::"):
		return wordStep(st, line, i, out)
	case c == '$' || c == '@':
		return sigilStep(st, line, i, out), true
	case c == '%' || c == '&' || c == '*':
		return mixedStep(st, line, i, out), true
	case c == '/':
		return slashStep(st, line, i, out), true
	case c == '<':
		return angleStep(st, line, globs, i, out)
	case c == '-':
		return minusStep(st, line, i, out), true
	case c == '{':
		return braceStep(st, i, out), true
	}
	switch c {
	case ')', ']':
		st.after = plValue
	case '}':
		st.after = plWord
	case ':':
		st.after = plColon
	case ';':
		st.after = plStatement
	default:
		st.after = plTerm
	}
	return append(out, plThread{st, i + 1}), true
}

// quoteOpUTF8 reports a quote-like operator at line[i] glued to a
// non-ASCII byte: under "use utf8" that byte starts its delimiter.
func quoteOpUTF8(line string, i int) bool {
	j := i
	for j < len(line) && isIdentByte(line[j]) {
		j++
	}
	_, op := perlQuoteOp(line[i:j])
	return op && j < len(line) && line[j] >= 0x80
}

func numberEnd(line string, i int) int {
	for i < len(line) && (isPerlWordByte(line[i]) || line[i] == '.' && i+1 < len(line) && isDigit(line[i+1])) {
		i++
	}
	return i
}

// wordStep reads a bareword, once per way perl may end it. A quote-like
// operator before "::" is the operator with a ":" delimiter, never a
// package name, even as a hash key (toke.c's anydelim words, #614).
func wordStep(st plState, line string, i int, out []plThread) ([]plThread, bool) {
	if w := plainWordEnd(line, i); strings.HasPrefix(line[w:], "::") {
		if _, op := perlQuoteOp(line[i:w]); op {
			return classifyWord(st, line, i, w, out)
		}
	}
	end, alts := perlIdent(line, i, nil)
	var ok bool
	for _, e := range append(alts, end) {
		if out, ok = classifyWord(st, line, i, e, out); !ok {
			return out, false
		}
	}
	return out, true
}

// plainWordEnd is the end of the word bytes from line[i], before any "::"
// or "'".
func plainWordEnd(line string, i int) int {
	for i < len(line) && isPerlWordByte(line[i]) {
		i++
	}
	return i
}

// classifyWord reads the bareword line[i:end]: a quote-like operator, a
// sub declaration, the end of the code, or a plain word.
func classifyWord(st plState, line string, i, end int, out []plThread) ([]plThread, bool) {
	prev := st.after
	st.after = plWord
	if prev == plArrow || fatComma(line, end) {
		st.after = plValue
		return append(out, plThread{st, end}), true
	}
	word, core := strings.CutPrefix(line[i:end], "CORE::")
	if kind, ok := perlQuoteOp(word); ok {
		return quoteOp(st, prev, core, word, kind, line, i, end, out), true
	}
	switch word {
	case "__END__", "__DATA__":
		return out, false
	case "format":
		if formatDecl(line, end) {
			return out, false
		}
	case "sub":
		st.mode = plSub
		return append(out, plThread{st, end}), true
	}
	out = append(out, plThread{st, end})
	if prev == plColon && end < len(line) && line[end] == '(' {
		out = append(out, plThread{openBody(st, '(', plProto), end + 1})
	}
	return out, true
}

// quoteOp opens a quote-like operator. A word between "{" and "}" of a
// subscript, with only spaces and tabs around it on one line, is a
// string, as perl's lexer decides (toke.c's SPACE_OR_TAB). Wherever
// perl may read the word either way, both readings go on: after a
// bareword or ":", before "}" otherwise, with a CORE:: prefix, and
// before a line end or comment, after which "=>" may still follow
// (#613 T2, T3).
func quoteOp(st plState, prev plAfter, core bool, word string, kind byte, line string, i, end int, out []plThread) []plThread {
	after := skipPerlBlanks(line, end)
	closes := strings.HasPrefix(line[after:], "}")
	if prev == plSubscript && closes && spaceOrTab(line[end:after]) && subscriptKey(line, i) {
		return append(out, plThread{st, end})
	}
	op := st
	op.mode, op.kind, op.blank, op.parts = plDelim, kind, false, 0
	op.interp = word != "q" && word != "qw" && kind != plTrans
	if word == "s" || word == "tr" || word == "y" {
		op.parts = 1
	}
	out = append(out, plThread{op, end})
	if prev == plWord || prev == plColon || core || closes || after == len(line) || line[after] == '#' {
		out = append(out, plThread{st, end})
	}
	return out
}

func spaceOrTab(s string) bool { return strings.Trim(s, " \t") == "" }

// subscriptKey reports a word at line[i] that only spaces and tabs part
// from the "{" before it on the same line.
func subscriptKey(line string, i int) bool {
	k := i - 1
	for k >= 0 && (line[k] == ' ' || line[k] == '\t') {
		k--
	}
	return k >= 0 && line[k] == '{'
}

// fatComma reports "=>" after line[end] on the same line: perl then
// reads the word before it as a string.
func fatComma(line string, end int) bool {
	return strings.HasPrefix(line[skipPerlBlanks(line, end):], "=>")
}

// formatDecl reports a "format NAME =" declaration, whose body the
// scanner does not track.
func formatDecl(line string, end int) bool {
	k := skipPerlBlanks(line, end)
	if k < len(line) && isPerlIdentStart(line[k]) {
		k, _ = perlIdent(line, k, nil)
		k = skipPerlBlanks(line, k)
	}
	return k == len(line) || line[k] == '#' || line[k] == '=' && (k+1 == len(line) || strings.IndexByte("=>~", line[k+1]) < 0)
}

// sigilStep reads a variable or a dereference after the sigil at line[i].
// A variable followed by a blank or the line end may be a filehandle
// before a term ("print $fh <<EOF", "print $fh /x/"), as toke.c's
// PL_last_lop check allows, so perl may read a term or an operator
// next (#613 T8).
func sigilStep(st plState, line string, i int, out []plThread) []plThread {
	n := len(out)
	out = sigilReadings(st, line, i, out)
	for k := n; k < len(out); k++ {
		if r := &out[k]; r.st.after == plValue && (r.pos == len(line) || isPerlBlank(line[r.pos])) {
			r.st.after = plWord
		}
	}
	return out
}

// sigilReadings returns the readings of the variable at line[i].
func sigilReadings(st plState, line string, i int, out []plThread) []plThread {
	c, j := line[i], i+1
	st.after = plValue
	if j == len(line) || isPerlBlank(line[j]) {
		st.after = plWord
		return append(out, plThread{st, j})
	}
	n := line[j]
	switch {
	case isPerlIdentStart(n) || strings.HasPrefix(line[j:], "::"):
		end, alts := perlIdent(line, j, nil)
		for _, e := range append(alts, end) {
			out = append(out, plThread{st, e})
		}
		return out
	case n == '{':
		if end := bracedName(line, j); end > 0 {
			return append(out, plThread{st, end})
		}
		st.after = plTerm
		return append(out, plThread{st, j})
	case n == '$':
		if c == '$' && !derefNext(line, j+1) {
			return append(out, plThread{st, j + 1}) // $$, the process ID
		}
		st.after = plTerm
		return append(out, plThread{st, j})
	case n == '#' && c == '$':
		return arrayLast(st, line, j+1, out)
	case n == '^' && j+1 < len(line):
		return append(out, plThread{st, j + 2})
	case isDigit(n):
		return append(out, plThread{st, numberEnd(line, j)})
	case n == '\'' && j+1 < len(line) && isPerlIdentStart(line[j+1]):
		end, alts := perlIdent(line, j, nil)
		out = append(out, plThread{st, j + 1}) // $' then a word, or 'name
		for _, e := range append(alts, end) {
			out = append(out, plThread{st, e})
		}
		return out
	case c != '$' && strings.IndexByte("'\"`#", n) >= 0:
		alone := st
		alone.after = plTerm
		return append(out, plThread{st, j + 1}, plThread{alone, j})
	}
	return append(out, plThread{st, j + 1})
}

// derefNext reports a byte at line[k] that makes "$$" a dereference.
func derefNext(line string, k int) bool {
	return k < len(line) && (isPerlIdentStart(line[k]) || line[k] == '{' || line[k] == '$' || line[k] == ':')
}

// arrayLast reads after "$#": an array name, a block or a reference.
func arrayLast(st plState, line string, k int, out []plThread) []plThread {
	switch {
	case k < len(line) && (isPerlIdentStart(line[k]) || strings.HasPrefix(line[k:], "::")):
		end, alts := perlIdent(line, k, nil)
		for _, e := range append(alts, end) {
			out = append(out, plThread{st, e})
		}
		return out
	case k < len(line) && (line[k] == '{' || line[k] == '$'):
		st.after = plTerm
	}
	return append(out, plThread{st, k})
}

// bracedName returns the end of "{name}" or "{^NAME}" at line[j], which
// perl reads as a variable name, or 0.
func bracedName(line string, j int) int {
	k := skipPerlBlanks(line, j+1)
	if k < len(line) && line[k] == '^' {
		k++
	}
	if k >= len(line) || !isPerlIdentStart(line[k]) {
		return 0
	}
	end, alts := perlIdent(line, k, nil)
	if end = skipPerlBlanks(line, end); len(alts) > 0 || end >= len(line) || line[end] != '}' {
		return 0
	}
	return end + 1
}

// mixedStep reads %, & or *: a sigil where perl expects a term, an
// operator where it expects one.
func mixedStep(st plState, line string, i int, out []plThread) []plThread {
	term, op := expects(st.after)
	if term {
		out = sigilStep(st, line, i, out)
	}
	if op {
		j := i + 1
		for j < len(line) && line[j] == line[i] {
			j++
		}
		st.after = plTerm
		out = append(out, plThread{st, j})
	}
	return out
}

// slashStep reads "/": a regex where perl expects a term, division or
// "//" where it expects an operator.
func slashStep(st plState, line string, i int, out []plThread) []plThread {
	term, op := expects(st.after)
	if term {
		re := openBody(st, '/', plRegex)
		re.interp = true
		out = append(out, plThread{re, i + 1})
	}
	if op {
		j := i + 1
		if j < len(line) && line[j] == '/' {
			j++
		}
		st.after = plTerm
		out = append(out, plThread{st, j})
	}
	return out
}

// minusStep reads "-": "->", a file test "-s" (s is no substitution
// there), or minus.
func minusStep(st plState, line string, i int, out []plThread) []plThread {
	if strings.HasPrefix(line[i:], "->") {
		st.after = plArrow
		return append(out, plThread{st, i + 2})
	}
	st.after = plTerm
	out = append(out, plThread{st, i + 1})
	if i+1 < len(line) && line[i+1] == 's' && (i+2 == len(line) || !isPerlWordByte(line[i+2])) {
		out = append(out, plThread{st, i + 2})
	}
	return out
}

// braceStep reads "{": a subscript after a value or "->", a block or
// hash after a term, either after a bareword.
func braceStep(st plState, i int, out []plThread) []plThread {
	switch st.after {
	case plValue, plArrow:
		st.after = plSubscript
	case plWord:
		block := st
		block.after = plBlock
		out = append(out, plThread{block, i + 1})
		st.after = plSubscript
	default:
		st.after = plBlock
	}
	return append(out, plThread{st, i + 1})
}
