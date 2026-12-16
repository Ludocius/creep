package redact

import (
	"regexp"
	"strings"
)

// patternDetector finds one kind of value with a regex written by this
// package (PII and credential shapes the gitleaks rules miss).
//
// valid, when set, rejects candidates whose checksum or structure is wrong,
// which keeps ordinary numbers and code in the input unmasked. when, when set,
// must match somewhere in the input before re runs: it is a cheap gate for
// detectors that only make sense in some context. skip, when set, rejects a
// match by the text before its value (a key that only looks like a
// credential). bare, when set, judges a value its regex's last group
// captured, an unquoted one, in place of valid (judgeBare). concat, when
// set, means the value is a concatenation of quoted literals (quotedValue):
// valid judges each literal's content and each one it accepts is masked.
// spare, when set, keeps a literal valid accepts when the concatenation
// holds two literals or more that are not blank: a part of prose or a URL
// (#547). A blank literal ("" + "<value>") joins nothing. judgeLast,
// when set, keeps spare off the last literal of each run of joined
// literals: it keeps valid's verdict, as v0.9.0's subscript and
// comparison detectors judged it ("team-" + "<passphrase>", v0.10.0
// release pentest P1). alone, when
// set, keeps a literal valid accepts when no other literal joins it,
// unless alone accepts it too (#612). part, when set, splits a quoted
// value into the parts it returns: valid judges each, and only the parts
// it accepts are masked.
type patternDetector struct {
	label     string
	re        *regexp.Regexp
	valid     func(string) bool
	when      *regexp.Regexp
	skip      func(match string) bool
	bare      func(key, value, after string) bareVerdict
	concat    bool
	spare     func(literal string) bool
	judgeLast bool
	alone     func(literal string) bool
	part      func(value string) [][2]int
}

// applies reports whether the context gate, if any, matches text.
func (d patternDetector) applies(text string) bool {
	return d.when == nil || d.when.MatchString(text)
}

// scan returns the spans of valid values, ignoring the context gate: the
// first group that matched, so a pattern can offer quoted and unquoted
// alternatives. Patterns may start with one boundary character; scan pads
// the text with newlines so boundaries also hold at both ends. Each search
// restarts at the end of the previous value, so its trailing boundary
// character can lead the next match ("a@b.io,c@d.io"); every step advances,
// so the scan stays linear, and the literals after a kept bare value are
// read once per line however many values the line holds (tail).
func (d patternDetector) scan(text string) []span {
	padded := "\n" + text + "\n"
	var out []span
	tail, rawTail := 0, 0
	for pos := 0; pos < len(padded); {
		m := d.re.FindStringSubmatchIndex(padded[pos:])
		if m == nil {
			break
		}
		start, end := firstGroup(m)
		next := pos + max(end, m[0]+1)
		key := padded[pos+m[0] : pos+start]
		keyFrom := nameStart(padded, pos+m[0])
		bare := d.bare != nil && m[len(m)-2] >= 0
		start, end, pos = pos+start, pos+end, next
		switch {
		case start == end || (d.skip != nil && d.skip(key)):
		case d.part != nil:
			out = append(out, d.parts(d.part, padded, start, end)...)
		case bare:
			out, tail = d.judge(out, padded, key, start, end, tail)
		case d.concat:
			c := d.underKey(padded[keyFrom:start])
			out = append(out, c.literals(literalRe, padded, start, end)...)
			out, rawTail = c.rawLiterals(out, padded, start, end, rawTail)
		case d.valid == nil || d.valid(padded[start:end]):
			out = append(out, span{start: start - 1, end: end - 1, label: d.label})
		}
	}
	return out
}

// underKey returns d without its spare unless prefix, the text before the
// value from the start of its name, is a textKey (#683): under a key that
// names a credential every joined literal keeps valid's verdict.
func (d patternDetector) underKey(prefix string) patternDetector {
	if d.spare != nil && !textKey(prefix) {
		d.spare = nil
	}
	return d
}

// judge applies bare to the unquoted value padded[start:end]: it masks the
// value, keeps it, or keeps it and masks the literals after it on its line
// that tail has not read yet. It returns the spans and how far the
// literals have been read.
func (d patternDetector) judge(out []span, padded, key string, start, end, tail int) ([]span, int) {
	after := padded[end:min(end+closeWindow, len(padded))]
	if nl := strings.IndexByte(after, '\n'); nl >= 0 {
		after = after[:nl]
	}
	verdict := d.bare(key, padded[start:end], after)
	switch {
	case verdict == maskValue && end < tail:
		return append(out, span{start: start - 1, end: end - 1, label: d.label}), tail
	case verdict == maskValue:
		// The bare value may be only a prefix of the secret: b"..",
		// []byte(".."), ("..") or PREFIX + "..". The literals after it on
		// its line are masked too (v0.2 release pentest).
		out = append(out, span{start: start - 1, end: end - 1, label: d.label})
		literals, lineEnd := tailLiterals(padded, end, d.label)
		return append(out, literals...), lineEnd
	case verdict == keepValue, end < tail:
		return out, tail
	case closesString(padded, start, end):
		return out, tail
	}
	from := end
	if verdict == keepLookup {
		from = skipLiteral(padded, end)
	}
	literals, lineEnd := tailLiterals(padded, max(from, tail), d.label)
	return append(out, literals...), lineEnd
}

// rawLiterals adds the literals of the concatenation at padded[start:]
// read with raw literals (rawLiteral), when padded[start:end] holds a
// backslash before a quote, and returns how far that reading has gone. A
// concatenation that starts inside one already read raw is not read again,
// so each concatenation is read raw once and the scan stays linear. The
// concatenation is also read the mixed way (mixedLiterals).
func (d patternDetector) rawLiterals(out []span, padded string, start, end, rawTail int) ([]span, int) {
	if start < rawTail || !rawMarkRe.MatchString(padded[start:end]) {
		return out, rawTail
	}
	mixed := mixedLiterals(padded[start:])
	out = append(out, d.judgeLiterals(padded, start, mixed)...)
	tail := start
	if len(mixed) > 0 {
		tail = start + mixed[len(mixed)-1].end
	}
	m := rawConcatRe.FindStringIndex(padded[start:])
	if m == nil {
		return out, max(rawTail, tail)
	}
	return append(out, d.literals(rawLiteralRe, padded, start, start+m[1])...), max(tail, start+m[1])
}

// literalAt is a literal of a concatenation: its bounds and its
// content's, relative to the concatenation's start.
type literalAt struct{ start, end, contentStart, contentEnd int }

// literals returns a span for each literal re finds in the concatenation
// padded[start:end] that judgeLiterals keeps.
func (d patternDetector) literals(re *regexp.Regexp, padded string, start, end int) []span {
	all := re.FindAllStringSubmatchIndex(padded[start:end], -1)
	lits := make([]literalAt, len(all))
	for i, m := range all {
		s, e := firstGroup(m)
		lits[i] = literalAt{m[0], m[1], s, e}
	}
	return d.judgeLiterals(padded, start, lits)
}

// judgeLiterals returns a span for each literal of lits, relative to
// padded[start:], whose content valid accepts and kept does not keep, in
// the unpadded text.
// A literal with an escaped quote also gets a span for each part around its
// escapes (escapedParts) that valid accepts: it lies inside the literal's
// mask, so the output is the same, but the token is remembered alone and
// masked where a later fragment holds it without its quotes
// (cfg['token'] = "\"<value>\"").
func (d patternDetector) judgeLiterals(padded string, start int, lits []literalAt) []span {
	var out []span
	var joined, last []bool
	if d.spare != nil || d.alone != nil {
		joined, last = joinedLiterals(padded[start:], lits)
	}
	for i, l := range lits {
		s, e := start+l.contentStart, start+l.contentEnd
		content := padded[s:e]
		if s == e || d.valid != nil && !d.valid(content) || d.kept(content, joined, last, i) {
			continue
		}
		out = append(out, span{start: s - 1, end: e - 1, label: d.label})
		if !rawMarkRe.MatchString(content) {
			continue
		}
		out = append(out, d.parts(escapedParts, padded, s, e)...)
	}
	return out
}

// kept reports whether spare keeps literal i, which a concatenation joins
// to another literal that is not blank (joinedLiterals) and which is not
// the last of its run under judgeLast, or alone rejects it, which nothing
// joins.
func (d patternDetector) kept(content string, joined, last []bool, i int) bool {
	switch {
	case joined == nil:
		return false
	case joined[i]:
		return d.spare != nil && (!d.judgeLast || !last[i]) && d.spare(content)
	}
	return d.alone != nil && !d.alone(content)
}

// parts returns a span for each part split returns of padded[start:end]
// that valid accepts, in the unpadded text.
func (d patternDetector) parts(split func(string) [][2]int, padded string, start, end int) []span {
	var out []span
	for _, p := range split(padded[start:end]) {
		s, e := start+p[0], start+p[1]
		if s < e && (d.valid == nil || d.valid(padded[s:e])) {
			out = append(out, span{start: s - 1, end: e - 1, label: d.label})
		}
	}
	return out
}

// firstGroup returns the bounds of the first group that took part in the
// match, else of the whole match.
func firstGroup(m []int) (int, int) {
	for g := 2; g+1 < len(m); g += 2 {
		if m[g] >= 0 {
			return m[g], m[g+1]
		}
	}
	return m[0], m[1]
}

// joinedLiterals reports, for each literal of lits in text, whether its
// run holds two literals or more that are not blank once their escapes and
// interpolations are removed: "\n" + "<value>" and "${x}" + "<value>" join
// nothing either (T5 on #591). A run is a chain of literals joined by
// concatenation operators; "&&", "??", "?:" and "or" put an alternative
// after a literal, not a part of it, so each side is a run of its own
// (auditor A1 on #604). last marks the last literal of each run that
// holds a letter or a digit, so a trailing "", "\n", "." or "-" does not
// hide it (auditor A4 on #672); in a run with none, the last one that is
// not blank.
func joinedLiterals(text string, lits []literalAt) (out, last []bool) {
	out, last = make([]bool, len(lits)), make([]bool, len(lits))
	for from := 0; from < len(lits); {
		to := from + 1
		for to < len(lits) && !alternativeRe.MatchString(text[lits[to-1].end:lits[to].start]) {
			to++
		}
		n, end, word := 0, from, -1
		for i := from; i < to; i++ {
			l := lits[i]
			content := shapeText(escapeRe.ReplaceAllString(text[l.contentStart:l.contentEnd], ""))
			if content != "" {
				n, end = n+1, i
			}
			if alnumRe.MatchString(content) {
				word = i
			}
		}
		for i := from; i < to; i++ {
			out[i] = n > 1
		}
		if word >= 0 {
			end = word
		}
		last[end] = true
		from = to
	}
	return out, last
}

// alnumRe finds a letter or a digit.
var alnumRe = regexp.MustCompile(`[\p{L}\p{N}]`)

// alternativeRe finds an operator that puts an alternative after a
// literal.
var alternativeRe = regexp.MustCompile(`(?i)&&|\?\?|\?:|\bor\b`)

// escapeRe finds an escape in a literal: hex, Unicode, octal, or a
// backslash and the character after it.
var escapeRe = regexp.MustCompile(`\\(?:x[0-9A-Fa-f]{2}|u[0-9A-Fa-f]{4}|U[0-9A-Fa-f]{8}|[0-7]{1,3}|.)`)
