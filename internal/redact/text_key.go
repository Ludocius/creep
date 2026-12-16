package redact

import (
	"strings"
	"unicode"
)

// maxNameBack bounds how far textKey's caller reads back for the start of
// a name a match begins inside (apiKey, where a comparison's match starts
// at "Key"), so each match costs a bounded read and the scan stays linear.
const maxNameBack = 64

// textKey reports a key that names text, not a credential (#683): every
// name in prefix that holds a credential word (credentialWordRe) names a
// message, a label, a note, help or a URL (namesText), and one name does. Only under such a key may the generic detectors spare a
// joined literal that reads as prose, a URL or a note (joinedProse): a
// passphrase of common words reads as prose too, and under a key that
// names a credential (token, apiKey, cfg['token']) it is that credential.
// A key that holds no credential word in prefix, which a match cut short
// would give, is not a text key either.
func textKey(prefix string) bool {
	found := false
	for _, name := range strings.FieldsFunc(prefix, func(r rune) bool { return !isNameChar(r) || r == '.' }) {
		if !credentialWordRe.MatchString(name) {
			continue
		}
		if !namesText(name) {
			return false
		}
		found = true
	}
	return found
}

// namesText reports a name whose head, the thing it names, is text: one of
// its camel or snake case words is a textWords word (in any case, plural or
// not) after its last credential word (keyLabel, API_TOKEN_HELP,
// apiErrorMessage, estimatedTokensNote). A text word before the credential
// word only qualifies it (link_token, urlSigningKey, msgToken,
// ERROR_REPORTING_API_KEY): that name names the credential (auditor A1 on
// #698). Only the words before a first "for" or "of" are the head; the
// words after it name what the head is about, so error_message_for_key
// names text and key_for_url names a key (auditor A2 on #698).
func namesText(name string) bool {
	words := headWords(nameWords(name))
	lastCredential := -1
	for i, w := range words {
		if credentialWordRe.MatchString(w) {
			lastCredential = i
		}
	}
	for _, w := range words[lastCredential+1:] {
		if textWord(w) {
			return true
		}
	}
	return false
}

// headWords returns the words before the first of ofWords, or all of them.
func headWords(words []string) []string {
	for i, w := range words {
		if ofWords[strings.ToLower(w)] {
			return words[:i]
		}
	}
	return words
}

// textWord reports one of textWords, in any case, plural or not.
func textWord(w string) bool {
	w = strings.ToLower(w)
	return textWords[w] || textWords[strings.TrimSuffix(w, "s")]
}

// ofWords join a name's head to what it is about: error_message_for_key.
var ofWords = wordSet(`for of`)

// nameWords splits a name into its words at every character that is not
// a letter and before a capital that follows a lowercase letter.
func nameWords(name string) []string {
	var words []string
	start := -1
	for i, r := range name {
		letter := r < unicode.MaxASCII && unicode.IsLetter(r)
		switch {
		case !letter:
			if start >= 0 {
				words = append(words, name[start:i])
			}
			start = -1
		case start < 0:
			start = i
		case unicode.IsUpper(r) && unicode.IsLower(rune(name[i-1])):
			words = append(words, name[start:i])
			start = i
		}
	}
	if start >= 0 {
		words = append(words, name[start:])
	}
	return words
}

// textWords name text a program shows or follows: a message, a label, a
// note, help or a URL. A closed list, so a key that names anything else
// (token, apiKey, secretValue) keeps every literal judged. "text" is left
// out: tokenText and apiKeyText hold the token far more often than prose.
var textWords = wordSet(`banner caption comment desc description doc error err help hint href label link message msg
note notice placeholder prompt reason summary title tooltip uri url usage warning`)

// nameStart returns where the name that ends at end in text starts, read
// back at most maxNameBack bytes.
func nameStart(text string, end int) int {
	start := end
	for start > 0 && end-start < maxNameBack && isNameChar(rune(text[start-1])) {
		start--
	}
	return start
}
