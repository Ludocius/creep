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

// literalPrefix is the prefix a literal may carry: Python's b, f, r and u
// in either case, C++'s u8, L and U, C#'s interpolated $, T-SQL's N and
// PostgreSQL's E (#556). verbatimOpen opens a C# verbatim literal,
// interpolated or not (@"…", $@"…", @$"…").
const (
	literalPrefix = `(?:u8|[bfruBFRULNE$]{0,2})`
	verbatimOpen  = `(?:\$@|@\$?)"`
)

// quotedLiteral is a quoted literal with an optional literalPrefix, or a
// C# verbatim one.
const quotedLiteral = `(?:` + verbatimOpen + verbatimBody + `"|` + literalPrefix + `(?:"` + dqBody + `"|'` + sqBody + `'|` + "`" + btBody + "`))"

// concatOp joins two literals: "+" in most languages, "." in PHP and Perl,
// "&" in Visual Basic, "||" in SQL (#549), ".." in Lua, "~" in D, "<>" in
// Elixir and "++" in Haskell (#556). "||", "&&", "??", "?:" and "or" are
// also logical operators, whose literal after them is a fallback value and
// is judged the same way.
const concatOp = `(?:\+\+?|\.\.?|&&?|\|\||~|<>|\?\?|\?:|or\b)`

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
const literalSource = verbatimOpen + `(` + verbatimBody + `)"|` + literalPrefix + `(?:"(` + dqBody + `)"|'(` + sqBody + `)'|` + "`(" + btBody + ")`)"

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
const rawLiteral = "`[^`\\r\\n]*`|" + literalPrefix + "\"[^\"\\r\\n]*\"|" + literalPrefix + "'[^'\\r\\n]*'"

var (
	// rawConcatRe reads a concatenation at the start of the text with raw
	// literals preferred. Its literals and blanks hold no line break, so
	// it stops at the line's end.
	rawConcatRe = regexp.MustCompile(`^(?:` + rawLiteral + `|` + quotedLiteral + `)(?:[ \t]*` + concatOp + `[ \t]*(?:` +
		rawLiteral + `|` + quotedLiteral + `))*`)
	// rawLiteralRe finds each literal of such a reading and captures its
	// content.
	rawLiteralRe = regexp.MustCompile("`([^`\\r\\n]*)`|" + literalPrefix + "\"([^\"\\r\\n]*)\"|" + literalPrefix + "'([^'\\r\\n]*)'|" +
		literalSource)
	// rawMarkRe finds a backslash before a quote, where the readings differ.
	rawMarkRe = regexp.MustCompile("\\\\[\"'`]")
)
