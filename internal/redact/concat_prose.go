package redact

import (
	"regexp"
	"strings"
)

// minTokenRun is the shortest value the vendored generic rule masks: its
// value class is [\w.=-]{10,150}.
const minTokenRun = 10

// proseOrURL reports a literal of a concatenation under a generic word
// that reads as prose or a URL, which the generic shape alone took for a
// value (#547): "Enter to continue", "configuration value",
// "api.example.com/v1". The vendored generic rule stops at a blank, "/"
// or ":", so it masks none of them whole. Every word must read as one
// (proseWord), and a part of 10 bytes or more must be made of common words
// (longPart), so a split token ("Bearer " + "<value>", "AK" + "IA…"), a
// base64 piece or a URL holding a token stays masked.
func proseOrURL(v string) bool {
	t := shapeText(v)
	return proseLike(t) || urlLike(t)
}

// proseLike reports text of two blank-separated words or more, each a
// proseWord, with the punctuation prose puts around words.
func proseLike(t string) bool {
	fields := strings.Fields(t)
	if len(fields) < 2 {
		return false
	}
	for _, f := range fields {
		m := proseFieldRe.FindStringSubmatch(f)
		if m == nil || !allParts(strings.ReplaceAll(m[1], "'", ""), "-", proseWord) {
			return false
		}
	}
	return true
}

// proseFieldRe captures the word of a prose field: letters and digits,
// joined by an apostrophe (don't, read as dont) or a hyphen, inside
// opening and closing punctuation.
var proseFieldRe = regexp.MustCompile(`^[("'\[]*([A-Za-z0-9]+(?:['-][A-Za-z0-9]+)*)[)"'\].,;:!?]*$`)

// urlLike reports a URL or path with no token in it: an optional scheme,
// a host and port or a first segment, path segments and a query, made of
// words (allParts). A URL of 10 bytes or more is judged whole, so a base64
// piece whose "/" cut it into short parts (taG/i03/JQ) stays masked, and
// so is each segment of the generic rule's value class (between "/", ":",
// "?", "&" and "="), so an ID of hex digits and dashes stays masked too.
func urlLike(t string) bool {
	if !strings.Contains(t, "/") || !urlRe.MatchString(t) {
		return false
	}
	t = schemeRe.ReplaceAllString(t, "")
	for _, segment := range strings.FieldsFunc(t, func(r rune) bool { return strings.ContainsRune("/:?&=", r) }) {
		if len(segment) >= minTokenRun && hexOnly(segment) {
			return false
		}
	}
	return allParts(t, "/:?&=.-_~", urlPart)
}

var (
	schemeRe = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9+.-]*://`)
	urlRe    = regexp.MustCompile(`^(?:[A-Za-z][A-Za-z0-9+.-]*://)?[A-Za-z0-9._~-]*(?::[0-9]{1,5})?` +
		`(?:/[A-Za-z0-9._~-]*)*(?:\?[A-Za-z0-9._~&=-]*)?$`)
)

// allParts reports whether s splits at seps into parts that short accepts
// or, when s has 10 bytes or more, that longPart accepts: a run that long
// is what the generic rule masks, so it must be made of common words, one
// of four letters or more at least. Hex digits and separators alone
// (dead-beef-cafe1) are a token (hexOnly).
func allParts(s, seps string, short func(string) bool) bool {
	long := len(s) >= minTokenRun
	if long && hexOnly(s) {
		return false
	}
	parts := strings.FieldsFunc(s, func(r rune) bool { return strings.ContainsRune(seps, r) })
	word := false
	for _, p := range parts {
		if long && !longPart(p) || !long && !short(p) {
			return false
		}
		word = word || len(p) >= 4 && commonWord(p)
	}
	return len(parts) > 0 && (word || !long)
}

// longPart is a part of a run of 10 bytes or more: a number, a common word
// (commonWord), a lowercase word of at most three letters (api, com, io)
// or a version (v1, v12). Any other letter and number (N89, a1) or short
// capitalized word (Vas) is a piece of a token far more often.
func longPart(p string) bool {
	letters, digits := splitDigits(p)
	switch {
	case letters == "":
		return digits <= maxNumberDigits
	case letters == "v":
		return digits > 0 && digits <= 2
	case digits > 0 || !caseWordRe.MatchString(letters):
		return false
	case commonWord(letters):
		return true
	}
	return len(letters) <= 3 && strings.ToLower(letters) == letters && wordLike(letters)
}

// urlPart is a short part of a URL: up to three characters (v1, en, io)
// or a proseWord.
func urlPart(p string) bool {
	return len(p) <= 3 || proseWord(p)
}

// caseWordRe is a word as prose writes it: lowercase, capitalized or, up
// to three letters (API, ID), in capitals; a common word may be in
// capitals at any length (ERROR).
var caseWordRe = regexp.MustCompile(`^(?:[A-Z]?[a-z]+|[A-Z]{1,3})$`)

// proseWord reports a word of prose: a number of at most maxNumberDigits
// digits, a common word with at most two digits after it (page2), or a
// word that reads as one (wordLike) with no digit.
func proseWord(w string) bool {
	letters, digits := splitDigits(w)
	switch {
	case letters == "":
		return digits <= maxNumberDigits
	case digits > 2:
		return false
	case commonWord(letters) && (caseWordRe.MatchString(letters) || strings.ToUpper(letters) == letters):
		return true
	}
	return digits == 0 && caseWordRe.MatchString(letters) && wordLike(letters)
}

// splitDigits returns w without its trailing digits, and how many there
// were.
func splitDigits(w string) (string, int) {
	letters := strings.TrimRight(w, "0123456789")
	return letters, len(w) - len(letters)
}
