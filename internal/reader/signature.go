package reader

import (
	"slices"
	"strings"
)

// notDeclaration are first words of a line that holds a "(" and opens a
// block without declaring a function. A missing one shows one more line of
// the same file, never fewer.
var notDeclaration = []string{
	"if", "else", "elif", "elseif", "elsif", "for", "foreach", "while", "until", "unless", "do",
	"switch", "match", "when", "case", "select", "guard", "try", "catch", "except", "finally",
	"with", "using", "lock", "return", "throw", "await", "yield",
}

// signatureLine returns the first line of the function around line sink in
// any language, or 0 when it finds none within maxScanBytes. It reads
// indentation, like enclosingDef: a declaration is a Python, Ruby or
// Elixir def, or a less indented line with a parameter list that opens a
// body, on its own line, on a later line of the list or on a "{" below.
// Only a sink with no entry point needs it (#843): the source line of any
// other hypothesis already is its handler.
func signatureLine(lines []string, sink int) int {
	indent, _ := indentOf(lines[sink-1])
	opened := false // a "{" or the end of a parameter list was just passed
	scanned := 0
	for n := sink - 1; n >= 1 && scanned <= maxScanBytes; n-- {
		line := lines[n-1]
		scanned += len(line) + 1
		in, code := indentOf(line)
		t := strings.TrimSpace(line)
		if !code || isComment(t) || in > indent || in == indent && !opened {
			continue
		}
		if t == "{" || strings.HasPrefix(t, ")") {
			indent, opened = in, true
			continue
		}
		if isDef(line) || declares(t, opened) || opensLater(lines, n, sink) {
			return n
		}
		indent, opened = in, false
	}
	return 0
}

func isComment(t string) bool {
	return strings.HasPrefix(t, "//") || strings.HasPrefix(t, "/*") || strings.HasPrefix(t, "*")
}

// declares reports whether t, a trimmed line around the sink, starts a
// function whose parameter list ends on it: one that opens its body, or
// whose body the line below opened. A call that takes a block as its
// argument (`list.forEach(x -> {`) leaves a bracket open: no function.
func declares(t string, opened bool) bool {
	if !mayDeclare(t) || bracketDepth(t) > 0 {
		return false
	}
	return opened || opensBody(t) || strings.HasPrefix(t, "function ") || strings.HasPrefix(t, "local function ")
}

// opensLater reports whether line n leaves a parameter list open that
// closes above the sink and then opens a body. A call split over several
// lines around the sink, or closed before it, opens none.
func opensLater(lines []string, n, sink int) bool {
	t := strings.TrimSpace(lines[n-1])
	depth := bracketDepth(t)
	if !mayDeclare(t) || depth <= 0 || opensBody(t) {
		return false
	}
	for m := n + 1; m < sink && m <= n+maxHeaderLines; m++ {
		next := strings.TrimSpace(lines[m-1])
		if depth += bracketDepth(next); depth <= 0 {
			return opensBody(next) || strings.TrimSpace(lines[m]) == "{"
		}
	}
	return false
}

// mayDeclare reports whether t holds a parenthesis and starts like a
// declaration, not like an annotation, a closing brace or a statement.
func mayDeclare(t string) bool {
	if strings.HasPrefix(t, "@") || strings.HasPrefix(t, "}") || !strings.Contains(t, "(") {
		return false
	}
	if strings.HasPrefix(t, "synchronized (") || strings.HasPrefix(t, "synchronized(") {
		return false // the statement; `synchronized void f() {` is a method
	}
	word := strings.FieldsFunc(t, func(r rune) bool { return r == ' ' || r == '\t' || r == '(' || r == ':' })
	return len(word) > 0 && !slices.Contains(notDeclaration, word[0])
}
