package redact

import (
	"regexp"
	"strings"
)

// joinedProse is the spare of the generic detectors (#547): a literal that
// a concatenation joins to another one that is not blank, under a generic
// word, is kept when it reads as prose or a URL (proseOrURL) or as a note
// (noteLike), such as report.estimatedTokensNote ("…, except where marked
// estimated: " + "… creep charges budget.max_tokens …", #608). A literal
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
// no digit: budget.max_tokens, server.auth_token.
var configFieldRe = regexp.MustCompile(`^[("'\[]*([a-z]+(?:_[a-z]+)*(?:\.[a-z]+(?:_[a-z]+)*)+)[)"'\].,;:!?]*$`)

// configName reports a dotted name every word of which is common
// (commonWord) or names a credential (credentialWord: max_tokens names a
// setting in prose), all but one in a name of 16 bytes or more
// (uncommonAllowed, as codeWords allows). That one must read as a word
// (wordLike) and be shorter than minTokenRun, so no run the generic rule
// masks alone (a random word-like token) is spared as a name's word. A
// name of hex letters only (dead.beef) is a token (hexOnly).
func configName(name string) bool {
	if hexOnly(name) {
		return false
	}
	uncommon := uncommonAllowed(name)
	for _, w := range strings.FieldsFunc(name, func(r rune) bool { return r == '.' || r == '_' }) {
		if commonWord(w) || credentialWord(w) {
			continue
		}
		if uncommon == 0 || len(w) >= minTokenRun || !wordLike(w) {
			return false
		}
		uncommon--
	}
	return true
}
