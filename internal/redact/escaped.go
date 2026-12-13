package redact

import (
	"regexp"
	"strings"
)

// escapedLiteral is one literal that holds an escape of its own quote
// ("a\"b", 'it\'s', `a\`b`), capturing its content.
const escapedLiteral = `[bfru]{0,2}(?:"((?:[^"\\\r\n]|\\[^\r\n])*\\"(?:[^"\\\r\n]|\\[^\r\n])*)"|` +
	`'((?:[^'\\\r\n]|\\[^\r\n])*\\'(?:[^'\\\r\n]|\\[^\r\n])*)'|` +
	"`((?:[^`\\\\\\r\\n]|\\\\[^\\r\\n])*\\\\`(?:[^`\\\\\\r\\n]|\\\\[^\\r\\n])*)`)"

// escapedPair is a JSON key and value inside a literal, their quotes
// escaped: {\"api_key\": \"<value>\"}, or doubly escaped in JSON nested in
// a string. The value is the text up to the next backslash.
func escapedPair(words string) string {
	return plainNameWord(words) + `(?:\\+"[ \t]*:[ \t]*\\+"([^"\\\r\n]*)\\+"|\\+'[ \t]*:[ \t]*\\+'([^'\\\r\n]*)\\+')`
}

// plainNameWord is plainName's whole name, without its closing quote and
// blanks.
func plainNameWord(words string) string {
	return `(?i)[A-Za-z0-9_.-]*` + words + `[A-Za-z0-9_.-]*`
}

// escapedGate opens the escaped detectors: a backslash before a quote.
var escapedGate = rawMarkRe

// escapedDetectors read what the vendored rules stop at a backslash for.
//
// A single literal with an escaped quote after a plain generic key (#553):
// token = "a\"b<value>", token == "\"<value>\"". Only its last part is
// judged with the key's rule (escapedTail): reading the whole literal would
// mask every HTTP request or JSON body held under a key word (#552). Under
// a password or secret word the password rule already masks the whole
// literal; the part is judged too so its token is remembered alone.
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
		valid: tokenShape(genericShape), when: escapedGate, skip: harmlessPlainName, part: escapedTail,
	},
	{
		label: genericLabel, re: regexp.MustCompile(plainName(shapedValueWords) + plainCompareOps + `[ \t]*` + escapedLiteral),
		valid: tokenShape(comparedShape), when: escapedGate, skip: harmlessPlainName, part: escapedTail,
	},
	{
		label: passwordLabel,
		re: regexp.MustCompile(plainName(anyValueWords) + `(?:(?:` + plainAssignOps + `|` + compareOps + `)[ \t]*|` +
			goTypedAssign + `)` + escapedLiteral),
		valid: tokenShape(notPlaceholder), when: escapedGate, skip: harmlessPlainName, part: escapedTail,
	},
	{
		label: passwordLabel, re: regexp.MustCompile(escapedPair(anyValueWords)),
		valid: notPlaceholder, when: escapedGate,
	},
	{
		label: genericLabel, re: regexp.MustCompile(escapedPair(shapedValueWords)),
		valid: genericShape, when: escapedGate,
	},
}

// escapedTail returns the bounds of the part of a literal's content that
// escapedDetectors judge: the text after its last escaped quote, or, when
// the content is one value inside escaped quotes ("\"<value>\""), that
// value. Earlier parts are left to the vendored rules. The blanks around
// the part are left out, so the value remembered for later fragments is the
// token alone.
func escapedTail(content string) (int, int) {
	start, end := 0, len(content)
	if q, ok := wrappedValue(content); ok {
		start, end = len(q), len(content)-len(q)
	}
	if i := lastEscapedQuote(content[start:end]); i >= 0 {
		start += i + 2
	}
	part := content[start:end]
	trimmed := strings.TrimLeft(part, " \t")
	start += len(part) - len(trimmed)
	return start, start + len(strings.TrimRight(trimmed, " \t"))
}

// wrappedValue reports a content that opens and closes with the same
// escaped quote, and returns that escape.
func wrappedValue(content string) (string, bool) {
	for _, q := range []string{`\"`, `\'`, "\\`"} {
		if len(content) >= 2*len(q) && strings.HasPrefix(content, q) && strings.HasSuffix(content, q) &&
			!strings.HasSuffix(content, `\`+q) {
			return q, true
		}
	}
	return "", false
}

// lastEscapedQuote returns the index of the backslash of the last escaped
// quote in s, or -1. A backslash escapes the character after it, so the
// scan pairs them from the start.
func lastEscapedQuote(s string) int {
	last := -1
	for i := 0; i < len(s)-1; i++ {
		if s[i] != '\\' {
			continue
		}
		if strings.IndexByte("\"'`", s[i+1]) >= 0 {
			last = i
		}
		i++
	}
	return last
}

// tokenShape narrows valid to a part that reads as one token: a part with a
// blank, a brace or a bracket is prose, a JSON body or an HTTP request,
// which a key word often holds in tests.
func tokenShape(valid func(string) bool) func(string) bool {
	return func(v string) bool {
		v = strings.TrimSpace(v)
		return !strings.ContainsAny(v, " \t{}[]<>") && valid(v)
	}
}
