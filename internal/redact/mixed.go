package redact

import "regexp"

// A concatenation can need both readings at once: "a\"b" + "C:\" + "…"
// holds an escaped quote in its first literal and a raw backslash in its
// second, so neither reading alone reaches the third (#556). The mixed
// reading takes each literal in turn, escaped when an operator or the end
// of the value follows it that way, else raw, and stops at the first
// literal that neither reading closes before an operator or the end.

var (
	// escapedAtRe and rawAtRe read one literal at the start of the text,
	// escaped and raw, and capture its content.
	escapedAtRe = regexp.MustCompile(`^(?:` + literalSource + `)`)
	rawAtRe     = regexp.MustCompile("^(?:`([^`\\r\\n]*)`|" + literalPrefix + "\"([^\"\\r\\n]*)\"|" + literalPrefix + "'([^'\\r\\n]*)')")
	// joinAtRe reads the operator between two literals.
	joinAtRe = regexp.MustCompile(`^[ \t]*` + concatOp + `[ \t]*`)
	// endAtRe reads what may end a value after its last literal.
	endAtRe = regexp.MustCompile(`^[ \t]*(?:[\r\n;,)\]}]|$)`)
)

// mixedLiterals returns the bounds, in text, of each literal of
// the concatenation that starts text, read the mixed way. Each literal is
// read at most twice and each read stops at its line's end or the next
// quote after it, so the cost is linear in the concatenation.
func mixedLiterals(text string) []literalAt {
	var out []literalAt
	for pos := 0; ; {
		content, end, ok := mixedLiteral(text[pos:])
		if !ok {
			return out
		}
		out = append(out, literalAt{pos, pos + end, pos + content[0], pos + content[1]})
		pos += end
		join := joinAtRe.FindStringIndex(text[pos:])
		if join == nil {
			return out
		}
		pos += join[1]
	}
}

// mixedLiteral reads the literal at the start of text, escaped when an
// operator or an end follows it that way, else raw when one follows it
// that way, and returns its content bounds and its end.
func mixedLiteral(text string) ([2]int, int, bool) {
	for _, re := range []*regexp.Regexp{escapedAtRe, rawAtRe} {
		m := re.FindStringSubmatchIndex(text)
		if m == nil {
			continue
		}
		rest := text[m[1]:]
		if joinAtRe.MatchString(rest) || endAtRe.MatchString(rest) {
			s, e := firstGroup(m)
			return [2]int{s, e}, m[1], true
		}
	}
	return [2]int{}, 0, false
}
