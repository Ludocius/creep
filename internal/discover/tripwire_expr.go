package discover

import (
	"bytes"
	"fmt"
	"strings"
	"unicode/utf8"
)

// exprOpen starts a GitHub Actions expression. A row that starts with it
// is an expression row (#585): the Actions evaluator ignores blanks
// between tokens and reads context, property and function names
// case-insensitively, so the row matches the way the runner reads it, not
// byte for byte (#622: blanks around "." and inside "[ ]" too).
const exprOpen = "${{"

// callOpen anchors an expression row that names a function call (#622):
// the call is read wherever it sits in an expression, not only first.
const callOpen = "("

// parseExprRow reads the rest of an expression row after "${{" and any
// blanks: a path, or "fn(" and a path with an optional closing ")".
func parseExprRow(s signature, rest string) (signature, error) {
	rest = strings.TrimLeft(rest, " ")
	s.token, s.bounded = []byte(exprOpen), false
	if fn, inner, ok := strings.Cut(rest, callOpen); ok {
		if !isExprName(fn) {
			return signature{}, fmt.Errorf("expression row function %q: want a lowercase name", fn)
		}
		rest, s.closed = strings.CutSuffix(inner, ")")
		s.token, s.fn = []byte(callOpen), []byte(fn)
	}
	path, err := parseExprPath(rest)
	if err != nil {
		return signature{}, err
	}
	if s.closed && len(path[len(path)-1]) == 0 {
		return signature{}, fmt.Errorf("expression row %q closes after an empty property", rest)
	}
	s.path = path
	return s, nil
}

// parseExprPath reads lowercase property names joined by ".", where only
// the last may be empty (the row then asks for any further property).
func parseExprPath(rest string) ([][]byte, error) {
	if rest == "" {
		return nil, fmt.Errorf("expression row %q names no context", exprOpen)
	}
	for i := 0; i < len(rest); i++ {
		if c := rest[i]; c != '.' && !isExprNameByte(c) {
			return nil, fmt.Errorf("expression row byte %q: want a lowercase name byte or a dot", c)
		}
	}
	names := strings.Split(rest, ".")
	path := make([][]byte, len(names))
	for i, n := range names {
		if n == "" && i < len(names)-1 {
			return nil, fmt.Errorf("expression row %q has an empty property", rest)
		}
		path[i] = []byte(n)
	}
	return path, nil
}

func isExprName(s string) bool {
	for i := 0; i < len(s); i++ {
		if !isExprNameByte(s[i]) {
			return false
		}
	}
	return s != ""
}

func isExprNameByte(c byte) bool {
	return c == '_' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9'
}

// exprLines appends the hits of the path rows at each "${{": its blank
// run is skipped once for all of them.
func exprLines(rows []signature, text []byte, hits []hit) []hit {
	start := func(at int) (int, int) {
		j := skipSpace(text, at+len(exprOpen))
		if j >= len(text) || !isExprNameByte(lowerASCII(text[j])) {
			return -1, at
		}
		return j, at
	}
	next := func(from int) int {
		if i := bytes.Index(text[from:], []byte(exprOpen)); i >= 0 {
			return from + i
		}
		return -1
	}
	return anchorLines(rows, text, next, start, sharedWalk(rows, text), hits)
}

// sharedWalk returns a match of row k's path at text[j] in which a row
// that starts with the same names as the row before it, tried at the same
// offset, resumes where that row's walk passed them (#622), so a blank
// run around "." is read once per occurrence for the names rows share,
// not once per row. A row tried after a skipped one walks from the start.
func sharedWalk(rows []signature, text []byte) func(k, j int) bool {
	share := sharedNames(rows)
	memo := struct {
		row, at int
		ends    []int
	}{row: -1, ends: make([]int, 0, 8)}
	return func(k, j int) bool {
		at, from, ends := j, 0, memo.ends[:0]
		if s := share[k]; s > 0 && memo.row == k-1 && memo.at == at {
			if len(memo.ends) < s {
				memo.row = k // it fails where the row before failed
				return false
			}
			from, ends, j = s, memo.ends[:s], memo.ends[s-1]
		}
		_, ok, ends := rows[k].walk(text, j, from, ends)
		memo.row, memo.at, memo.ends = k, at, ends
		return ok
	}
}

// sharedNames returns, for each row, how many leading names it shares
// with the row before it, counting only names that are not last in
// either row, so both walks read them the same way.
func sharedNames(rows []signature) []int {
	share := make([]int, len(rows))
	for k := 1; k < len(rows); k++ {
		a, b := rows[k-1].path, rows[k].path
		n := min(len(a), len(b)) - 1
		for share[k] < n && bytes.Equal(a[share[k]], b[share[k]]) {
			share[k]++
		}
	}
	return share
}

// callLines appends the hits of the call rows at each "(" whose blank
// run before it (the runner's lexer skips whitespace between a function
// name and "(") follows, in either letter case, the last byte of one of
// their function names. Each blank run is read back only by the "(" that
// ends it, so the work stays linear.
func callLines(rows []signature, text []byte, hits []hit) []hit {
	var ends [256]bool
	for _, r := range rows {
		c := r.fn[len(r.fn)-1]
		ends[c], ends[upperASCII(c)] = true, true
	}
	// next skips, in one tight loop, each "(" that follows neither a name's
	// last byte nor a byte whitespace can end with; start checks the rest.
	next := func(from int) int {
		for from < len(text) {
			i := bytes.IndexByte(text[from:], callOpen[0])
			if i < 0 {
				return -1
			}
			at := from + i
			if c := text[at-min(at, 1)]; at > 0 && (ends[c] || c >= utf8.RuneSelf || isExprSpace(c)) {
				return at
			}
			from = at + 1
		}
		return -1
	}
	start := func(at int) (int, int) {
		if e := backSpace(text, at); e > 0 && ends[text[e-1]] {
			return at, e - 1 // the hit is the line of the name, as the exact rows' was
		}
		return -1, at
	}
	match := func(k, at int) bool { return rows[k].callAt(text, at) }
	return anchorLines(rows, text, next, start, match, hits)
}

func upperASCII(b byte) byte {
	if b >= 'a' && b <= 'z' {
		return b - 'a' + 'A'
	}
	return b
}

// anchorLines appends the hits of rows that all read from one anchor, in
// one forward search for it (next gives the next occurrence at or after
// an offset, or -1): start gives where the rows read from at an
// occurrence (or -1 to skip it) and the offset whose line a hit takes,
// never before the occurrence's own blank run, and each row reads at most its own path,
// its brackets and their blank runs. None of those bytes starts an
// anchor, so what one occurrence reads ends where the next can begin and
// the work is linear in the file size times the number of rows, whatever
// the file holds. Like signature.lines, a row stops one hit past the cap
// and hits a line once.
func anchorLines(rows []signature, text []byte, next func(int) int, start func(int) (int, int), match func(k, j int) bool, hits []hit) []hit {
	if len(rows) == 0 {
		return hits
	}
	lastLine := make([]uint32, len(rows))
	found := make([]int, len(rows))
	line, counted := uint32(1), 0
	for from := 0; from < len(text); {
		at := next(from)
		if at < 0 {
			return hits
		}
		from = at + 1
		j, mark := start(at)
		if j < 0 {
			continue
		}
		line += uint32(bytes.Count(text[counted:mark], []byte{'\n'})) //nolint:gosec // G115: at most redact.MaxFileBytes lines
		counted = mark
		for k, r := range rows {
			if lastLine[k] == line || found[k] > MaxTripwireHits || !match(k, j) {
				continue
			}
			hits = append(hits, hit{line: line, kind: r.kind})
			lastLine[k] = line
			found[k]++
		}
	}
	return hits
}

// exprAt reports whether the row's path follows text[j], the byte after
// "${{", past any blanks.
func (r signature) exprAt(text []byte, j int) bool {
	return r.pathAt(text, skipSpace(text, j))
}

// callAt reports whether the row's call opens at text[p], its "(": the
// function name before it and any blanks in any case, not after an
// identifier byte, as the exact rows were bounded, then the path and, for
// a closed row, ")".
func (r signature) callAt(text []byte, p int) bool {
	at := backSpace(text, p) - len(r.fn)
	if at < 0 || !hasFoldAt(text, at, r.fn) || at > 0 && isIdentByte(text[at-1]) {
		return false
	}
	end, ok, _ := r.walk(text, skipSpace(text, p+1), 0, nil)
	return ok && (!r.closed || hasAt(text, skipSpace(text, end), ")"))
}

// pathAt reports whether the row's path starts at text[j].
func (r signature) pathAt(text []byte, j int) bool {
	_, ok, _ := r.walk(text, j, 0, nil)
	return ok
}

// walk reports whether the row's path from name from on starts at
// text[j], which follows name from-1 and its brackets, and where it ends;
// unless ends is nil, it appends to it the offset past each name before
// the last that it matches. Each name after the first follows "." or sits in index syntax,
// "['name']", with blanks around "." and inside "[ ]" as the lexer skips
// them, never inside the quotes. The last name is a prefix, as an exact
// row was, so in an open row its index form needs no closing "']".
func (r signature) walk(text []byte, j, from int, ends []int) (int, bool, []int) {
	last := len(r.path) - 1
	for k := from; k <= last; k++ {
		index := false
		if k > 0 {
			if j, index = r.separator(text, j); j < 0 {
				return j, false, ends
			}
		}
		if !hasFoldAt(text, j, r.path[k]) {
			return j, false, ends
		}
		j += len(r.path[k])
		if index && (k < last || r.closed) {
			if j = closeIndex(text, j); j < 0 {
				return j, false, ends
			}
		}
		if k < last && ends != nil {
			ends = append(ends, j)
		}
	}
	return j, true, ends
}

// separator reads what comes between two names: "." or "['", with blanks
// around them, and returns the offset of the next name (or -1) and
// whether it sits in index syntax.
func (r signature) separator(text []byte, j int) (int, bool) {
	j = skipSpace(text, j)
	switch {
	case hasAt(text, j, "."):
		return skipSpace(text, j+1), false
	case hasAt(text, j, "["):
		if j = skipSpace(text, j+1); hasAt(text, j, "'") {
			return j + 1, true
		}
	}
	return -1, false
}

// closeIndex reads the "'", blanks and "]" that close an index name at
// text[j] and returns the offset past them, or -1.
func closeIndex(text []byte, j int) int {
	if !hasAt(text, j, "'") {
		return -1
	}
	if j = skipSpace(text, j+1); !hasAt(text, j, "]") {
		return -1
	}
	return j + 1
}

// skipSpace returns the offset of the first byte at or after j that is
// not whitespace to the expression lexer. The runner's lexer skips every
// character .NET's char.IsWhiteSpace accepts (#624 A2), so besides ASCII
// blanks and line breaks this skips the UTF-8 forms of isWideSpace.
func skipSpace(text []byte, j int) int {
	for j < len(text) {
		if c := text[j]; c < utf8.RuneSelf {
			if !isExprSpace(c) {
				return j
			}
			j++
			continue
		}
		r, n := utf8.DecodeRune(text[j:])
		if !isWideSpace(r) {
			return j
		}
		j += n
	}
	return j
}

// backSpace returns the offset where the whitespace run that ends at j
// starts: skipSpace read backwards.
func backSpace(text []byte, j int) int {
	for j > 0 {
		if c := text[j-1]; c < utf8.RuneSelf {
			if !isExprSpace(c) {
				return j
			}
			j--
			continue
		}
		r, n := utf8.DecodeLastRune(text[:j])
		if !isWideSpace(r) {
			return j
		}
		j -= n
	}
	return j
}

func isExprSpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\v' || c == '\f'
}

// isWideSpace reports whether r is one of the non-ASCII characters
// .NET's char.IsWhiteSpace accepts: U+0085, U+00A0, U+1680, U+2000 to
// U+200A, U+2028, U+2029, U+202F, U+205F and U+3000. A cut or invalid
// UTF-8 form decodes as utf8.RuneError and is none of them.
func isWideSpace(r rune) bool {
	switch r {
	case 0x85, 0xa0, 0x1680, 0x2028, 0x2029, 0x202f, 0x205f, 0x3000:
		return true
	}
	return r >= 0x2000 && r <= 0x200a
}

func hasAt(text []byte, j int, s string) bool {
	return j <= len(text) && bytes.HasPrefix(text[j:], []byte(s))
}

// hasFoldAt reports whether text[j:] starts with name, a lowercase ASCII
// name, in any ASCII letter case. Non-ASCII bytes never fold: a property
// name in dot syntax is ASCII only.
func hasFoldAt(text []byte, j int, name []byte) bool {
	if len(text)-j < len(name) {
		return false
	}
	for i, c := range name {
		if lowerASCII(text[j+i]) != c {
			return false
		}
	}
	return true
}

func lowerASCII(b byte) byte {
	if b >= 'A' && b <= 'Z' {
		return b + 'a' - 'A'
	}
	return b
}
