package discover

import (
	"bytes"
	"fmt"
	"strings"
)

// exprOpen starts a GitHub Actions expression. A row that starts with it
// is an expression row (#585): the Actions evaluator ignores blanks after
// "${{" and reads context and property names case-insensitively, so the
// row matches the way the runner reads it, not byte for byte.
const exprOpen = "${{"

// parseExprPath reads the rest of an expression row after "${{" and any
// blanks: lowercase property names joined by ".", where only the last
// may be empty (the row then asks for any further property).
func parseExprPath(rest string) ([][]byte, error) {
	rest = strings.TrimLeft(rest, " ")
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

func isExprNameByte(c byte) bool {
	return c == '_' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9'
}

// exprLines appends the hits of every expression row in one forward
// search for "${{": at each occurrence the blank run after it is skipped
// once and each row compares at most its own path, so the work is linear
// in the file size times the number of rows, whatever the file holds.
// Like signature.lines, a row stops one hit past the cap and hits a line
// once.
func exprLines(rows []signature, text []byte, hits []hit) []hit {
	if len(rows) == 0 {
		return hits
	}
	lastLine := make([]uint32, len(rows))
	found := make([]int, len(rows))
	line, counted := uint32(1), 0
	for from := 0; from < len(text); {
		i := bytes.Index(text[from:], []byte(exprOpen))
		if i < 0 {
			return hits
		}
		at := from + i
		line += uint32(bytes.Count(text[counted:at], []byte{'\n'})) //nolint:gosec // G115: at most redact.MaxFileBytes lines
		counted = at
		j := skipSpace(text, at+len(exprOpen))
		if j >= len(text) || !isExprNameByte(lowerASCII(text[j])) {
			from = at + 1
			continue
		}
		for k, r := range rows {
			if lastLine[k] == line || found[k] > MaxTripwireHits || !r.pathAt(text, j) {
				continue
			}
			hits = append(hits, hit{line: line, kind: r.kind})
			lastLine[k] = line
			found[k]++
		}
		from = at + 1
	}
	return hits
}

// exprAt reports whether the row's path follows text[j], the byte after
// "${{", past any blanks.
func (r signature) exprAt(text []byte, j int) bool {
	return r.pathAt(text, skipSpace(text, j))
}

// pathAt reports whether the row's path starts at text[j]. Each name
// after the first follows "." or sits in index syntax, "['name']"; the
// last name is a prefix, as an exact row was, so its index form needs no
// closing "']". It reads at most the path's length plus its brackets.
func (r signature) pathAt(text []byte, j int) bool {
	last := len(r.path) - 1
	for k, name := range r.path {
		index := false
		if k > 0 {
			switch {
			case hasAt(text, j, "."):
				j++
			case hasAt(text, j, "['"):
				j, index = j+2, true
			default:
				return false
			}
		}
		if !hasFoldAt(text, j, name) {
			return false
		}
		j += len(name)
		if index && k < last {
			if !hasAt(text, j, "']") {
				return false
			}
			j += 2
		}
	}
	return true
}

// skipSpace returns the offset of the first byte at or after j that is
// not whitespace to the expression lexer, line breaks included.
func skipSpace(text []byte, j int) int {
	for j < len(text) && isExprSpace(text[j]) {
		j++
	}
	return j
}

func isExprSpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\v' || c == '\f'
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
