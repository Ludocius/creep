package redact

import (
	"regexp"
	"strings"
)

// Operators the plain concatenation detectors read: the assignments of
// subscriptKey and the ones the vendored generic rule knows (":", "=>"),
// and the "==" and "===" comparisons, which the generic rule reads but
// compareDetectors leave to it.
const (
	plainAssignOps  = `(?::=|=>|=|:|\+=|\|\|=|\?\?=)`
	plainCompareOps = `===?`
)

// concatValue is a quotedValue of two literals or more. A single literal
// stays with the vendored rules, which already judge it whole, unless the
// rules cannot read it (plainValue, annotatedAssign).
const concatValue = "(" + quotedLiteral + concatTail + "+)"

// typeName is a type in an annotation: str, String?, Optional[str],
// Map<String, String>. Its brackets hold no "=", ":" or parenthesis, so it
// cannot reach into a later parameter (f(token: str, x = "...")).
const typeName = `[A-Za-z_][A-Za-z0-9_.]*(?:[\[<][^=:()\r\n]{0,64}[\]>])?\??`

// annotatedAssign is the type between a name and its "=": Python's
// token: str =, Kotlin's val token: String =, TypeScript's
// let token: string | undefined = (#549). The vendored rules read ":" as
// the operator and stop at the type, so a literal after it was sent.
const annotatedAssign = `:[ \t]*` + typeName + `(?:[ \t]*\|[ \t]*` + typeName + `){0,3}[ \t]*=[ \t]*`

// goTypedAssign is Go's var token string =, with no ":". The generic rule
// reads its single literal, so only a plainValue is read after it.
const goTypedAssign = `[ \t]+\*?[A-Za-z_][A-Za-z0-9_.]*[ \t]*=[ \t]*`

// plainValue is what follows a plain name and its operator: a
// concatenation, or a value of one literal or more inside parentheses
// (token = ("...")), which the vendored rules do not read.
const plainValue = `(?:` + concatValue + `|\([ \t]*` + quotedValue + `)`

// concatGate opens the plain concatenation detectors: two literals joined
// by an operator, a literal inside parentheses after an operator, or a
// literal after a type annotation, somewhere in the text.
var concatGate = regexp.MustCompile("[\"'`][ \\t]*" + concatOp + "[ \\t]*" + gatePrefix + "[\"'`]|" +
	"[=:>][ \\t]*\\([ \\t(]*" + gatePrefix + "[\"'`]|" +
	":[ \\t]*[A-Za-z_][^=\\r\\n]{0,96}=[ \\t(]*" + gatePrefix + "[\"'`]")

// gatePrefix is any opening a literal may have before its quote, a
// verbatim one included, for the gates.
const gatePrefix = `(?:u8|[@$bfruBFRULNE]{0,2})`

// plainConcatDetectors judge each literal of a concatenation assigned to,
// or compared with, a plain name that holds a credential word (#538):
// token = "Bearer " + "<value>", apiKey == "ab" + "<value>". The vendored
// generic rule reads only the first literal, so a short prefix hid the
// value after it; the subscript and compare detectors already judge each
// literal (#534), and these give the plain form the same verdict. Each
// literal is judged as the detector for that form judges one: any value
// that is not a placeholder under a password or secret word, the generic
// shape under the generic words (genericShape, comparedShape for "=="), so
// a short prefix such as "Bearer " stays readable. A name that only looks
// like a credential (public_key, token_type) is skipped, as in a subscript,
// and so is a dotted one whose every segment does (self.public_key). They
// also read a value the vendored rules cannot (#549): after a type
// annotation (token: str = "<value>") or inside parentheses.
var plainConcatDetectors = []patternDetector{
	{
		label: passwordLabel, re: regexp.MustCompile(plainAssign(anyValueWords)),
		valid: notPlaceholder, when: concatGate, skip: harmlessPlainName, concat: true,
	},
	{
		label: genericLabel, re: regexp.MustCompile(plainAssign(shapedValueWords)),
		valid: orSeedOrScheme(genericShape), when: concatGate, skip: harmlessPlainName, concat: true,
		spare: unlessSeedOrScheme(joinedProse),
	},
	{
		label: genericLabel, re: regexp.MustCompile(plainName(shapedValueWords) + plainCompareOps + `[ \t]*` + plainValue),
		valid: comparedShape, when: concatGate, skip: harmlessPlainName, concat: true, spare: joinedProse,
	},
}

// plainAssign matches a plain name holding one of words, its assignment
// operator or type annotation, and the value: plainValue after an operator
// or a Go type, one literal or more after an annotation.
func plainAssign(words string) string {
	return plainName(words) + `(?:(?:` + plainAssignOps + `[ \t]*|` + goTypedAssign + `)` + plainValue +
		`|` + annotatedAssign + quotedValue + `)`
}

// plainName matches a whole name holding one of words, so skip sees all of
// it (public_key, not key), an optional closing quote ("apiKey": in a
// JavaScript object) and the blanks before its operator. The operator is
// followed by a literal or "(", so "=" does not read the first half of
// "==".
func plainName(words string) string {
	return plainNameWord(words) + `["'` + "`" + `]?[ \t]*`
}

// plainNameWord is plainName's whole name, without its closing quote and
// blanks.
func plainNameWord(words string) string {
	return `(?i)[A-Za-z0-9_.-]*` + words + `[A-Za-z0-9_.-]*`
}

// harmlessPlainName judges the dotted name the match starts with as
// harmlessKey judges nested subscripts: harmless only when every segment
// is (self.public_key, this.publicKey), so a credential segment anywhere
// keeps the match (config.token.value).
func harmlessPlainName(prefix string) bool {
	end := strings.IndexFunc(prefix, func(r rune) bool { return !isNameChar(r) })
	if end < 0 {
		end = len(prefix)
	}
	for _, segment := range strings.Split(prefix[:end], ".") {
		if !harmlessName(segment) {
			return false
		}
	}
	return true
}
