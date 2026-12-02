package repofile

import (
	"slices"
	"strings"
	"sync"
)

// globSet matches every wildcard pattern name of one GitIgnore (holding
// *, ? or [, in gitGlob's path.Match form) against a path name at once.
// path.Match rescans a wildcard name at every position of the path name,
// a bracket class whole each time, and even one pass per pattern costs
// the rule count x the name's bytes: 2,048 rules of "*z" cost milliseconds
// per 255-byte name (#388). The set is one bit-parallel automaton
// (Shift-And) over the patterns' tokens laid end to end, built on the
// first ASCII name: one pass over the name, units/64 words per byte,
// whatever the rule count or a class holds. On ASCII names it answers as
// path.Match (FuzzGlobSetMatchesPath); other names keep path.Match.
type globSet struct {
	patterns []string
	once     sync.Once
	words    int
	start    []uint64 // the first state of each pattern
	star     []uint64 // states of "*" tokens
	takes    []uint64 // asciiSize rows of words: states whose token, not a "*", takes the byte
	accept   []int    // accepting state of each pattern, by id
}

const asciiSize = 128

// add puts a wildcard pattern name in the set and returns its id.
func (s *globSet) add(pattern string) int {
	s.patterns = append(s.patterns, pattern)
	return len(s.patterns) - 1
}

// units is what a pass over one name byte costs: a state per pattern
// byte and one accepting state per pattern, rounded up to whole 64-bit
// words; 0 for no pattern. It bounds the automaton's states, since a
// token is at least one byte.
func (s *globSet) units() int {
	n := 0
	for _, p := range s.patterns {
		n += len(p) + 1
	}
	return (n + 63) / 64 * 64
}

// matches runs the set over name and returns its final states, or nil
// when name is not plain ASCII (the caller then uses path.Match).
func (s *globSet) matches(name string) []uint64 {
	if len(s.patterns) == 0 || !plainASCII(name) {
		return nil
	}
	s.once.Do(s.compile)
	state := slices.Clone(s.start)
	s.closure(state)
	if s.words == 1 {
		state[0] = s.runOneWord(state[0], name)
		return state
	}
	for i := 0; i < len(name); i++ {
		if !s.step(state, s.takes[int(name[i])*s.words:]) {
			break
		}
	}
	return state
}

// hit reports whether pattern id accepted in the final states.
func (s *globSet) hit(state []uint64, id int) bool {
	a := s.accept[id]
	return state[a/64]>>(a%64)&1 == 1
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

// compile lays the patterns' tokens end to end, each followed by its
// accepting state, which no token leaves, so no pattern runs into the
// next.
func (s *globSet) compile() {
	tokens := make([][]globToken, len(s.patterns))
	bits := 0
	for i, p := range s.patterns {
		tokens[i] = globTokens(p)
		bits += len(tokens[i]) + 1
	}
	s.words = bits/64 + 1
	s.start = make([]uint64, s.words)
	s.star = make([]uint64, s.words)
	s.takes = make([]uint64, asciiSize*s.words)
	s.accept = make([]int, len(s.patterns))
	off := 0
	for i, ts := range tokens {
		setBit(s.start, off)
		for j, t := range ts {
			s.addToken(off+j, t)
		}
		off += len(ts)
		s.accept[i] = off
		off++
	}
}

func (s *globSet) addToken(state int, t globToken) {
	if t.star {
		setBit(s.star, state)
		return
	}
	for c := range asciiSize {
		if t.set[c/64]>>(c%64)&1 == 1 {
			setBit(s.takes[c*s.words:], state)
		}
	}
}

func setBit(words []uint64, i int) { words[i/64] |= 1 << (i % 64) }

// step reads one byte whose row is takes: a "*" keeps its state, a token
// that takes the byte moves on, then each "*" reached may match no byte
// (closure, in the same pass). It reports whether any state is left.
func (s *globSet) step(state, takes []uint64) bool {
	takes, star := takes[:len(state)], s.star[:len(state)]
	var carry, skip, alive uint64
	for w, st := range state {
		moved := st & takes[w]
		st = moved<<1 | carry | st&star[w]
		carry = moved >> 63
		stars := st & star[w]
		st |= stars<<1 | skip
		skip = stars >> 63
		state[w] = st
		alive |= st
	}
	return alive != 0
}

// runOneWord is step over the whole name for a set of one word, the
// common case of a file with a few short wildcard names: with no carry
// between words and no call per byte, a chain of such files costs little
// each.
func (s *globSet) runOneWord(state uint64, name string) uint64 {
	star := s.star[0]
	for i := 0; i < len(name) && state != 0; i++ {
		state = (state&s.takes[name[i]])<<1 | state&star
		state |= (state & star) << 1
	}
	return state
}

// closure lets each "*" match no byte. globTokens folds a run of "*", so
// no "*" follows another and one pass is enough.
func (s *globSet) closure(state []uint64) {
	var carry uint64
	for w := range state {
		st := state[w] & s.star[w]
		state[w] |= st<<1 | carry
		carry = st >> 63
	}
}

// globToken is one "*", or the ASCII bytes one other token takes.
type globToken struct {
	star bool
	set  [2]uint64
}

// globTokens reads a pattern name in gitGlob's output grammar: printable
// literals, "*", "?" and classes "[...]" or "[^...]" of single bytes and
// ranges "a-z". A run of "*" is one, as path.Match reads it.
func globTokens(pattern string) []globToken {
	var tokens []globToken
	for i := 0; i < len(pattern); i++ {
		var t globToken
		switch pattern[i] {
		case '*':
			if len(tokens) > 0 && tokens[len(tokens)-1].star {
				continue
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
