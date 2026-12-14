package redact

import (
	"regexp"
	"strings"
)

// hostPathWords is the one owner of "a host or path of words" (#592): it
// reports a value t that has a "/" and the shape urlRe takes, no segment
// that is a token (hexSegment), and whose words judge accepts. judge gets
// what is left after the scheme and its words, split at urlSeparators.
// codeLike (codeHostPath) and proseOrURL (urlLike) both read a URL
// through it: urlRe is the outer shape they share, which codeHostPathRe
// narrows for codeLike, and where its words end and which segment is a
// token is decided here for both.
//
// Each passes its own word policy, and the two must differ, since they
// judge different values: codeLike judges a whole value under a
// credential name, where a code name is lowercase, may hold one uncommon
// word from 16 bytes on (uncommonAllowed) and may end in an algorithm's
// number (codeWords); proseOrURL judges one literal of a concatenation the
// generic rule already matched, where a run of 10 bytes or more must hold
// a common word of four letters (allParts) and a version (v1) or a
// capitalized word is a word too. Sharing one word policy would spare
// tokens under one of them that it masks now, or mask names it spares.
func hostPathWords(t string, judge func(rest string, words []string) bool) bool {
	if !strings.Contains(t, "/") || !urlRe.MatchString(t) {
		return false
	}
	rest := schemeRe.ReplaceAllString(t, "")
	if hexSegment(rest) {
		return false
	}
	return judge(rest, strings.FieldsFunc(rest, isURLSeparator))
}

// hexSegment reports a segment of the generic rule's value class (between
// "/", ":", "?", "&" and "=") of 10 bytes or more and of hex digits and
// separators only: an ID or a key, whatever words its letters spell
// (cfb00462-e7 after a host, which codeLike spared before #592).
func hexSegment(rest string) bool {
	for _, segment := range strings.FieldsFunc(rest, func(r rune) bool { return strings.ContainsRune("/:?&=", r) }) {
		if len(segment) >= minTokenRun && hexOnly(segment) {
			return true
		}
	}
	return false
}

// urlSeparators are the characters between the words of a URL.
const urlSeparators = "/:?&=.-_~"

// isURLSeparator reports one of urlSeparators.
func isURLSeparator(r rune) bool {
	return strings.ContainsRune(urlSeparators, r)
}

var (
	schemeRe = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9+.-]*://`)
	urlRe    = regexp.MustCompile(`^(?:[A-Za-z][A-Za-z0-9+.-]*://)?[A-Za-z0-9._~-]*(?::[0-9]{1,5})?` +
		`(?:/[A-Za-z0-9._~-]*)*(?:\?[A-Za-z0-9._~&=-]*)?$`)
)
