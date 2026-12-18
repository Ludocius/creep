package redact

import (
	"regexp"
	"strings"
)

// joinedProse is the spare of the generic detectors (#547): a literal that
// a concatenation joins to another one that is not blank, under a generic
// word, is kept when it reads as prose or a URL (proseOrURL) or as a note
// (noteLike): prose with a function word ("…, except where marked
// estimated: ", #608) or a config name of common words
// ("… charges database.max_tokens …"). A literal
// nothing joins keeps proseOrURL's verdict, as on main: a note word alone
// there is no sign of prose.
func joinedProse(v string) bool {
	return proseOrURL(v) || noteLike(shapeText(v))
}

// noteLike is proseLike that also takes a function word of English
// (functionWords) and a dotted config name (configName) as a word.
func noteLike(t string) bool {
	fields := strings.Fields(t)
	if len(fields) < 2 {
		return false
	}
	for _, f := range fields {
		if !proseField(f) && !functionField(f) && !configField(f) {
			return false
		}
	}
	return true
}

// proseField is one field proseLike accepts.
func proseField(f string) bool {
	m := proseFieldRe.FindStringSubmatch(f)
	return m != nil && allParts(strings.ReplaceAll(m[1], "'", ""), "-", proseWord)
}

// functionField is a field whose word is one of functionWords, as prose
// writes it (caseWordRe, or in capitals).
func functionField(f string) bool {
	m := proseFieldRe.FindStringSubmatch(f)
	if m == nil {
		return false
	}
	w := m[1]
	return functionWords[strings.ToLower(w)] && (caseWordRe.MatchString(w) || strings.ToUpper(w) == w)
}

// functionWords are the English prepositions, conjunctions, determiners
// and pronouns, a closed class, that proseWord refuses: neither the Go
// standard library's words (commonWords) nor wordLike's codas hold them.
// A fixed word is no token, and a token beside one is still judged.
var functionWords = wordSet(`against anything down enough everything except herself himself itself myself off own
though through yourself`)

// configField is a field whose name, inside the punctuation prose puts
// around a word, is a configName.
func configField(f string) bool {
	m := configFieldRe.FindStringSubmatch(f)
	return m != nil && configName(m[1])
}

// configFieldRe captures a dotted name of lowercase snake_case words, with
// no digit: database.max_tokens, server.api_token.
var configFieldRe = regexp.MustCompile(`^[("'\[]*([a-z]+(?:_[a-z]+)*(?:\.[a-z]+(?:_[a-z]+)*)+)[)"'\].,;:!?]*$`)

// configName reports a dotted name every word of which is common
// (commonWord) or names a credential (credentialWord: max_tokens names a
// setting in prose). No word outside them is allowed, not even one short
// word-like word as codeWords allows a code name (#578): a random
// lowercase token cut by "." or "_" reads as such a word often enough
// (fit.ataebluz.max_tokens) that the allowance sent tokens main masked
// (#738). A name of hex letters only (dead.beef) is a token (hexOnly).
func configName(name string) bool {
	if hexOnly(name) {
		return false
	}
	for _, w := range strings.FieldsFunc(name, func(r rune) bool { return r == '.' || r == '_' }) {
		if !commonWord(w) && !credentialWord(w) {
			return false
		}
	}
	return true
}
