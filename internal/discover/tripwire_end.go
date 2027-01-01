package discover

import "bytes"

// emptyCall is what a row asks of a call that closes with no argument.
type emptyCall int

const (
	emptyAny     emptyCall = iota // not read: the row matches any call
	emptyNever                    // "(+": no match
	emptyChained                  // "().": only an empty call, and its chain must go on (chainGoesOn)
	emptyUsed                     // "()!;": only an empty call that is no whole statement (bareStatement)
)

// callSuffixes are the endings that set emptyCall. Each follows an
// identifier byte.
var callSuffixes = []struct {
	suffix string
	empty  emptyCall
}{{"(+", emptyNever}, {"().", emptyChained}, {"()!;", emptyUsed}}

// admits reports whether the call that starts at text[at] and whose "("
// ends just before text[j] satisfies e. An empty list passes no value, but
// the receiver may hold one: "q.find().filter(f)" and Python's
// "path.open()" are sinks (#826). Each whitespace run is read once, so the
// search stays linear.
func (e emptyCall) admits(text []byte, at, j int) bool {
	if e == emptyAny {
		return true
	}
	j = skipBlanks(text, j)
	empty := nextIs(text, j, ')')
	if e == emptyNever || !empty {
		return (e == emptyNever) != empty
	}
	j = skipSpace(text, j+1)
	if e == emptyChained {
		return chainGoesOn(text, j)
	}
	return !nextIs(text, j, ';') || !startsStatement(text, at)
}

// chainGoesOn reports whether text[j:] calls a member of the result: ".",
// "?." or "!!.". A comment or Python's "\" line end may hide one below it,
// so they count too.
func chainGoesOn(text []byte, j int) bool {
	if j >= len(text) {
		return false
	}
	switch text[j] {
	case '.', '/', '#', '\\':
		return true
	case '?', '!':
		return nextIs(text, j+1, '.') || nextIs(text, j+1, '!')
	}
	return false
}

// startsStatement reports whether only a plain receiver ("this.data", "$a->b")
// stands between text[at] and the end of the statement or block before
// it, so that with a ";" after the call nothing reads the result. In doubt
// (a comment, a ")" or "=" before it) it is false and the call stays a hit.
func startsStatement(text []byte, at int) bool {
	joiners := []byte(".")
	if text[at] != '.' { // "->open()" and "::open()"
		joiners = []byte(".$->:")
	}
	for at > 0 && (isIdentByte(text[at-1]) || bytes.IndexByte(joiners, text[at-1]) >= 0) {
		at--
	}
	at = backSpace(text, at)
	return at == 0 || bytes.IndexByte([]byte(";{}"), text[at-1]) >= 0
}

// maxNameTail bounds how far a longer type name reads its line, which
// every match on the line reads again. A longer rest is a match.
const maxNameTail = 256

// nameEnds reports whether the type name that ends just before text[j] is
// the whole identifier, or the start of a longer one whose line may make
// or set up a request (#826): after it the line calls, sets or reads
// something, or the next line goes on from it ("HttpClients" above
// ".custom()"). A line that only names the type, such as
// "class HttpClientHolder {", "HttpClientHolder h;" or "HttpClientHolder.class",
// is no match.
func nameEnds(text []byte, j int) bool {
	end := min(len(text), j+maxNameTail)
	if j == end || !isIdentByte(text[j]) {
		return true
	}
	for ; j < end; j++ {
		switch text[j] {
		case '\n':
			j = skipSpace(text, j)
			return j < len(text) && bytes.IndexByte([]byte(".?!=:("), text[j]) >= 0
		case '(', '<', '=':
			return true
		case '{', '[':
			if holdsValue(text[:end], j+1) {
				return true
			}
		case ':':
			if nextIs(text, j+1, ':') {
				return true
			}
		case '.':
			if readsMember(text, j+1) {
				return true
			}
		}
	}
	return end < len(text)
}

// holdsValue reports whether the "{" or "[" that ends just before text[j]
// opens a literal or an index on its line ("HttpClientConfig{URL: u}"),
// not a body, an empty pair, a comment or a Javadoc tag.
func holdsValue(text []byte, j int) bool {
	j = skipBlanks(text, j)
	return j < len(text) && bytes.IndexByte([]byte("\r\n}]/#@"), text[j]) < 0
}

// readsMember reports whether a member other than Java's "class" literal
// starts at text[j], after a ".".
func readsMember(text []byte, j int) bool {
	end := j
	for end < len(text) && end-j <= len("class") && isIdentByte(text[end]) {
		end++
	}
	return end > j && string(text[j:end]) != "class"
}

func nextIs(text []byte, j int, c byte) bool {
	return j < len(text) && text[j] == c
}
