package redact

import (
	"regexp"
	"strings"
)

// escapedQuote is a backslash before any quote: "a\"b", "it\'s", '\"x\"'.
const escapedQuote = "\\\\[\"'`]"

// escapedLiteral is one literal that holds an escaped quote of any kind,
// capturing its content.
const escapedLiteral = `[bfru]{0,2}(?:"((?:[^"\\\r\n]|\\[^\r\n])*` + escapedQuote + `(?:[^"\\\r\n]|\\[^\r\n])*)"|` +
	`'((?:[^'\\\r\n]|\\[^\r\n])*` + escapedQuote + `(?:[^'\\\r\n]|\\[^\r\n])*)'|` +
	"`((?:[^`\\\\\\r\\n]|\\\\[^\\r\\n])*" + escapedQuote + "(?:[^`\\\\\\r\\n]|\\\\[^\\r\\n])*)`)"

// pairQuote is a quote of JSON held in a literal: escaped once or more
// (\", \\\", \'), as a hex or Unicode escape (\x22, ") or as an HTML
// entity (&quot;).
const pairQuote = `(?:\\+["']|\\+x22|\\+u0022|&quot;)`

// escapedPair is a JSON key and value inside a literal, their quotes
// escaped: {\"api_key\": \"<value>\"}. The value holds no quote, backslash
// or "&", so code that closes the literal (\"" + token + "\") is no value.
func escapedPair(words string) string {
	return plainNameWord(words) + pairQuote + `[ \t]*:[ \t]*` + pairQuote + `([^"'\\&\r\n]*)` + pairQuote
}

var (
	// escapedGate opens the literal detectors: a backslash before a quote.
	escapedGate = rawMarkRe
	// pairGate opens the pair detectors: any quote pairQuote reads.
	pairGate = regexp.MustCompile(`(?i)` + escapedQuote + `|\\x22|\\u0022|&quot;`)
	// fillerRe is what may follow a value's closing escaped quote in its
	// literal: blanks, punctuation and escaped line breaks ("\"<value>\";").
	fillerRe = regexp.MustCompile(`^(?:[ \t;,.:)]|\\[nrt0])*$`)
)

// escapedDetectors read what the vendored rules stop at a backslash for.
//
// A single literal with an escaped quote after a plain generic key (#553):
// token = "a\"b<value>", token == "\"<value>\"". Only its parts around the
// escapes are judged with the key's rule (escapedParts): reading the whole
// literal would mask every HTTP request or JSON body held under a key word
// (#552). Under a password or secret word the password rule already masks
// the whole literal; the parts are judged too so each token is remembered
// alone.
//
// A credential key inside an escaped JSON string (#554):
// body = "{\"api_key\": \"<value>\"}". The value is judged as a JSON
// value under that key is: any value but a placeholder under a password or
// secret word, the generic shape under the generic words. Like the vendored
// rules on plain JSON, it judges every name holding a key word.
var escapedDetectors = []patternDetector{
	{
		label: genericLabel,
		re: regexp.MustCompile(plainName(shapedValueWords) + `(?:` + plainAssignOps + `[ \t]*|` + goTypedAssign + `)` +
			escapedLiteral),
		valid: tokenShape(genericShape), when: escapedGate, skip: harmlessPlainName, part: escapedParts,
	},
	{
		label: genericLabel, re: regexp.MustCompile(plainName(shapedValueWords) + plainCompareOps + `[ \t]*` + escapedLiteral),
		valid: tokenShape(comparedShape), when: escapedGate, skip: harmlessPlainName, part: escapedParts,
	},
	{
		label: passwordLabel,
		re: regexp.MustCompile(plainName(anyValueWords) + `(?:(?:` + plainAssignOps + `|` + compareOps + `)[ \t]*|` +
			goTypedAssign + `)` + escapedLiteral),
		valid: tokenShape(notPlaceholder), when: escapedGate, skip: harmlessPlainName, part: escapedParts,
	},
	{
		label: passwordLabel, re: regexp.MustCompile(escapedPair(anyValueWords)),
		valid: notPlaceholder, when: pairGate,
	},
	{
		label: genericLabel, re: regexp.MustCompile(escapedPair(shapedValueWords)),
		valid: genericShape, when: pairGate,
	},
}

// escapedParts returns the bounds of the parts of a literal's content that
// escapedDetectors judge, which the vendored rules stop short of:
//   - the text before its first escaped quote ("<value>\"x"), which the
//     generic rule does not read when a backslash follows it;
//   - the text after its last escaped quote ("a\"<value>");
//   - when only blanks, punctuation or escaped line breaks follow that
//     quote, the value between the last two escaped quotes instead
//     ("\"<value>\"", "x \"<value>\";", "\\\"<value>\\\"").
//
// Blanks around a part, and the backslashes before a doubly escaped quote,
// are left out, so the value remembered for later fragments is the token
// alone.
func escapedParts(content string) [][2]int {
	first, prev, last := escapedQuotes(content)
	if first < 0 {
		return nil
	}
	parts := [][2]int{trimPart(content, 0, first)}
	if prev >= 0 && fillerRe.MatchString(content[last+2:]) {
		return append(parts, trimPart(content, prev+2, last))
	}
	return append(parts, trimPart(content, last+2, len(content)))
}

// escapedQuotes returns the index of the backslash of the first, the
// second-to-last and the last escaped quote in s, -1 where there is none.
// A backslash escapes the character after it, so the scan pairs them from
// the start.
func escapedQuotes(s string) (first, prev, last int) {
	first, prev, last = -1, -1, -1
	for i := 0; i < len(s)-1; i++ {
		if s[i] != '\\' {
			continue
		}
		if strings.IndexByte("\"'`", s[i+1]) >= 0 {
			prev, last = last, i
			if first < 0 {
				first = i
			}
		}
		i++
	}
	return first, prev, last
}

// trimPart returns the bounds of content[start:end] without the blanks
// around it and the backslashes at its end.
func trimPart(content string, start, end int) [2]int {
	part := content[start:end]
	trimmed := strings.TrimLeft(part, " \t")
	start += len(part) - len(trimmed)
	return [2]int{start, start + len(strings.TrimRight(trimmed, " \t\\"))}
}

// tokenShape narrows valid to a part that reads as one token: a part with a
// blank, a brace, a bracket or an angle bracket is prose, a JSON body, an
// HTTP request or markup, which a key word often holds in tests.
func tokenShape(valid func(string) bool) func(string) bool {
	return func(v string) bool {
		v = strings.TrimSpace(v)
		return !strings.ContainsAny(v, " \t{}[]<>") && valid(v)
	}
}
