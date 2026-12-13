package redact

import "regexp"

// The literal grammar the credential detectors share: the plain (concat.go),
// subscript and compare forms read a value through these pieces, so a fix
// to how a literal ends applies to all of them at once (#548).

// Bodies of a literal quoted with ", ' and `: any character but that quote,
// a backslash or a line break, or a backslash and the character it escapes,
// as closingQuote reads one, so an escaped quote ("a\"b") does not end the
// literal early and hide the literals after it. A final backslash is
// accepted only when no escaped reading closes the literal ("C:\" alone on
// its line).
const (
	dqBody = `(?:[^"\\\r\n]|\\[^\r\n])*\\?`
	sqBody = `(?:[^'\\\r\n]|\\[^\r\n])*\\?`
	btBody = "(?:[^`\\\\\\r\\n]|\\\\[^\\r\\n])*\\\\?"
)

// verbatimBody is a C# verbatim literal's body, @"C:\keys\": a backslash
// escapes nothing there, and "" is a quote.
const verbatimBody = `(?:[^"\r\n]|"")*`

// quotedLiteral is a quoted literal with an optional b, f, r or u prefix,
// or a C# verbatim one.
const quotedLiteral = `(?:@"` + verbatimBody + `"|[bfru]{0,2}(?:"` + dqBody + `"|'` + sqBody + `'|` + "`" + btBody + "`))"

// concatOp joins two literals: "+" in most languages, "." in PHP and Perl,
// "&" in Visual Basic, "||" in SQL (#549). "||" is also a logical or,
// whose literal after it is a fallback value and is judged the same way.
const concatOp = `(?:\+|\.|&|\|\|)`

// concatTail is one more literal of a concatenation.
const concatTail = `(?:[ \t]*` + concatOp + `[ \t]*` + quotedLiteral + `)`

// openParens are the parentheses a value may open with: token = ("…").
const openParens = `(?:\([ \t]*){0,3}`

// quotedValue captures a concatenation of literals as one group, inside
// optional parentheses; the detectors that use it set concat, so each
// literal is judged on its own: the secret in "Bearer " + '<value>' is the
// value, not its prefix (auditor A2 on #231), and a secret followed by
// more literals ('<value>' + 'zz') is masked too.
const quotedValue = openParens + "(" + quotedLiteral + concatTail + "*)"

// literalSource finds a literal and captures its content.
const literalSource = `@"(` + verbatimBody + `)"|[bfru]{0,2}(?:"(` + dqBody + `)"|'(` + sqBody + `)'|` + "`(" + btBody + ")`)"

// literalRe finds each literal of a quotedValue and captures its content.
var literalRe = regexp.MustCompile(literalSource)

// Raw literals, where a backslash escapes nothing: Go's `C:\`, Rust's
// r"C:\", and "C:\" in Visual Basic, SQL and Pascal. JavaScript, C or a
// Python r"a\"b" escape the same quote, and no regular reading tells them
// apart, so a concatenation with a backslash before a quote is read both
// ways and each literal either reading finds is judged (rawLiterals):
// "C:\" + "<value>" hides nothing in Visual Basic, nor "a\"b" + "<value>"
// in C. Neither reading masks less than reading every literal raw did
// before #548.
const rawLiteral = "`[^`\\r\\n]*`|[bfruBFRU]{0,2}\"[^\"\\r\\n]*\"|[bfruBFRU]{0,2}'[^'\\r\\n]*'"

var (
	// rawConcatRe reads a concatenation at the start of the text with raw
	// literals preferred. Its literals and blanks hold no line break, so
	// it stops at the line's end.
	rawConcatRe = regexp.MustCompile(`^(?:` + rawLiteral + `|` + quotedLiteral + `)(?:[ \t]*` + concatOp + `[ \t]*(?:` +
		rawLiteral + `|` + quotedLiteral + `))*`)
	// rawLiteralRe finds each literal of such a reading and captures its
	// content.
	rawLiteralRe = regexp.MustCompile("`([^`\\r\\n]*)`|[bfruBFRU]{0,2}\"([^\"\\r\\n]*)\"|[bfruBFRU]{0,2}'([^'\\r\\n]*)'|" +
		literalSource)
	// rawMarkRe finds a backslash before a quote, where the readings differ.
	rawMarkRe = regexp.MustCompile("\\\\[\"'`]")
)
