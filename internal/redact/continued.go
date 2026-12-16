package redact

import (
	"regexp"
	"strings"
)

// Values that start on the line after their key (#556): a heredoc or
// nowdoc's first line, and a concatenation continued on the next line.
// Every repeat before the line break is bounded, so a match stays within
// chunkOverlap (TestChunkOverlapBound): the name, its blanks and the
// literals on the key's line.

// boundedKey is a plain name or a subscript holding one of words, its
// optional closing quote and the blanks before its operator, in at most
// a few hundred bytes.
func boundedKey(words string) string {
	name := `[A-Za-z0-9_.-]{0,64}` + words + `[A-Za-z0-9_.-]{0,64}`
	return `(?i)(?:` + name + `["'` + "`" + `]?|\[[ \t]{0,8}[:"'` + "`" + `]?` + name + `["'` + "`" + `]?[ \t]{0,8}\])[ \t]{0,8}`
}

// heredocValue is a heredoc or nowdoc opened after the operator (PHP's
// <<<EOT and <<<'EOT', Ruby's <<~EOS, the shell's <<-EOF) and captures its
// first line, blanks before it left out. Only the first line is read.
const heredocValue = `(?:=|:=|\.=)[ \t]{0,8}<<[<~-]?[ \t]{0,8}["']?[A-Za-z_][A-Za-z0-9_]{0,32}["']?[^\r\n]{0,64}\r?\n` +
	`[ \t]*([^ \t\r\n][^\r\n]{0,511})`

// boundedLiteral is a quotedLiteral of at most 128 characters.
var boundedLiteral = strings.ReplaceAll(quotedLiteral, ")*", "){0,128}")

// boundedTypeLead is a type between a name and its "=", bounded: Visual
// Basic's As String, T-SQL's NVARCHAR(100), Go's string (declaredType,
// goTypedAssign) and an annotation, : str or : Optional[str]
// (annotatedAssign), up to and with the "=" (tester T1 on #604).
const boundedTypeLead = `(?:[ \t]{1,8}(?:as[ \t]{1,8})?\*?[A-Za-z_][A-Za-z0-9_.]{0,64}(?:[ \t]{0,8}\([ \t]{0,8}[A-Za-z0-9]{1,8}` +
	`(?:[ \t]{0,8},[ \t]{0,8}[0-9]{1,4})?[ \t]{0,8}\))?|:[ \t]{0,8}[A-Za-z_][A-Za-z0-9_.]{0,64}(?:[\[<][^=:()\r\n]{0,64}[\]>])?\??)[ \t]{0,8}=`

// continuedValue is a concatenation whose next literal is on the next
// line: after an operator at the end of the key's line ("a" +), before
// one that opens the next line (+ "…"), or after a line continuation, a
// backslash or Visual Basic's " _". Its literals on the key's line, if any,
// are at most three. The operator may follow a declared type or an
// annotation (boundedTypeLead).
var continuedValue = `(?:` + plainAssignOps + `|` + compoundOps + `|` + boundedTypeLead + `)[ \t]{0,8}(?:\([ \t]{0,8}){0,3}((?:` + boundedLiteral +
	`(?:[ \t]{0,8}` + concatOp + `[ \t]{0,8}` + boundedLiteral + `){0,2})?[ \t]{0,8}` +
	`(?:` + concatOp + `[ \t]{0,8}(?:[\\_][ \t]{0,8})?\r?\n[ \t]*|(?:[\\_][ \t]{0,8})?\r?\n[ \t]*` + concatOp + `[ \t]*|[\\_][ \t]{0,8}\r?\n[ \t]*)` +
	`(?:\([ \t]*){0,3}` + quotedLiteral + concatTail + `*)`

// The gates open only where a value can start on the next line, so a bit
// shift (x << 2) or a line ending in "+" before code does not run these
// detectors over the file: their bounded repeats cost more than the
// single-line detectors (#607).
var (
	heredocGate   = regexp.MustCompile(`=[ \t]*<<[<~-]?[ \t]*["']?[A-Za-z_]`)
	continuedGate = regexp.MustCompile(`["'` + "`" + `][ \t]*(?:` + concatOp + `[ \t]*)?(?:[\\_][ \t]*)?\r?\n[ \t]*(?:` + concatOp +
		`[ \t]*)?[ \t(]*` + gatePrefix + "[\"'`]|[=:(][ \t]*[\\\\_][ \t]*\r?\n|" +
		`[=:(][ \t]*\r?\n[ \t]*` + concatOp + `[ \t(]*` + gatePrefix + "[\"'`]")
)

// continuedDetectors judge a heredoc's first line whole, as a lone
// literal, and each literal of a continued concatenation, with the rule of
// the key word, as assignDetectors do (genericLone under a generic word,
// and joinedProse only under a key that names text, #683).
var continuedDetectors = []patternDetector{
	{
		label: passwordLabel, re: regexp.MustCompile(boundedKey(anyValueWords) + heredocValue),
		valid: notPlaceholder, when: heredocGate, skip: harmlessAssignName,
	},
	{
		label: genericLabel, re: regexp.MustCompile(boundedKey(shapedValueWords) + heredocValue),
		valid: orSeedOrScheme(genericLone), when: heredocGate, skip: harmlessAssignName,
	},
	{
		label: passwordLabel, re: regexp.MustCompile(boundedKey(anyValueWords) + continuedValue),
		valid: notPlaceholder, when: continuedGate, skip: harmlessAssignName, concat: true,
	},
	{
		label: genericLabel, re: regexp.MustCompile(boundedKey(shapedValueWords) + continuedValue),
		valid: orSeedOrScheme(genericShape), spare: unlessSeedOrScheme(joinedProse), alone: orSeedOrScheme(genericLone),
		when: continuedGate, skip: harmlessAssignName,
		concat: true,
	},
}
