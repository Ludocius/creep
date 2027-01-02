package reader

import (
	"bytes"
	"regexp"
	"strings"
	"sync"

	"github.com/Ludocius/creep/internal/repofile"
)

const (
	name = `[\pL_$][\pL\pN_$]*`
	// javaType is a return type, with a blank after it.
	javaType = `[\pL_$][\pL\pN_$.]*(?:<[^()=@]*>[\pL\pN_$.]*)?(?: ?\[\])* `
	// typed is a parameter list that cannot be a call's arguments: empty,
	// or every item is a type and a name.
	typed = `\s*\(\s*(?:[\pL_@](?:[^(),<"'+\-=&|!/%?*^:]|<[^()"]*>)* (?:\.\.\. ?)?[\pL_$][^()]*)?\)`
)

// A sink this deep, or a header this long, is refused: it bounds the work
// one hostile line can ask for.
const (
	maxBlocks      = 32
	maxHeaderBytes = 1024
)

// declaration matches, in masked code with runs of blanks folded, a block's
// header that declares a named function in its language, and nothing that
// only looks like one. In Java the groups are the type parameters, which
// may take in a generic return type, the return type and the name.
var declaration = map[string]*regexp.Regexp{
	"java": regexp.MustCompile(`^(?:(?:public|protected|private|static|final|abstract|synchronized|default|strictfp)\b ?)*(<[^()=]*> ?)?(` + javaType + `)?(` + name + `)` + typed + `(?: ?throws [^()=]*)?$`),
	"go":   regexp.MustCompile(`^func (?:\([^()]*\) ?)?` + name + `(?:\[[^()]*\])?\(`),
	"rs":   regexp.MustCompile(`^(?:pub(?: ?\([^()]*\))? |async |unsafe |const |extern (?:" )?)*fn ` + name),
}

var (
	// container is a type or module: a sink right inside one is in no
	// function. Go declares no named function inside another.
	container = map[string]*regexp.Regexp{
		"java": regexp.MustCompile(`^(?:[^ ()]+(?:\([^()]*\))? )*(?:class|interface|@interface|enum|record) ` + name),
		"go":   regexp.MustCompile(`^type `),
		"rs":   regexp.MustCompile(`^(?:pub(?: ?\([^()]*\))? |unsafe )*(?:struct|enum|union|trait|impl|mod)\b`),
	}
	// javaInner is a Java block that is surely inside the function looked
	// for: a control block, a closure or an initializer. Java declares a
	// function with no keyword, so any other header may be one.
	javaInner = regexp.MustCompile(javaControl + `|^(?:synchronized|default)\b|(?:->|[=(,\[:?])$|^[^()]*=.*[\])>\pL\pN_]$`)
	// rustDoubt is a header that may be the rest of a function's, cut at a
	// brace in its return type, or a function declaration does not read.
	rustDoubt = regexp.MustCompile(`^>|^,.*>|\bfn ` + name)
	control   = regexp.MustCompile(javaControl)
	typeName  = regexp.MustCompile(`(?:^|\s)(?:class|enum|record)\s+(` + name + `)`)
)

const javaControl = `^(?:if|else|for|while|do|switch|try|catch|finally|case|return|throw|yield|assert|this|super)\b|^synchronized ?\(|\binstanceof\b|\bnew `

// signatures returns the finder for one file: signatureLine on the redacted
// lines, when it gives the same line on the raw ones, or 0. Redaction can
// take the end of a comment with a secret, and text then passes for code.
// Only the comparison uses the raw content: every line the reader gets is a
// redacted one. Each side is masked at most once, and only when asked.
func signatures(content []byte, redacted []string, file string) func(sink int) int {
	masked := sync.OnceValues(func() (sent, raw codeMap) {
		sent, ok := maskCode(redacted, file)
		if ok {
			raw, _ = maskCode(repofile.EscapeLines(splitLines(string(content))), file)
		}
		return sent, raw
	})
	return func(sink int) int {
		sent, raw := masked()
		if sink < 1 || sink > len(sent.starts) || len(sent.starts) != len(raw.starts) {
			return 0
		}
		line := signatureLine(sent, sink)
		if line == 0 || line != signatureLine(raw, sink) {
			return 0
		}
		return line
	}
}

// signatureLine returns the first line of the named function around line
// sink, or 0 when it is not sure: the slice is then what it was before
// #843. A wrong line is worse than none, because the reader takes it for
// the place a value enters.
//
// Known misses: every language not in languages; the lines after something
// maskCode does not model; a header after a long comment (2*maxHeaderBytes);
// a Java function whose return type has an annotation; and a Java
// constructor with no parameter, maxScanBytes or more into its class.
func signatureLine(c codeMap, sink int) int {
	if sink >= c.bad || c.declaresOn(sink) {
		return 0 // a sink on its function's own line already shows it
	}
	from, left := c.starts[sink-1], maxScanBytes
	for range maxBlocks {
		open := c.openBrace(from, &left)
		if open < 0 {
			return 0
		}
		start, header := c.header(open, &left)
		switch {
		case left < 0, container[c.lang].MatchString(header):
			return 0
		case c.declares(start, header, &left):
			return c.lineOf(start)
		case c.lang == "java" && header != "" && !javaInner.MatchString(header),
			c.lang == "rs" && rustDoubt.MatchString(header):
			return 0
		}
		from = open
	}
	return 0
}

// declares reports whether header, at start, declares a named function. In
// Java one with no return type and no parameter may be an enum constant
// with a body, so it must have the name of the type around it.
func (c codeMap) declares(start int, header string, left *int) bool {
	m := declaration[c.lang].FindStringSubmatch(header)
	if m == nil || c.lang != "java" {
		return m != nil
	}
	if control.MatchString(header) {
		return false
	}
	typed := m[2] != "" || strings.Contains(strings.TrimSpace(m[1]), "> ")
	if typed || !strings.Contains(strings.ReplaceAll(header, " ", ""), "()") {
		return true
	}
	outer := c.openBrace(start, left)
	if outer < 0 {
		return false
	}
	t := typeName.FindSubmatch(c.text[c.headerStart(outer, left):outer])
	return *left >= 0 && t != nil && string(t[1]) == m[3]
}

// declaresOn reports whether line n itself opens a function.
func (c codeMap) declaresOn(n int) bool {
	line := c.text[c.starts[n-1]:]
	i := bytes.IndexByte(line[:bytes.IndexByte(line, '\n')], '{')
	if i < 0 {
		return false
	}
	left := maxScanBytes
	start, header := c.header(c.starts[n-1]+i, &left)
	return !container[c.lang].MatchString(header) && c.declares(start, header, &left)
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

// headerStart returns the offset after the statement or block before open.
// A Go block opens on the line its header ends on, so there a line end
// outside brackets ends the search.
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
		case strings.IndexByte("([;{}", b) >= 0, b == '\n' && c.lang == "go":
			return i + 1
		}
	}
	return 0
}

// annotation is one Java annotation or one Rust attribute.
var annotation = regexp.MustCompile(`^(?:@[\pL\pN_.]+(?:\s*\((?:[^()]|\([^()]*\))*\))?|#!?\[(?:[^\[\]]|\[[^\[\]]*\])*\])`)

func (c codeMap) lineOf(at int) int { return 1 + bytes.Count(c.text[:at], []byte{'\n'}) }
