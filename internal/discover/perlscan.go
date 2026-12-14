package discover

import (
	"slices"
	"strings"
)

// Bounds of the Perl line scanner (#594). Past any of them the scanner
// stops tracking the file and no later line of it is a declaration.
const (
	maxPerlStates    = 16  // readings carried from one line to the next
	maxPerlFork      = 32  // readings one step may return
	maxPerlHeredocs  = 16  // heredocs pending at once
	maxPerlDocBytes  = 256 // bytes of one heredoc terminator
	perlStepsPerByte = 8   // work on one line, over all its readings
	perlStepsPerLine = 256
)

// plMode is where a reading of the file stands.
type plMode uint8

const (
	plCode     plMode = iota
	plDelim           // a quote-like operator waits for its delimiter
	plBody            // inside a string, regex, q{}, prototype or attribute
	plSub             // after "sub": a name or a prototype may follow
	plSubNamed        // after "sub NAME": a prototype may follow
)

// plAfter is what perl expects after the last code token.
type plAfter uint8

const (
	plTerm      plAfter = iota // a term: "/" opens a regex
	plValue                    // an operator: "/" divides
	plWord                     // either: a bareword or "}" came last
	plArrow                    // a method name or a postfix dereference
	plBlock                    // a term after a "{" that opens a block or hash
	plSubscript                // a term after a "{" that opens a subscript
	plColon                    // a term or an attribute after ":"
	plStatement                // a term at a statement start, after ";" or at the top
)

// Body kinds, by what follows the closing delimiter.
const (
	plPlain byte = 0   // a string: nothing
	plRegex byte = 'm' // m, qr, s and "/": every word byte is a modifier
	plTrans byte = 't' // tr and y: only c, d, s and r are modifiers
	plProto byte = 'p' // a prototype or attribute: a term follows
)

// plState is one reading of a file at a line boundary or inside a line.
// It is comparable, so equal readings merge.
type plState struct {
	mode        plMode
	after       plAfter
	open, close byte  // plBody: open is 0 unless the delimiters nest
	kind        byte  // plBody: plPlain, plRegex, plTrans or plProto
	parts       uint8 // plBody, plDelim: bodies still to read (s, tr, y)
	blank       bool  // plDelim: a blank came, so "#" opens a comment
	interp      bool  // plBody, plDelim: perl may run code in the body (#613 A1)
	pod, inDoc  bool  // inside POD; inside heredoc bodies
	depth       int32 // plBody: nesting of open
	docs        string
}

type plThread struct {
	st  plState
	pos int
}

// perlScanner carries Perl string, quote-like, heredoc and POD state
// from line to line, so that a line counts as code only when every
// reading of the lines above leaves perl outside every such construct at
// its start (#594). Where perl's lexer depends on what it expects next
// or on its version, the scanner follows every choice and a line counts
// only when all of them agree. It fails closed: past a bound, or on a
// construct it does not track (format, __END__, a non-ASCII delimiter),
// no later line is code.
type perlScanner struct {
	states  []plState
	unknown bool
	started bool // past the first line
	steps   int
	// Buffers reused from line to line.
	lexBuf, endBuf []plState
	queue, nextBuf []plThread
	seen           plSet[plThread]
	unique         plSet[plState]
}

func newPerlScanner() *perlScanner {
	return &perlScanner{states: []plState{{after: plStatement}}}
}

// next reports whether every reading starts line in code, outside any
// string, regex, quote-like body, heredoc or POD, then moves past it.
func (p *perlScanner) next(line string) bool {
	if p.unknown {
		return false
	}
	if !p.started { // perl drops a UTF-8 BOM before the first line (#630 A1)
		p.started = true
		line = strings.TrimPrefix(line, utf8BOM)
	}
	code := true
	lex, ends := p.lexBuf[:0], p.endBuf[:0]
	for _, st := range p.states {
		code = code && st.mode == plCode && !st.pod && !st.inDoc
		if st.inDoc && holdsHeredoc(line) { // a heredoc nested in a body (#613 A1)
			p.unknown = true
			return code
		}
		lex, ends = lineStart(st, line, lex, ends)
	}
	ends, ok := p.lex(lex, line, ends)
	p.lexBuf, p.endBuf = lex, ends
	p.unique.reset()
	for _, st := range ends {
		p.unique.add(st)
	}
	p.states = p.unique.list
	p.unknown = !ok || len(p.states) > maxPerlStates
	return code
}

// lineStart reads the start of line: a heredoc body or POD line is not
// lexed; a line opening with "=word" may start POD. "=cut" starts POD
// too where no POD is open: perl 5.38 only looks for "=cut" on the lines
// after the one that opened it (#614).
func lineStart(st plState, line string, lex, skip []plState) ([]plState, []plState) {
	switch {
	case st.inDoc:
		return lex, heredocLine(st, line, skip)
	case st.pod:
		st.pod = !podCut(line)
		return lex, append(skip, st)
	case st.mode != plBody && len(line) > 1 && line[0] == '=' && isAlpha(line[1]): // perl skips POD between tokens
		pod := st
		pod.pod = true
		skip = append(skip, pod)
		if st.mode == plCode && st.after == plStatement {
			return lex, skip // where a statement starts, perl always reads POD
		}
	}
	return append(lex, st), skip
}

// heredocLine ends the current heredoc body when line is its terminator.
// A terminator followed by "\r" ends it only where perl strips "\r", so
// both readings go on.
func heredocLine(st plState, line string, skip []plState) []plState {
	entry, rest, _ := strings.Cut(st.docs, "\n")
	name, body := entry[1:], line
	if entry[0] == '~' {
		body = strings.TrimLeft(line, " \t")
	}
	done := st
	done.docs, done.inDoc = rest, rest != ""
	switch {
	case body == name:
		return append(skip, done)
	case strings.TrimSuffix(body, "\r") == name:
		return append(skip, st, done)
	}
	return append(skip, st)
}

// podCut reports a "=cut" line, which ends POD.
func podCut(line string) bool {
	return strings.HasPrefix(line, "=cut") && (len(line) == 4 || !isAlpha(line[4]))
}

// lex runs every reading over line and appends where each ends to ends.
// Readings run in order of position, so those that reach the same place
// in the same state merge while the set of states at one place stays
// small (#613 A2); the work is capped at perlStepsPerByte per byte, so
// a line costs linear time whatever its content.
func (p *perlScanner) lex(starts []plState, line string, ends []plState) ([]plState, bool) {
	budget := perlStepsPerByte*len(line) + perlStepsPerLine
	queue, next := p.queue[:0], p.nextBuf
	for _, st := range starts {
		queue = pushThread(queue, plThread{st, 0})
	}
	defer func() { p.queue, p.nextBuf = queue, next }()
	p.seen.reset()
	seenPos := 0
	globs := globEnds(line)
	for len(queue) > 0 {
		var t plThread
		t, queue = popThread(queue)
		if t.pos >= len(line) {
			ends = append(ends, lineEnd(t.st))
			continue
		}
		if t.pos != seenPos {
			p.seen.reset()
			seenPos = t.pos
		}
		if !p.seen.add(t) {
			continue
		}
		var ok bool
		if next, ok = step(t, line, globs, next[:0]); !ok || len(next) > maxPerlFork {
			return nil, false
		}
		cost := stepCost(t.pos, len(t.st.docs), next)
		budget -= cost
		p.steps += cost
		if budget < 0 {
			return nil, false
		}
		for _, n := range next {
			queue = pushThread(queue, n)
		}
	}
	return ends, true
}

// pushThread adds t to the min-heap h ordered by position.
func pushThread(h []plThread, t plThread) []plThread {
	h = append(h, t)
	for i := len(h) - 1; i > 0; {
		parent := (i - 1) / 2
		if h[parent].pos <= h[i].pos {
			break
		}
		h[parent], h[i] = h[i], h[parent]
		i = parent
	}
	return h
}

// popThread removes the reading with the lowest position from h.
func popThread(h []plThread) (plThread, []plThread) {
	t, last := h[0], len(h)-1
	h[0] = h[last]
	h = h[:last]
	for i := 0; ; {
		small, l, r := i, 2*i+1, 2*i+2
		if l < len(h) && h[l].pos < h[small].pos {
			small = l
		}
		if r < len(h) && h[r].pos < h[small].pos {
			small = r
		}
		if small == i {
			return t, h
		}
		h[i], h[small] = h[small], h[i]
		i = small
	}
}

// stepCost is the work of one step from pos: the bytes it scanned, to
// the farthest reading it returned, plus, per reading, one and the
// heredoc queue it carries, which every merge hashes and compares
// (#613 A2).
func stepCost(pos, docs int, next []plThread) int {
	far := pos
	for _, n := range next {
		far = max(far, n.pos)
	}
	return far - pos + len(next)*(1+docs)
}

// lineEnd applies the newline: a blank before a delimiter, and the
// heredoc bodies the line announced start on the next line.
func lineEnd(st plState) plState {
	if st.mode == plDelim {
		st.blank = true
	}
	if st.docs != "" {
		st.inDoc = true
	}
	return st
}

// plSet is a set that keeps insertion order: a slice while small, as
// most lines have few readings, and a map past plSetSlice members.
type plSet[T comparable] struct {
	list []T
	m    map[T]bool // kept across resets; used past plSetSlice members
}

const plSetSlice = 16

func (s *plSet[T]) reset() {
	if len(s.list) > plSetSlice {
		clear(s.m)
	}
	s.list = s.list[:0]
}

// add reports whether v is new.
func (s *plSet[T]) add(v T) bool {
	big := len(s.list) > plSetSlice
	if big && s.m[v] || !big && slices.Contains(s.list, v) {
		return false
	}
	s.list = append(s.list, v)
	switch {
	case big:
		s.m[v] = true
	case len(s.list) > plSetSlice:
		if s.m == nil {
			s.m = map[T]bool{}
		}
		for _, x := range s.list {
			s.m[x] = true
		}
	}
	return true
}

// step moves one reading forward by one token, or by one body up to its
// closing delimiter, and appends each way perl may read it to out. It
// reports false on a construct the scanner does not track.
func step(t plThread, line string, globs []int32, out []plThread) ([]plThread, bool) {
	switch t.st.mode {
	case plBody:
		n, ok := bodyStep(t, line)
		return append(out, n), ok
	case plDelim:
		return delimStep(t, line, out)
	case plSub, plSubNamed:
		return subStep(t, line, out), true
	}
	return codeStep(t, line, globs, out)
}

func isPerlBlank(c byte) bool { return c == ' ' || c == '\t' || c == '\r' || c == '\f' || c == '\v' }

func isPerlIdentStart(c byte) bool { return c == '_' || isAlpha(c) || c >= 0x80 }

func isPerlWordByte(c byte) bool { return isIdentByte(c) || c >= 0x80 }

func isAlpha(c byte) bool { return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' }

func skipPerlBlanks(line string, i int) int {
	for i < len(line) && isPerlBlank(line[i]) {
		i++
	}
	return i
}
