package discover

// maxPlainArgBytes bounds how far a "(?" row reads its first argument, so
// a line of repeated occurrences, each re-read from the next one, stays
// linear in the file size (BenchmarkTripwire "plain_args"). A literal
// longer than this before its "+" is not a hit: discovery still sees it.
const maxPlainArgBytes = 256

// plainArg reports whether the first argument at text[j:] is a plain-SQL
// string rather than a type-safe builder expression (#665): a lowercase
// bare name that ends the argument or is concatenated ("sql", "q + x"), a
// double-quoted literal followed by "+" ("\"a = \" + x"), or a literal
// that interpolates ("\"a = $x\"", "\"a = ${x}\""). A typed call such as
// condition(T.ID.eq(x)), field(name("a")) or fetch(USERS) starts with an
// upper-case name or is followed by ".", "(" or "::", so it is no hit,
// and neither is a constant literal ("\"a = 1\"").
func plainArg(text []byte, j int) bool {
	end := min(len(text), j+maxPlainArgBytes)
	j = skipBlanks(text[:end], j)
	if j >= end {
		return false
	}
	switch c := text[j]; {
	case c == '"':
		return literalIsBuilt(text[:end], j+1)
	case c == '_' || c >= 'a' && c <= 'z':
		for j < end && isIdentByte(text[j]) {
			j++
		}
		j = skipBlanks(text[:end], j)
		return j < end && (text[j] == ')' || text[j] == ',' || text[j] == '+')
	}
	return false
}

// literalIsBuilt reads a double-quoted literal from its first content
// byte at text[j:] and reports whether it interpolates a value or is
// followed by "+". A literal that does not close within text is no hit.
func literalIsBuilt(text []byte, j int) bool {
	for ; j < len(text); j++ {
		switch text[j] {
		case '\\':
			j++
		case '\n':
			return false
		case '$':
			if j+1 < len(text) && (text[j+1] == '{' || text[j+1] == '_' || text[j+1] >= 'a' && text[j+1] <= 'z') {
				return true
			}
		case '"':
			k := skipBlanks(text, j+1)
			return k < len(text) && text[k] == '+'
		}
	}
	return false
}
