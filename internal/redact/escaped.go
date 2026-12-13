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

// pairQuote is a quote of JSON held in a literal, double or single:
// escaped once or more (\", \\\", \'), as a hex, octal or Unicode escape
// (\x22, \042, \u0022, \u{22}, \U00000022) or as an HTML entity, encoded
// once or twice (&quot;, &#34;, &#x22;, &amp;quot;, &apos;) (#565).
const pairQuote = `(?:\\+["']|\\+x2[27]|\\+04[27]|\\+u002[27]|\\+u\{2[27]\}|\\+U0000002[27]|` +
	`&(?:amp;)?(?:quot|apos|#0*3[49]|#x0*2[27]);)`

// pairValue is the value of an escaped pair: no quote, backslash or "&",
// so code that closes the literal (\"" + token + "\") is no value.
const pairValue = `([^"'\\&\r\n]*)`

// escapedPair is a JSON key and value inside a literal, their quotes
// escaped ({\"api_key\": \"<value>\"}), or the value in plain single
// quotes ({\"api_key\": '<value>'}).
func escapedPair(words string) string {
	return plainNameWord(words) + pairQuote + `[ \t]*:[ \t]*(?:` + pairQuote + pairValue + pairQuote +
		`|'` + pairValue + `')`
}

// escapedNamed is a header, attribute or query value inside a literal
// whose own name holds a credential word, its value in escaped quotes,
// after an optional auth scheme: token=\"<value>\",
// X-Api-Key: \"<value>\", Authorization: Bearer \"<value>\" (T8 on #559).
func escapedNamed(words string) string {
	return plainNameWord(words) + `[ \t]*[=:][ \t]*(?:(?:bearer|basic|token|digest)[ \t]+)?` +
		pairQuote + pairValue + pairQuote
}

var (
	// escapedGate opens the literal detectors: a backslash before a quote.
	escapedGate = rawMarkRe
	// pairGate opens the pair detectors: any quote pairQuote reads.
	pairGate = regexp.MustCompile(`(?i)` + escapedQuote + `|\\x2[27]|\\04[27]|\\u002[27]|\\u\{|\\U0000002|&(?:amp;)?(?:quot|apos|#)`)
	// fillerRe is what may follow a value's closing escaped quote in its
	// literal: blanks, punctuation and an escaped "\n", "\t", "\0" or
	// backslash ("\"<value>\";", "\"<value>\"!"). "\r" is left out: "\r\n"
	// ends an HTTP header line. So are "]", "}", "-" and "/": they close a
	// JSON array or object, or go on as a path or URL.
	fillerRe = regexp.MustCompile(`^(?:[ \t;,.:)!?']|\\[nt0\\])*$`)
	// listFillerRe is what may separate a value's closing escaped quote
	// from the next opening one for it to be read as one of a list
	// ("\"a\" \"<value>\" \"b\""): blanks and commas, not the ":" after a
	// JSON key.
	listFillerRe = regexp.MustCompile(`^[ \t,\\]*$`)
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
//
// A header, attribute or query value inside a literal whose own name is a
// credential (#565): auth = "token=\"<value>\"",
// "Authorization: Bearer \"<value>\"". escapedParts leaves a value after
// "=" or ":" readable, since under a non-credential name it is code
// context (realm=\"api.example.com\"); under a credential name it is
// judged with that name's rule, as one token, a harmless name aside.
var escapedDetectors = []patternDetector{
	{
		label: genericLabel,
		re: regexp.MustCompile(plainName(shapedValueWords) + `(?:` + plainAssignOps + `[ \t]*|` + goTypedAssign + `)` +
			escapedLiteral),
		valid: shapedToken(genericShape), when: escapedGate, skip: harmlessPlainName, part: escapedParts,
	},
	{
		label: genericLabel, re: regexp.MustCompile(plainName(shapedValueWords) + plainCompareOps + `[ \t]*` + escapedLiteral),
		valid: shapedToken(comparedShape), when: escapedGate, skip: harmlessPlainName, part: escapedParts,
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
	{
		label: passwordLabel, re: regexp.MustCompile(escapedNamed(anyValueWords)),
		valid: tokenShape(notPlaceholder), when: pairGate, skip: harmlessPlainName,
	},
	{
		label: genericLabel, re: regexp.MustCompile(escapedNamed(shapedValueWords)),
		valid: shapedToken(namedShape), when: pairGate, skip: harmlessPlainName,
	},
}

// namedShape is the generic shape for a value under its own name in a
// literal, which is far more often a config key name or a pattern than a
// credential, so a plain word (DbPassword in an XML add element) or a
// regex is not judged one.
func namedShape(v string) bool {
	return comparedShape(v) && !strings.ContainsAny(v, "()|")
}

// escapedParts returns the bounds of the parts of a literal's content that
// escapedDetectors judge, which the vendored rules stop short of:
//   - the text before its first escaped quote ("<value>\"x"), which the
//     generic rule does not read when a backslash follows it, unless it
//     ends in "=" or ":" (a header or attribute name, realm=\"...\");
//   - the text after its last escaped quote ("a\"<value>");
//   - when only filler follows that quote (fillerRe), the value between
//     the last two escaped quotes instead (betweenRead): "\"<value>\"",
//     "x \"<value>\"", "\"<value>\";", "\"a\", \"<value>\")",
//     "\\\"<value>\\\"";
//   - a value in escaped quotes before those that reads as one of a list
//     (listedParts): "\"a\" \"<value>\" \"b\"" (#565).
//
// Blanks around a part, and the backslashes before a doubly escaped quote,
// are left out, so the value remembered for later fragments is the token
// alone.
func escapedParts(content string) [][2]int {
	quotes := escapedQuotes(content)
	if len(quotes) == 0 {
		return nil
	}
	first, last := quotes[0], quotes[len(quotes)-1]
	var parts [][2]int
	if !namesValue(content[:first]) {
		parts = append(parts, trimPart(content, 0, first))
	}
	parts = append(parts, listedParts(content, quotes)...)
	tail := content[last+2:]
	if len(quotes) < 2 || !fillerRe.MatchString(tail) {
		return append(parts, trimPart(content, last+2, len(content)))
	}
	if prev := quotes[len(quotes)-2]; betweenRead(content[:prev], tail == "") {
		return append(parts, trimPart(content, prev+2, last))
	}
	return append(parts, trimPart(content, last+2, len(content)))
}

// namesValue reports text that ends in "=" or ":", blanks and the
// backslashes of a doubly escaped quote aside: the name of a header or
// attribute whose value follows (Host: \"...\", realm=\"...\",
// c = \"...\").
func namesValue(s string) bool {
	s = strings.TrimRight(s, " \t\\")
	return strings.HasSuffix(s, "=") || strings.HasSuffix(s, ":")
}

// betweenRead reports whether the value between a literal's last two
// escaped quotes is judged, given the text before the first of them. A
// header or attribute value is not: it is code context, not a secret
// (namesValue). A value that closes the literal is, after any text
// ("x \"<value>\""); one followed by filler only when nothing but blanks,
// a "," or a "(" comes before it, so a quoted word in a statement
// (path \"/usr/local/bin\";) stays readable.
func betweenRead(before string, closes bool) bool {
	if namesValue(before) {
		return false
	}
	before = strings.TrimRight(before, " \t\\")
	return closes || before == "" || strings.HasSuffix(before, ",") || strings.HasSuffix(before, "(")
}

// escapedQuotes returns the index of the backslash of each escaped quote
// in s, in order. A backslash escapes the character after it, so the scan
// pairs them from the start.
func escapedQuotes(s string) []int {
	var quotes []int
	for i := 0; i < len(s)-1; i++ {
		if s[i] != '\\' {
			continue
		}
		if strings.IndexByte("\"'`", s[i+1]) >= 0 {
			quotes = append(quotes, i)
		}
		i++
	}
	return quotes
}

// listedParts returns the values in escaped quotes before a literal's last
// two that read as one of a list: "\"a\" \"<value>\" \"b\"",
// "\"<value>\", \"b\"". The escaped quotes pair from the start, so an odd
// count reads no pair. A value is judged as betweenRead judges one followed
// by filler, and only when blanks or commas alone lead to the next opening
// quote (listFillerRe), so a JSON key (\"name\": ...) stays readable.
func listedParts(content string, quotes []int) [][2]int {
	if len(quotes)%2 != 0 {
		return nil
	}
	var parts [][2]int
	for i := 0; i+2 < len(quotes); i += 2 {
		start := 0
		if i > 0 {
			start = quotes[i-1] + 2
		}
		open, closing := quotes[i], quotes[i+1]
		if betweenRead(content[start:open], false) && listFillerRe.MatchString(content[closing+2:quotes[i+2]]) {
			parts = append(parts, trimPart(content, open+2, closing))
		}
	}
	return parts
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

// codeNameRe matches a part that names code, not a credential: a dotted
// path of lowercase words, each ending in digits at most
// (user.profile.settings2), or a host and port (api.example.com:8080)
// (T10 on #559). A random token of the generic shape has neither form.
var codeNameRe = regexp.MustCompile(`^(?:[a-z]+[0-9]*(?:\.[a-z]+[0-9]*){2,}|[a-z][a-z0-9-]*(?:\.[a-z][a-z0-9-]*)+:[0-9]{1,5})$`)

// shapedToken is tokenShape for the generic words: a part that names code
// (codeNameRe) is not judged a token. A password or secret value keeps any
// form.
func shapedToken(valid func(string) bool) func(string) bool {
	token := tokenShape(valid)
	return func(v string) bool {
		return token(v) && !codeNameRe.MatchString(strings.TrimSpace(v))
	}
}
