package redact

import (
	"regexp"
	"strings"
)

// Secrets made only of runs under 10 bytes (#627): the vendored generic
// rule needs a run of 10 bytes or more after a plain "=", and the #556
// forms send a literal of short runs that holds code punctuation
// (loneShape), or one a concatenation joins that reads as prose
// (joinedProse). Two shapes are secrets however short their runs are, and
// are masked under a generic word in every form: a seed phrase and a
// credential after an HTTP authorization scheme.

// minSeedWords is the fewest words of a BIP39 seed phrase.
const minSeedWords = 12

// seedOrScheme reports a literal that is a seed phrase or a scheme
// credential.
func seedOrScheme(v string) bool {
	return seedPhraseShape(v) || schemeCredential(v)
}

// seedPhraseShape reports 12 blank-separated words or more, each of 3 to
// 8 lowercase letters, as every word of the BIP39 English list is, with no
// English function word that list leaves out. Prose of 12 such words
// almost always holds one ("print the current value and exit").
func seedPhraseShape(v string) bool {
	words := strings.Fields(v)
	if len(words) < minSeedWords {
		return false
	}
	for _, w := range words {
		if !seedWordRe.MatchString(w) || notSeedWords[w] {
			return false
		}
	}
	return true
}

var seedWordRe = regexp.MustCompile(`^[a-z]{3,8}$`)

// notSeedWords are English function words of 3 to 8 letters that are not
// in the BIP39 English list, so a seed phrase never holds one.
// TestSeedWordsMatchBIP39 checks them and seedWordRe against that list
// (testdata/bip39).
var notSeedWords = wordSet(`after and are been being both but could did does each etc for from had has her here his
how its let may might most nor our per she should some than the them these those through uses using via was were
which while who with within without would yet your`)

// schemeCredential reports "Bearer <credential>" or "Basic <credential>"
// whose credential is no placeholder (schemeValue).
func schemeCredential(v string) bool {
	m := authSchemeRe.FindStringSubmatch(strings.TrimSpace(v))
	return m != nil && schemeValue(m[1])
}

var authSchemeRe = regexp.MustCompile(`(?i)^(?:bearer|basic)[ \t]+([^ \t]+)$`)

// schemeValue reports a credential that holds a digit or punctuation
// other than "_", "-" and ".", as a token or base64 does, and that is no
// interpolation, reference, name or quoted parameter: a word (token,
// your-token), a constant (API_TOKEN), {token}, <token>, $TOKEN, %s,
// :token, realm="api" or a backslash, an escape or a raw literal's
// end (Bearer \"x\"), stays readable.
func schemeValue(c string) bool {
	switch {
	case strings.ContainsAny(c, "{}<>$%\"'\\"), strings.HasPrefix(c, ":"), constantNameRe.MatchString(c),
		strings.HasPrefix(strings.ToLower(c), "realm="):
		return false
	}
	return strings.IndexFunc(c, func(r rune) bool {
		return r >= '0' && r <= '9' || outsideValueClasses(r) || strings.ContainsRune("+/=", r)
	}) >= 0
}

var constantNameRe = regexp.MustCompile(`^[A-Z][A-Z0-9]*(?:_[A-Z0-9]+)+$`)

// orSeedOrScheme extends a generic verdict to a seedOrScheme literal, and
// unlessSeedOrScheme keeps one a spare would keep (#627).
func orSeedOrScheme(f func(string) bool) func(string) bool {
	return func(v string) bool { return f(v) || seedOrScheme(v) }
}

func unlessSeedOrScheme(f func(string) bool) func(string) bool {
	return func(v string) bool { return f(v) && !seedOrScheme(v) }
}

// seedOrSchemeGate opens seedOrSchemeDetectors: a quote and, after its
// blanks, a scheme or 12 lowercase words. The value is a whole literal, so
// anchoring on its quote keeps prose and the tail of a longer word from
// opening the gate.
var seedOrSchemeGate = regexp.MustCompile("[\"'`][ \t]*(?:(?i:bearer|basic)[ \t]|(?:[a-z]{3,8}[ \t]+){11}[a-z]{3,8})")

// seedOrSchemeDetectors mask a seedOrScheme literal assigned to a plain name
// holding a generic word with a plain operator, after a Go type or an
// annotation, which the vendored generic rule sends when its runs are
// under 10 bytes (token = "Bearer <value>", key = "<seed phrase>"). The
// #556 forms, subscripts and concatenations get it from their own
// detectors (orSeedOrScheme).
var seedOrSchemeDetectors = []patternDetector{{
	label: genericLabel,
	re: regexp.MustCompile(plainName(shapedValueWords) + `(?:` + plainAssignOps + `[ \t]*|` + goTypedAssign + `|` +
		annotatedAssign + `)` + quotedValue),
	valid: seedOrScheme, when: seedOrSchemeGate, skip: harmlessPlainName, concat: true,
}}
