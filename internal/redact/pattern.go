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
// (#547). A blank literal ("" + "<value>") joins nothing. part, when
// set, splits a quoted value into the parts it returns: valid judges each,
// and only the parts it accepts are masked.
type patternDetector struct {
	label  string
	re     *regexp.Regexp
	valid  func(string) bool
	when   *regexp.Regexp
	skip   func(match string) bool
	bare   func(key, value, after string) bareVerdict
	concat bool
	spare  func(literal string) bool
	part   func(value string) [][2]int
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
		bare := d.bare != nil && m[len(m)-2] >= 0
		start, end, pos = pos+start, pos+end, next
		switch {
		case start == end || (d.skip != nil && d.skip(key)):
		case d.part != nil:
			out = append(out, d.parts(d.part, padded, start, end)...)
		case bare:
			out, tail = d.judge(out, padded, key, start, end, tail)
		case d.concat:
			out = append(out, d.literals(literalRe, padded, start, end)...)
			out, rawTail = d.rawLiterals(out, padded, start, end, rawTail)
		case d.valid == nil || d.valid(padded[start:end]):
			out = append(out, span{start: start - 1, end: end - 1, label: d.label})
		}
	}
	return out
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
	out = append(out, d.contents(padded, start, mixed)...)
	tail := start
	if len(mixed) > 0 {
		tail = start + mixed[len(mixed)-1][1]
	}
	m := rawConcatRe.FindStringIndex(padded[start:])
	if m == nil {
		return out, max(rawTail, tail)
	}
	return append(out, d.literals(rawLiteralRe, padded, start, start+m[1])...), max(tail, start+m[1])
}

// contents returns a span for each literal content at bounds, relative to
// padded[start:], that valid accepts and spare, when the literals join two
// or more that are not blank, does not keep.
func (d patternDetector) contents(padded string, start int, bounds [][2]int) []span {
	filledCount := 0
	for _, b := range bounds {
		if shapeText(escapeRe.ReplaceAllString(padded[start+b[0]:start+b[1]], "")) != "" {
			filledCount++
		}
	}
	var out []span
	for _, b := range bounds {
		s, e := start+b[0], start+b[1]
		content := padded[s:e]
		if s == e || d.valid != nil && !d.valid(content) || d.spare != nil && filledCount > 1 && d.spare(content) {
			continue
		}
		out = append(out, span{start: s - 1, end: e - 1, label: d.label})
	}
	return out
}

// literals returns a span for each literal re finds in the concatenation
// padded[start:end] whose content valid accepts, in the unpadded text.
// A literal with an escaped quote also gets a span for each part around its
// escapes (escapedParts) that valid accepts: it lies inside the literal's
// mask, so the output is the same, but the token is remembered alone and
// masked where a later fragment holds it without its quotes
// (cfg['token'] = "\"<value>\"").
func (d patternDetector) literals(re *regexp.Regexp, padded string, start, end int) []span {
	var out []span
	all := re.FindAllStringSubmatchIndex(padded[start:end], -1)
	joined := d.spare != nil && filled(padded[start:end], all) > 1
	for _, m := range all {
		s, e := firstGroup(m)
		s, e = start+s, start+e
		content := padded[s:e]
		if s == e || d.valid != nil && !d.valid(content) || joined && d.spare(content) {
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

// filled counts the literals of matches in text whose content is not
// blank once its escapes and interpolations are removed: "\n" + "<value>"
// and "${x}" + "<value>" join nothing either (T5 on #591).
func filled(text string, matches [][]int) int {
	n := 0
	for _, m := range matches {
		if s, e := firstGroup(m); shapeText(escapeRe.ReplaceAllString(text[s:e], "")) != "" {
			n++
		}
	}
	return n
}

// escapeRe finds an escape in a literal: hex, Unicode, octal, or a
// backslash and the character after it.
var escapeRe = regexp.MustCompile(`\\(?:x[0-9A-Fa-f]{2}|u[0-9A-Fa-f]{4}|U[0-9A-Fa-f]{8}|[0-7]{1,3}|.)`)
