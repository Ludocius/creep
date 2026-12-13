package redact

import "regexp"

// Operators the plain concatenation detectors read: the assignments of
// subscriptKey and the ones the vendored generic rule knows (":", "=>"),
// and the "==" and "===" comparisons, which the generic rule reads but
// compareDetectors leave to it.
const (
	plainAssignOps  = `(?::=|=>|=|:|\+=|\|\|=|\?\?=)`
	plainCompareOps = `===?`
)

// concatValue is a quotedValue of two literals or more. A single literal
// stays with the vendored rules, which already judge it whole.
const concatValue = "(" + quotedLiteral + "(?:[ \\t]*\\+[ \\t]*" + quotedLiteral + ")+)"

// concatGate opens the plain concatenation detectors: a literal followed by
// "+" and another literal somewhere in the text.
var concatGate = regexp.MustCompile("[\"'`][ \\t]*\\+[ \\t]*[bfru]{0,2}[\"'`]")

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
// like a credential (public_key, token_type) is skipped, as in a subscript.
var plainConcatDetectors = []patternDetector{
	{
		label: passwordLabel, re: regexp.MustCompile(plainName(anyValueWords, plainAssignOps) + concatValue),
		valid: notPlaceholder, when: concatGate, skip: harmlessComparedName, concat: true,
	},
	{
		label: genericLabel, re: regexp.MustCompile(plainName(shapedValueWords, plainAssignOps) + concatValue),
		valid: genericShape, when: concatGate, skip: harmlessComparedName, concat: true,
	},
	{
		label: genericLabel, re: regexp.MustCompile(plainName(shapedValueWords, plainCompareOps) + concatValue),
		valid: comparedShape, when: concatGate, skip: harmlessComparedName, concat: true,
	},
}

// plainName matches a whole name holding one of words, so skip sees all of
// it (public_key, not key), an optional closing quote ("apiKey": in a
// JavaScript object) and one of ops. The operator is followed by a literal,
// so "=" does not read the first half of "==".
func plainName(words, ops string) string {
	return `(?i)[A-Za-z0-9_.-]*` + words + `[A-Za-z0-9_.-]*["'` + "`" + `]?[ \t]*` + ops + `[ \t]*`
}
