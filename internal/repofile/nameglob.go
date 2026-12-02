package repofile

import (
	"path"
	"strings"
	"sync"
)

// nameGlob matches one pattern name, in gitGlob's path.Match form, against
// one path name. path.Match rescans a wildcard name at every position of
// the path name and reads each bracket class whole each time, so 255-byte
// names against 4 KiB of classes cost milliseconds per entry (#388). A
// name of ASCII bytes is matched instead by a bit-parallel automaton
// (Shift-And) built once per pattern name: one pass over the name, one
// table row of (tokens+1)/64+1 words per byte, whatever a class holds. On
// such names path.Match and the automaton agree (FuzzNameGlobMatchesPath);
// any other name keeps path.Match, which reads runes.
type nameGlob struct {
	pattern string
	literal bool // no *, ? or [: path.Match compares bytes
	once    sync.Once
	auto    *globAutomaton // built on the first ASCII name, so a parsed file past the caps costs no tables
}

// newNameGlob is the matcher of a pattern name.
func newNameGlob(pattern string) *nameGlob {
	return &nameGlob{pattern: pattern, literal: !strings.ContainsAny(pattern, "*?[")}
}

// match reports whether the pattern name matches name, as path.Match does.
func (g *nameGlob) match(name string) bool {
	if g.literal {
		return g.pattern == name
	}
	if !plainASCII(name) {
		ok, _ := path.Match(g.pattern, name)
		return ok
	}
	g.once.Do(func() { g.auto = compileGlob(g.pattern) })
	return g.auto.match(name)
}

// plainASCII reports whether every byte of name is ASCII and none is "/",
// where a rune is a byte and path.Match reads no separator.
func plainASCII(name string) bool {
	for i := 0; i < len(name); i++ {
		if name[i] >= asciiSize || name[i] == '/' {
			return false
		}
	}
	return true
}

const asciiSize = 128

// globAutomaton is a pattern name as a Shift-And automaton. State bit i
// means the name read so far matches the first i tokens; bit last, the
// token count, accepts.
type globAutomaton struct {
	words int
	last  int
	star  []uint64 // bits of the "*" tokens
	takes []uint64 // asciiSize rows of words: bit i when token i, not a "*", takes the byte
}

func compileGlob(pattern string) *globAutomaton {
	tokens := globTokens(pattern)
	a := &globAutomaton{words: len(tokens)/64 + 1, last: len(tokens)}
	a.star = make([]uint64, a.words)
	a.takes = make([]uint64, asciiSize*a.words)
	for i, t := range tokens {
		if t.star {
			setBit(a.star, i)
			continue
		}
		for c := range asciiSize {
			if t.set[c/64]>>(c%64)&1 == 1 {
				setBit(a.takes[c*a.words:], i)
			}
		}
	}
	return a
}

func setBit(words []uint64, i int) { words[i/64] |= 1 << (i % 64) }

// match runs the automaton over name, whose bytes are all ASCII.
func (a *globAutomaton) match(name string) bool {
	var buf [8]uint64
	state := buf[:0]
	if a.words > len(buf) {
		state = make([]uint64, a.words)
	}
	state = state[:a.words]
	state[0] = 1
	a.closure(state)
	for i := 0; i < len(name); i++ {
		if !a.step(state, a.takes[int(name[i])*a.words:]) {
			return false
		}
	}
	return state[a.last/64]>>(a.last%64)&1 == 1
}

// step reads one byte whose row is takes: a "*" keeps its state, a token
// that takes the byte moves on. It reports whether any state is left.
func (a *globAutomaton) step(state, takes []uint64) bool {
	var carry, alive uint64
	for w := range state {
		moved := state[w] & takes[w]
		state[w] = moved<<1 | carry | state[w]&a.star[w]
		carry = moved >> 63
		alive |= state[w]
	}
	a.closure(state)
	return alive != 0
}

// closure lets each "*" match no byte. globTokens folds a run of "*", so
// no "*" follows another and one pass is enough.
func (a *globAutomaton) closure(state []uint64) {
	var carry uint64
	for w := range state {
		s := state[w] & a.star[w]
		state[w] |= s<<1 | carry
		carry = s >> 63
	}
}

// globToken is one "*", or the ASCII bytes one other token takes.
type globToken struct {
	star bool
	set  [2]uint64
}

// globTokens reads a pattern name in gitGlob's output grammar: printable
// literals, "*", "?" and classes "[...]" or "[^...]" of single bytes and
// ranges "a-z".
func globTokens(pattern string) []globToken {
	var tokens []globToken
	for i := 0; i < len(pattern); i++ {
		var t globToken
		switch pattern[i] {
		case '*':
			if len(tokens) > 0 && tokens[len(tokens)-1].star {
				continue // "**" within a name is "*" to path.Match
			}
			t.star = true
		case '?':
			t.set = [2]uint64{^uint64(0), ^uint64(0)}
		case '[':
			end := i + strings.IndexByte(pattern[i:], ']')
			t.set = classSet(pattern[i+1 : end])
			i = end
		default:
			t.set = byteSet(pattern[i], pattern[i])
		}
		tokens = append(tokens, t)
	}
	return tokens
}

// classSet is the ASCII bytes a class body takes, read as path.Match
// reads it: a leading "^" negates, "x-y" is a range.
func classSet(body string) [2]uint64 {
	negate := strings.HasPrefix(body, "^")
	body = strings.TrimPrefix(body, "^")
	var set [2]uint64
	for p := 0; p < len(body); p++ {
		lo, hi := body[p], body[p]
		if p+2 < len(body) && body[p+1] == '-' {
			hi = body[p+2]
			p += 2
		}
		r := byteSet(lo, hi)
		set[0], set[1] = set[0]|r[0], set[1]|r[1]
	}
	if negate {
		set[0], set[1] = ^set[0], ^set[1]
	}
	return set
}

// byteSet is the ASCII bytes lo to hi.
func byteSet(lo, hi byte) [2]uint64 {
	var set [2]uint64
	for c := int(lo); c <= int(hi) && c < asciiSize; c++ {
		set[c/64] |= 1 << (c % 64)
	}
	return set
}
