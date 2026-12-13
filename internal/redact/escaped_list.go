package redact

import (
	"regexp"
	"strings"
)

// listFillerRe is what may separate a value's closing escaped quote from
// the next opening one for the two to be read as items of a list
// ("\"a\" \"<value>\" \"b\""): blanks, ",", ";", "|", an escaped "\n" or
// "\t", and the backslashes of a doubly escaped quote, not the ":" after a
// JSON key.
var listFillerRe = regexp.MustCompile(`^(?:\\[nt]|[ \t,;|\\])*$`)

// listedParts returns the values in escaped quotes before a literal's last
// two that read as items of a list ("\"a\" \"<value>\" \"b\"",
// "\"<value>\"; \"b\""), and whether the last pair is an item too
// ("\"a\" \"b\" \"<value>\";"). The escaped quotes pair from the start, so
// an odd count reads no pair. The list starts at a pair that betweenRead
// would judge, after nothing, a "," or a "(" (so "say \"hi\" \"x\"" is
// prose), or after a separator that startsList accepts, and goes on while
// only list filler separates the pairs (so a JSON key, \"name\": ...,
// stays readable). A value that names code is
// left out (codeLike).
func listedParts(content string, quotes []int) ([][2]int, bool) {
	if len(quotes)%2 != 0 || len(quotes) < 4 {
		return nil, false
	}
	var parts [][2]int
	inList := betweenRead(content[:quotes[0]], false)
	for i := 0; i+2 < len(quotes); i += 2 {
		sep := content[quotes[i+1]+2 : quotes[i+2]]
		listed := listFillerRe.MatchString(sep)
		if inList && listed {
			parts = appendItem(parts, content, quotes[i], quotes[i+1])
		}
		inList = listed && (inList || startsList(sep))
	}
	return parts, inList
}

// startsList reports a separator after which a list may start although
// the pair before it is no item: one that ends in "," or "("
// ({\"a\": \"x\", \"<value>\", \"b\"}). Blanks alone do not, so a quoted
// word after prose (say \"hi\" \"<value>\";) stays readable.
func startsList(sep string) bool {
	sep = strings.TrimRight(sep, " \t\\")
	return strings.HasSuffix(sep, ",") || strings.HasSuffix(sep, "(")
}

// appendItem adds the value between the escaped quotes at open and closing
// unless it names code.
func appendItem(parts [][2]int, content string, open, closing int) [][2]int {
	p := trimPart(content, open+2, closing)
	if codeLike(content[p[0]:p[1]]) {
		return parts
	}
	return append(parts, p)
}

// codeLikeRe matches a value that names code, not a credential, in the
// places #565 newly reads (list items, a value under its own name): a
// dotted path of lowercase words (user.profile.settings2), a host and port
// (api.example.com:8080), an identifier of words (MyConfigKeyName1,
// SomeSetting_Name2), an algorithm or option name of short lowercase
// segments (aes128-ctr, hmac-sha2-256) and an import path
// or URL (github.com/foo/bar). Where main already judged a value, it is
// not applied, so no value masked before is kept now.
var codeLikeRe = regexp.MustCompile(`^(?:` +
	`[a-z]+[0-9]*(?:\.[a-z]+[0-9]*){2,}` +
	`|[a-z][a-z0-9-]*(?:\.[a-z][a-z0-9-]*)+:[0-9]{1,5}` +
	`|[A-Z]?[a-z]+(?:[A-Z][a-z]{2,}|[_-][A-Za-z][a-z]+)+[0-9]{0,2}` +
	`|[a-z][a-z0-9]{0,9}(?:[-@.][a-z0-9]{1,10})+` +
	`|[a-z0-9-]+(?:\.[a-z0-9-]+)*\.[a-z]{2,}/[^ \t]*` +
	`)$`)

func codeLike(v string) bool {
	return codeLikeRe.MatchString(strings.TrimSpace(v))
}

// namedShape is the generic shape for a value under its own name in a
// literal (escapedNamed), which is far more often a config key name, a
// pattern or a path than a credential: a plain word (DbPassword in an XML
// add element), a regex or a value that names code is not judged one.
func namedShape(v string) bool {
	return comparedShape(v) && !strings.ContainsAny(v, "()|") && !codeLike(v)
}
