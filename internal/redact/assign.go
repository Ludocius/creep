package redact

import (
	"regexp"
	"strings"
)

// The assignment forms the vendored rules and the plain concatenation
// detectors do not read (#556): a declaration with a type
// (DECLARE @token NVARCHAR(100) = '…', Dim token As String = "…"), a
// compound assignment (token += "…", $token .= 'a' . '…'), a fallback
// after a value that is not a literal (os.getenv("X") || "…"), a
// conversion call around the literal (str("…")), a prefixed literal
// (u8"…", L"…", $@"…", N'…'), a heredoc and a concatenation continued on
// the next line.

// compoundOps are the compound assignments that append to a value: "+=",
// Scala's "++=", PHP's ".=", Visual Basic's "&=" and D's "~=".
const compoundOps = `(?:\+\+?=|\.=|&=|~=)`

// declaredType is a declared type between a name and its "=": T-SQL's
// NVARCHAR(100) or AS VARCHAR(MAX), Visual Basic's As String. A bare type
// with no size and no "As" is Go's, which goTypedAssign reads.
const declaredType = `[ \t]+(?:as[ \t]+[A-Za-z_][A-Za-z0-9_.]*(?:[ \t]*` + typeSize + `)?|[A-Za-z_][A-Za-z0-9_]*[ \t]*` +
	typeSize + `)[ \t]*=[ \t]*`

// typeSize is a SQL type's size: (100), (MAX), (10, 2).
const typeSize = `\([ \t]*[A-Za-z0-9]{1,8}(?:[ \t]*,[ \t]*[0-9]{1,4})?[ \t]*\)`

// fallbackLead is a value that is not a literal and the fallback operator
// after it: os.getenv("X") ||, process.env.X ??, cfg.get("t") ?:, x or,
// a method chain (cfg.get("a").get("b") ||) and PowerShell's $env:X ??
// (tester T2 on #604).
const fallbackLead = `[A-Za-z_$][A-Za-z0-9_.$]{0,128}(?::[A-Za-z_][A-Za-z0-9_]{0,64})?` +
	`(?:\[[^\]\r\n]{0,64}\]|\([^()\r\n]{0,128}\)|\.[A-Za-z_][A-Za-z0-9_]{0,64}){0,6}` +
	`[ \t]*(?:\|\||\?\?|\?:|&&|or\b)[ \t]*`

// wrapLead is a conversion call around the literal: str("…"), String("…"),
// String::from("…"), new String("…"), []byte("…"), SecretStr("…"),
// Buffer.from("…"). Any other call is a lookup far more often
// (getenv("API_TOKEN")), whose argument is a name and stays readable.
const wrapLead = `(?:(?:new[ \t]+)?(?:[A-Za-z_][A-Za-z0-9_]*(?:\.|::))*` +
	`(?:str|string|bytes?|bytearray|unicode|text|from|secret[a-z]*|secure[a-z]*|some|ok)|\[\]byte)[ \t]*\([ \t]*`

// leadValue is a quotedValue, after a fallbackLead or a wrapLead or not.
const leadValue = `(?:` + fallbackLead + `|` + wrapLead + `)?` + quotedValue

// prefixedValue is a quotedValue whose first literal has a prefix or is
// verbatim, which the vendored rules do not read.
const prefixedValue = openParens + `((?:` + verbatimOpen + verbatimBody + `"|(?:u8|[bfruBFRULNE$]{1,2})(?:"` + dqBody +
	`"|'` + sqBody + `'|` + "`" + btBody + "`))" + concatTail + `*)`

// assignForm matches a plain name or a subscript holding one of words and
// a value in one of the forms above. A plain "=" and a lone literal stay
// with the rules that read them; a lead or a prefix must come first.
func assignForm(words string) string {
	name := `(?i)(?:` + strings.TrimPrefix(plainName(words), `(?i)`) + `|` + strings.TrimPrefix(subscriptPath(words), `(?i)`) + `[ \t]*)`
	return name + `(?:(?:` + compoundOps + `[ \t]*|` + declaredType + `)` + leadValue +
		`|` + plainAssignOps + `[ \t]*(?:(?:` + fallbackLead + `|` + wrapLead + `)` + quotedValue + `|` + prefixedValue + `)` +
		`|===?[ \t]*` + prefixedValue + `)`
}

// genericSingle is genericShape for a literal these detectors read alone
// or joined: a literal that reads as prose or a URL is kept, as in a
// concatenation (#547), since no vendored rule judged these forms before.
func genericSingle(v string) bool {
	return genericShape(v) && !proseOrURL(v)
}

// genericLone is genericSingle for a literal that nothing joins, which
// must also have loneShape (#612).
func genericLone(v string) bool {
	return genericSingle(v) && loneShape(v)
}

// loneShape keeps genericSingle's verdict for a literal that nothing joins
// unless the vendored generic rule sends the same literal after a plain
// "=" as code: it has no tokenRun, and one of its runs holds code
// punctuation (codePunct). A literal of short runs and nothing else (a
// seed phrase, "Bearer abc123def") stays masked, as before #612.
func loneShape(v string) bool {
	return tokenRun(v) || !codePunct(v)
}

// tokenRun reports a run of 10 bytes or more with no blank and no
// interpolation in a literal. The vendored generic rule masks a single
// literal after a plain "=" only when its value holds such a run of word
// characters, ".", "=" and "-", or "+" and "/" after a leading letter or
// digit. Any other character in the run (a leading "+", ":", "!") still
// makes it a token: a random key may hold one, and the rule's narrower
// classes would send it (limits.go).
func tokenRun(v string) bool {
	for _, f := range literalRuns(v) {
		if len(f) >= 10 {
			return true
		}
	}
	return false
}

// codePunct reports a literal one of whose runs holds an ASCII character
// outside both value classes of the vendored generic rule (word
// characters, ".", "=", "-", "+" and "/"): ":" in
// f"tenant:{tenant_id}:settings", "," and "!" in "Hello, world!", "*"
// and "?" in SQL. A character beyond ASCII is not one, so a phrase in
// another script stays masked.
func codePunct(v string) bool {
	for _, f := range literalRuns(v) {
		if strings.IndexFunc(f, outsideValueClasses) >= 0 {
			return true
		}
	}
	return false
}

// literalRuns splits a literal at its blanks and interpolations.
func literalRuns(v string) []string {
	return strings.Fields(interpolationRe.ReplaceAllString(v, " "))
}

// outsideValueClasses reports an ASCII character that is neither a word
// character nor ".", "=", "-", "+" or "/".
func outsideValueClasses(r rune) bool {
	switch {
	case r >= 0x80, r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		return false
	}
	return !strings.ContainsRune("_.=-+/", r)
}

// harmlessAssignName judges the name a match starts with: a subscript's
// keys as harmlessKey does, a plain name as harmlessPlainName does.
func harmlessAssignName(prefix string) bool {
	if strings.HasPrefix(prefix, "[") {
		return harmlessKey(prefix)
	}
	return harmlessPlainName(prefix)
}

// assignDetectors judge each literal of a value in an assignment form
// (#556) with the rule of its key word: anything but a placeholder under a
// password or secret word, genericShape under the generic words,
// genericLone for a literal nothing joins (#612) and joinedProse for one
// joined to another (#608) under a key that names text (textKey, #683):
// under one that names a credential a joined literal of common words is
// masked, as a passphrase would be. They have no gate: a gate for these forms
// opens on most code and cost more over a whole file than the detectors
// over its chunks, and it could not be stopped (#607).
var assignDetectors = []patternDetector{
	{
		label: passwordLabel, re: regexp.MustCompile(assignForm(anyValueWords)),
		valid: notPlaceholder, skip: harmlessAssignName, concat: true,
	},
	{
		label: genericLabel, re: regexp.MustCompile(assignForm(shapedValueWords)),
		valid: orSeedOrScheme(genericShape), spare: unlessSeedOrScheme(joinedProse), alone: orSeedOrScheme(genericLone),
		skip: harmlessAssignName, concat: true,
	},
}
