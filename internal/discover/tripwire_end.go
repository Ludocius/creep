package discover

// emptyCall is what a row asks of a call that closes with no argument.
type emptyCall int

const (
	emptyAny     emptyCall = iota // not read: the row matches any call
	emptyNever                    // "(+": no match
	emptyChained                  // "().": only an empty call, and its chain must go on (chainGoesOn)
	emptyUsed                     // "()!;": only an empty call, and ";" must not follow
)

// callSuffixes are the endings that set emptyCall. Each follows an
// identifier byte.
var callSuffixes = []struct {
	suffix string
	empty  emptyCall
}{{"(+", emptyNever}, {"().", emptyChained}, {"()!;", emptyUsed}}

// admits reports whether the call whose "(" ends just before text[j]
// satisfies e. An empty list passes no value, but the receiver may hold
// one: "q.find().filter(f)" and Python's "path.open()" are sinks (#826).
// Each whitespace run is read once, so the search stays linear.
func (e emptyCall) admits(text []byte, j int) bool {
	if e == emptyAny {
		return true
	}
	j = skipBlanks(text, j)
	empty := j < len(text) && text[j] == ')'
	if e == emptyNever || !empty {
		return (e == emptyNever) != empty
	}
	j = skipSpace(text, j+1)
	if e == emptyChained {
		return chainGoesOn(text, j)
	}
	return !nextIs(text, j, ';')
}

// chainGoesOn reports whether text[j:] calls a member of the result: "."
// or "?.". A comment or Python's "\" line end may hide one below it, so
// they count too.
func chainGoesOn(text []byte, j int) bool {
	if j >= len(text) {
		return false
	}
	switch text[j] {
	case '.', '/', '#', '\\':
		return true
	case '?':
		return nextIs(text, j+1, '.')
	}
	return false
}

// nameEnds reports whether the type name that ends just before text[j]
// is the whole identifier, or the start of a longer one that is called or
// has a member called on it (#826): "HttpClients.createDefault()",
// "HttpClientUtil::get" and "new RestTemplateBuilder()" may make or set up
// a request, while "HttpClientHolder x" and "HttpClientHolder.class" only
// name a type. A longer name holds no second match, since a row that
// starts with an identifier byte must not follow one, so each name is read
// once.
func nameEnds(text []byte, j int) bool {
	end := skipIdent(text, j)
	if end == j {
		return true
	}
	j = skipSpace(text, end)
	if j >= len(text) {
		return false
	}
	switch text[j] {
	case '(':
		return true
	case ':':
		return nextIs(text, j+1, ':')
	case '.':
		member := skipSpace(text, j+1)
		j = skipIdent(text, member)
		return j > member && nextIs(text, skipBlanks(text, j), '(')
	}
	return false
}

func skipIdent(text []byte, j int) int {
	for j < len(text) && isIdentByte(text[j]) {
		j++
	}
	return j
}

func nextIs(text []byte, j int, c byte) bool {
	return j < len(text) && text[j] == c
}
