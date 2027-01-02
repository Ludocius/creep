package reader

import (
	"bytes"
	"path"
	"regexp"
	"strings"
)

// language names a file's syntax by extension; "" when none is known.
func language(file string) string { return extensions[strings.ToLower(path.Ext(file))] }

var extensions = map[string]string{
	".java": "java", ".cs": "cs", ".kt": "kt", ".kts": "kt", ".scala": "scala", ".go": "go", ".rs": "rs", ".swift": "swift",
	".js": "js", ".jsx": "js", ".mjs": "js", ".cjs": "js", ".ts": "js", ".tsx": "js", ".mts": "js", ".cts": "js",
	".php": "php", ".py": "py", ".rb": "rb", ".ex": "ex", ".exs": "ex",
}

var syntaxes = map[string]syntax{
	"java":  {triple: true, single: 'c', braces: true},
	"cs":    {triple: true, single: 'c', interp: "{", braces: true},
	"kt":    {nested: true, triple: true, single: 'c', interp: "${", braces: true, newline: true},
	"scala": {nested: true, triple: true, single: 'l', interp: "${", braces: true, newline: true},
	"go":    {single: 'c', tick: true, braces: true, newline: true},
	"rs":    {nested: true, single: 'l', lines: true, braces: true},
	"swift": {nested: true, triple: true, interp: `\(`, braces: true, newline: true},
	"js":    {single: 's', tick: true, interp: "${", regex: true, braces: true, newline: true},
	"php":   {single: 's', lines: true, braces: true},
	"py":    {hash: true, triple: true, single: 's'},
	"rb":    {hash: true, single: 's', tick: true, interp: "#{", regex: true},
	"ex":    {hash: true, triple: true, single: 's', interp: "#{"},
}

const (
	name   = `[\pL_$][\pL\pN_$]*`
	params = `\s*\((?:[^()]|\([^()]*\))*\)`
	// typed is a parameter list that cannot be a call's arguments: empty,
	// or every item is a type and a name.
	typed = `\s*\(\s*(?:[\pL_@](?:[^(),<"'+\-=&|!/%]|<[^()"]*>)* (?:\.\.\. ?)?[\pL_$][^()]*)?\)`
)

// A sink this deep, or a header this long, is refused: it bounds the work
// one hostile line can ask for.
const (
	maxBlocks      = 32
	maxHeaderBytes = 1024
)

// declaration matches, in masked code with runs of blanks folded, a block's
// header that declares a named function in its language, and nothing that
// only looks like one.
var declaration = map[string]*regexp.Regexp{
	"java":  regexp.MustCompile(`^(?:(?:public|protected|private|static|final|abstract|synchronized|default|strictfp) )*(?:<[^()=]*> ?)?(?:[\pL_$][\pL\pN_$.<>\[\]?, ]* )?` + name + typed + `(?: ?throws [^()=]*)?$`),
	"cs":    regexp.MustCompile(`^(?:(?:public|protected|private|internal|static|virtual|override|sealed|async|unsafe|extern|new|partial) )*(?:[\pL_][\pL\pN_.<>\[\]?, ]* )?` + name + `(?:<[^()=]*>)?` + typed + `(?: ?: ?(?:base|this)` + params + `)?(?: ?where [^()=]*)?$`),
	"kt":    regexp.MustCompile(`^(?:[a-z]+ )*(?:fun (?:<[^()]*> ?)?[\pL_` + "`" + `][^()={}]*|constructor ?)\(`),
	"scala": regexp.MustCompile(`^(?:(?:private|protected|override|final|implicit|inline|lazy)(?:\[[^\]]*\])? )*def ` + name + `[^={}]*(?:=.*)?$`),
	"go":    regexp.MustCompile(`^func (?:\([^()]*\) ?)?` + name + `(?:\[[^()]*\])?\(`),
	"rs":    regexp.MustCompile(`^(?:pub(?: ?\([^()]*\))? |async |unsafe |const |extern )*fn ` + name),
	"swift": regexp.MustCompile(`^(?:[a-z]+ )*(?:func ` + name + `|init[?!]?)(?:<[^()]*>)?\(`),
	"js": regexp.MustCompile(`^(?:export |default |async )*function ?\*? ?` + name + ` ?(?:<[^()]*>)?\(|` +
		`^(?:export )?(?:const|let|var) ` + name + `(?: ?:[^=]*)? ?= ?(?:async ?)?(?:function ?\*? ?(?:` + name + ` ?)?` + params + `(?: ?:[^=]*)?|` + params + `(?: ?:[^=]*)? ?=>|` + name + ` ?=>)$`),
	"php": regexp.MustCompile(`^(?:(?:public|protected|private|static|final|abstract) )*function &? ?` + name + ` ?\(`),
	"py":  regexp.MustCompile(`^(?:async )?def ` + name),
	"rb":  regexp.MustCompile(`^(?:private |protected |public |private_class_method )?def [\pL_]`),
	"ex":  regexp.MustCompile(`^defp? [\pL_]`),
}

var (
	// method is a JavaScript class method; a call may look the same, so it
	// counts only right inside a class.
	method = regexp.MustCompile(`^(?:(?:public|private|protected|static|override|async|get|set) )*[*#]? ?` + name + ` ?(?:<[^()]*>)?` + params + `(?: ?:[^=]*)?$`)
	// container is a type or module: a sink right inside one is in no
	// function.
	container = regexp.MustCompile(`^(?:[\pL@]+(?:\([^()]*\))? )*(?:class|interface|enum|struct|record|trait|object|impl|mod|module|extension|protocol|namespace|package|actor|union|defmodule|defimpl)\b`)
	// inner is a block that is surely inside the function looked for: a
	// control block, a closure, an initializer or a labeled block.
	inner = regexp.MustCompile(`^(?:if|else|for|foreach|while|do|switch|try|catch|finally|using|lock|fixed|checked|unchecked|unsafe|synchronized|case|default|return|throw|yield|await|new)\b|` +
		`(?:=>|->|[=(,\[:?])$|\bfunction ?` + params + `$|(?:^[^()]*=|\bnew\b).*[\])>\pL\pN_]$`)
	notName = regexp.MustCompile(`^(?:if|else|for|foreach|while|do|switch|try|catch|finally|using|lock|fixed|checked|unchecked|unsafe|synchronized|case|default|return|throw|yield|await|with|super|this)\b ?(?:\(|[\pL]+ ?\(|$)|\bnew ` + name + `[^()]*\(`)
)

// signatureLine returns the first line of the named function around line
// sink, or 0 whenever that is not certain: the slice is then what it was
// before #843. A wrong line is worse than none, because the reader takes it
// for the place a value enters. Comments and strings are blanked first, so
// a repository cannot write a signature in one.
//
// Known misses: C, C++, Perl, Lua, shell and other languages not in
// syntaxes; a body that is one expression, with no block; files with HTML
// around PHP, heredocs, Ruby percent literals, Elixir sigils, raw strings
// of Rust, C# and Swift, or JSX text with an apostrophe, from that line on;
// a function nested in an object literal.
func signatureLine(c codeMap, sink int) int {
	if sink >= c.bad {
		return 0
	}
	if !c.syn.braces {
		return c.indentedDef(sink)
	}
	from := c.starts[sink-1]
	if c.declaresOn(sink) {
		return 0 // the sink's own line already shows its function
	}
	left := maxScanBytes
	for range maxBlocks {
		open := c.openBrace(from, &left)
		if open < 0 {
			return 0
		}
		start, header := c.header(open, &left)
		if left < 0 {
			return 0
		}
		switch {
		case c.declares(header):
			return c.lineOf(start)
		case container.MatchString(header):
			return 0
		case c.lang == "js" && !notName.MatchString(header) && method.MatchString(header):
			return c.methodLine(open, start, &left)
		case header != "" && c.guesses() && !inner.MatchString(header):
			return 0
		}
		from = open
	}
	return 0
}

// guesses reports whether the language declares functions with no keyword,
// so an unknown header may be one.
func (c codeMap) guesses() bool { return c.lang == "java" || c.lang == "cs" || c.lang == "js" }

func (c codeMap) declares(header string) bool {
	return declaration[c.lang].MatchString(header) && (!c.guesses() || !notName.MatchString(header))
}

// declaresOn reports whether line n itself opens a function.
func (c codeMap) declaresOn(n int) bool {
	line := c.line(n)
	for i, b := range line {
		if b == '{' {
			left := maxScanBytes
			_, header := c.header(c.starts[n-1]+i, &left)
			return c.declares(header)
		}
	}
	return false
}

// methodLine is the line of a method header at start, when the block
// around it is a class.
func (c codeMap) methodLine(open, start int, left *int) int {
	outer := c.openBrace(start, left)
	if outer < 0 || open <= outer {
		return 0
	}
	if _, header := c.header(outer, left); *left < 0 || !container.MatchString(header) {
		return 0
	}
	return c.lineOf(start)
}

// openBrace returns the offset of the nearest "{" before from that is
// still open there, or -1.
func (c codeMap) openBrace(from int, left *int) int {
	depth := 0
	for i := from - 1; i >= 0 && *left >= 0; i-- {
		*left--
		switch c.text[i] {
		case '}':
			depth++
		case '{':
			if depth == 0 {
				return i
			}
			depth--
		}
	}
	return -1
}

// header returns the code between the statement before the "{" at open and
// the "{", with its offset and runs of blanks folded. Annotations and
// attributes in front are left out. A header too long to read spends left.
func (c codeMap) header(open int, left *int) (int, string) {
	start := c.headerStart(open, left)
	for n := 1; n > 0 && open-start <= 2*maxHeaderBytes; start += n {
		start = open - len(bytes.TrimLeft(c.text[start:open], " \t\n"))
		n = len(annotation.Find(c.text[start:open]))
	}
	if open-start > maxHeaderBytes {
		*left = -1
		return 0, ""
	}
	return start, strings.Join(strings.Fields(string(c.text[start:open])), " ")
}

func (c codeMap) headerStart(open int, left *int) int {
	depth := 0
	for i := open - 1; i >= 0 && *left >= 0; i-- {
		*left--
		switch b := c.text[i]; {
		case b == ')' || b == ']':
			depth++
		case depth > 0 && (b == '(' || b == '['):
			depth--
		case depth > 0:
		case strings.IndexByte("([;{}", b) >= 0, b == '\n' && c.syn.newline && c.endsAt(i, open):
			return i + 1
		}
	}
	return 0
}

// endsAt reports whether a statement ends at the line end at i, for a
// language that needs no ";": neither side of it asks for more.
func (c codeMap) endsAt(i, open int) bool {
	after := bytes.TrimSpace(c.text[i:min(open, i+maxHeaderBytes)])
	before := bytes.TrimRight(c.text[max(0, i-maxHeaderBytes):i], " \t\n")
	return len(after) > 0 && !carriesOn.Match(after) && !bytes.HasSuffix(before, []byte("=")) &&
		!bytes.HasSuffix(before, []byte(",")) && !bytes.HasSuffix(before, []byte(":"))
}

// carriesOn is how a line that continues a header starts.
var carriesOn = regexp.MustCompile(`^(?:(?:where|throws|rethrows|async)\b|[:=.-])`)

// annotation is one Java annotation, or one C#, Rust or PHP attribute.
var annotation = regexp.MustCompile(`^(?:@[\pL\pN_.]+(?:\s*\((?:[^()]|\([^()]*\))*\))?|#?!?\[[^\[\]]*\])`)

func (c codeMap) line(n int) []byte {
	l := c.text[c.starts[n-1]:]
	return l[:bytes.IndexByte(l, '\n')]
}

func (c codeMap) lineOf(at int) int { return 1 + bytes.Count(c.text[:at], []byte{'\n'}) }

// indentedDef finds the def around line sink by indentation, which these
// languages require or always use. A line indented less than every line
// below it opens the block they are in.
func (c codeMap) indentedDef(sink int) int {
	indent, code := maskedIndent(c.line(sink))
	if !code || declaration[c.lang].Match(bytes.TrimSpace(c.line(sink))) {
		return 0
	}
	scanned := 0
	for n := sink - 1; n >= 1 && scanned <= maxScanBytes; n-- {
		l := c.line(n)
		scanned += len(l) + 1
		in, code := maskedIndent(l)
		if !code || in >= indent || strings.IndexByte(")]}", l[in]) >= 0 {
			continue
		}
		t := bytes.TrimSpace(l)
		if declaration[c.lang].Match(t) {
			return n
		}
		if container.Match(t) {
			return 0
		}
		indent = in
	}
	return 0
}

// maskedIndent is indentOf for a masked line, where a comment is blank.
func maskedIndent(l []byte) (int, bool) {
	t := bytes.TrimLeft(l, " \t")
	return len(l) - len(t), len(t) > 0
}
