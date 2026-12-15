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
// name in prefix that holds a credential word (credentialWordRe) also holds
// a word that names a message, a label, a note or a URL (textWords), and
// one name does. Only under such a key may the generic detectors spare a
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

// namesText reports a name one of whose camel or snake case words, in any
// case and plural or not, is a textWords word: estimatedTokensNote,
// error_message_for_key, keyLabel, apiBaseUrl.
func namesText(name string) bool {
	for _, w := range nameWords(name) {
		w = strings.ToLower(w)
		if textWords[w] || textWords[strings.TrimSuffix(w, "s")] {
			return true
		}
	}
	return false
}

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
// (token, apiKey, secretValue) keeps every literal judged.
var textWords = wordSet(`banner caption comment desc description doc error err help hint href label link message msg
note notice placeholder prompt reason summary text title tooltip uri url usage warning`)

// nameStart returns where the name that ends at end in text starts, read
// back at most maxNameBack bytes.
func nameStart(text string, end int) int {
	start := end
	for start > 0 && end-start < maxNameBack && isNameChar(rune(text[start-1])) {
		start--
	}
	return start
}
