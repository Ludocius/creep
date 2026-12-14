package discover

import (
	"math/rand/v2"
	"strings"
)

// perlGen writes small multi-line Perl snippets from the constructs the
// Perl line scanner models (#614): quotes, q qq qw qx qr m s tr y with
// assorted delimiters, "/", heredocs of every form, <...>, POD, sub
// prototypes and attributes, $', a'b, -s, {s} and =>. Each statement is
// meant to compile under perl -c, so that perl reaches the marker line
// the differential test appends; a statement that does not only makes
// that case inconclusive. Its words never spell a Perl keyword that runs
// code at compile time (BEGIN, use, no...), and perlCaseSafe checks it.
type perlGen struct{ r *rand.Rand }

func newPerlGen(seed uint64) *perlGen { return &perlGen{rand.New(rand.NewPCG(seed, 614))} }

func (g *perlGen) pick(s ...string) string { return s[g.r.IntN(len(s))] }

func (g *perlGen) oneIn(n int) bool { return g.r.IntN(n) == 0 }

// snippet joins one to three statements on one line or across lines;
// after a heredoc or POD the next statement starts a new line.
func (g *perlGen) snippet() string {
	var b strings.Builder
	if g.oneIn(8) { // perl drops a UTF-8 BOM before the first line (#630 A1)
		b.WriteString(utf8BOM)
		if g.oneIn(2) { // so POD may open on line 1, the #630 A1 shape
			b.WriteString(g.pick("=pod;", "=cut", "=head1 x") + "\n" + g.pick("", "'\n") + "=cut\n")
		}
	}
	n := 1 + g.r.IntN(3)
	for i := range n {
		s, endsLine := g.statement()
		b.WriteString(s)
		if i == n-1 {
			break
		}
		if endsLine || g.oneIn(2) {
			b.WriteByte('\n')
		} else {
			b.WriteByte(' ')
		}
	}
	return b.String()
}

// statement returns one statement and whether the next must start a line.
func (g *perlGen) statement() (string, bool) {
	switch g.r.IntN(15) {
	case 0, 1:
		return "my $v = " + g.quoted() + ";" + g.comment(), false
	case 2:
		return "$v =~ " + g.match() + ";" + g.comment(), false
	case 3:
		return "$v =~ " + g.subst() + ";" + g.comment(), false
	case 4:
		return "$v =~ " + g.trans() + ";" + g.comment(), false
	case 5, 6:
		return g.heredoc(), true
	case 7:
		return g.pod()
	case 8:
		return g.sub(), false
	case 9:
		return g.angle(), false
	case 10:
		return g.oddWord(), false
	case 11:
		return g.hashKey(), false
	case 12:
		return g.fatComma(), false
	case 13:
		return g.division(), false
	}
	return g.interpolated()
}

func (g *perlGen) comment() string {
	if !g.oneIn(4) {
		return ""
	}
	return g.pick(" # '", ` # "`, " # {", " # q(", " # <<EOF", " #")
}

// delims returns an opening and closing delimiter; "#" only right after
// the operator, as a blank would make it a comment.
func (g *perlGen) delims() (byte, byte) {
	const pairs = "{}()[]<>"
	d := g.pick("/", "!", "|", ",", "#", "'", `"`, ":", "?", "{", "(", "[", "<")[0]
	if i := strings.IndexByte(pairs, d); i >= 0 {
		return d, pairs[i+1]
	}
	return d, d
}

// gap is what separates an operator from its delimiter, or the two
// bodies of a bracketed s or tr.
func (g *perlGen) gap(open byte) string {
	if open == '#' {
		return ""
	}
	return g.pick("", "", "", " ", "\n", " # c\n", "\n=pod\n\n=cut\n")
}

// quoteOp writes op, its delimiter and one body ending at the closing
// delimiter.
func (g *perlGen) quoteOp(op string, kind byte) string {
	open, close := g.delims()
	return op + g.gap(open) + string(open) + g.body(open, close, kind) + string(close)
}

func (g *perlGen) quoted() string {
	switch g.r.IntN(7) {
	case 0:
		return "'" + g.body('\'', '\'', 's') + "'"
	case 1:
		return `"` + g.body('"', '"', 's') + `"`
	case 2:
		return "`" + g.body('`', '`', 's') + "`"
	}
	op := g.pick("q", "qq", "qw", "qx")
	if op == "qw" {
		return g.quoteOp(op, 'w')
	}
	return g.quoteOp(op, 's')
}

func (g *perlGen) match() string {
	if g.oneIn(3) {
		return "/" + g.body('/', '/', 'm') + "/" + g.pick("", "i", "x", "s")
	}
	return g.quoteOp(g.pick("m", "qr"), 'm') + g.pick("", "i", "x", "s", "g")
}

// twoPart writes s or tr: two bodies between three delimiters, or two
// bracketed bodies with a gap between them.
func (g *perlGen) twoPart(op string, kind byte, second string) string {
	open, close := g.delims()
	head := op + g.gap(open) + string(open) + g.body(open, close, kind) + string(close)
	if open == close {
		return head + noDelim(second, open, close) + string(close)
	}
	open2, close2 := g.delims()
	if open2 == '#' {
		open2, close2 = '{', '}'
	}
	return head + g.gap(open) + string(open2) + noDelim(second, open2, close2) + string(close2)
}

// noDelim returns s, or "b" when s holds a delimiter.
func noDelim(s string, open, close byte) string {
	if strings.ContainsAny(s, string([]byte{open, close})) {
		return "b"
	}
	return s
}

func (g *perlGen) subst() string {
	if g.oneIn(5) {
		return g.twoPart("s", 'm', " 1 ") + "e"
	}
	return g.twoPart("s", 'm', g.pick("", "b", "a'b", `x"`, "c#d")) + g.pick("", "g", "i", "r")
}

func (g *perlGen) trans() string {
	return g.twoPart(g.pick("tr", "y"), 't', g.pick("", "b", "xy")) + g.pick("", "d", "c", "r", "s")
}

// body is the text of a string (kind 's'), a qw list ('w'), a regex
// ('m') or a transliteration ('t'). It never holds an unescaped
// delimiter, "$" or "@" (no interpolation), and brackets nest only as
// the delimiters themselves; a regex holds no metacharacter perl would
// reject.
func (g *perlGen) body(open, close byte, kind byte) string {
	var b strings.Builder
	for range g.r.IntN(5) {
		var tok string
		switch kind {
		case 's':
			tok = g.pick("a", "b", " ", "'", `"`, "`", "#", ";", ",", "=", "/", "!", ":", "\n", "\n=pod\n", "\n=cut\n", "<", ">", "(", "[", "{")
		case 'w':
			tok = g.pick("a", "b", " ", "\n", "'", `"`, "#", ",")
		default:
			tok = g.pick("a", "b", " ", "'", `"`, "#", ";", ",", "=", "\n", "/", "!", ":")
		}
		if kind == 't' && strings.ContainsAny(tok, "\n=") {
			tok = "x"
		}
		if strings.ContainsAny(tok, string([]byte{open, close})) {
			tok = g.pick("\\"+string(close), "z")
			if kind == 'w' || kind == 't' {
				tok = "z"
			}
		}
		b.WriteString(tok)
	}
	if open != close && (kind == 's' || kind == 'w' || open != '{') && g.oneIn(3) {
		b.WriteString(string(open) + "a" + string(close))
	}
	return b.String()
}

// heredoc writes a print of one or two heredocs, maybe with code after
// them on the line, then each body and terminator.
func (g *perlGen) heredoc() string {
	names := []string{"EOF", "EOT"}
	n := 1 + g.r.IntN(2)
	ops := make([]string, n)
	var bodies strings.Builder
	for i := range n {
		name := names[i]
		form := g.pick("<<%", `<<"%"`, "<<'%'", `<< "%"`, `<<\%`, "<<~%", `<<~"%"`, "<<`%`")
		ops[i] = strings.Replace(form, "%", name, 1)
		lines := []string{"a ' b", `"`, "=pod", "q{", "}", "#", name + ";", names[1-i], "", " " + name, name + " "}
		indent := ""
		if strings.HasPrefix(form, "<<~") {
			// An indented line holding only the name would end the body.
			indent, lines = "  ", lines[:len(lines)-2]
		}
		for range g.r.IntN(4) {
			bodies.WriteString(indent + g.pick(lines...) + "\n")
		}
		bodies.WriteString(indent + name)
		if i < n-1 {
			bodies.WriteByte('\n')
		}
	}
	lead, tail := g.pick("print ", "print STDOUT "), ";"
	if n == 1 && g.oneIn(3) {
		lead, tail = "my $h = lc(", ");"
	}
	if g.oneIn(3) {
		tail += g.pick(" my $w = '", " my $w = 'x';", " # '", ` print "a";`)
		if strings.HasSuffix(tail, "'") {
			tail += "';"
		}
	}
	return lead + strings.Join(ops, ", ") + tail + "\n" + bodies.String()
}

// pod writes POD where a statement starts, or "=word" lines after a
// term, where perl 5.38 reads "=" as an operator.
func (g *perlGen) pod() (string, bool) {
	var b strings.Builder
	b.WriteString(g.pick("=pod", "=head1 x", "=over", "=item a", "=begin x", "=for x"))
	for range g.r.IntN(3) {
		b.WriteString("\n" + g.pick("a ' b", `"`, "q{", "", "=item b", "=end x", "=cutx", " =cut"))
	}
	b.WriteString("\n" + g.pick("=cut", "=cut x"))
	if !g.oneIn(4) {
		return "1;\n" + b.String(), true
	}
	return "my $p = $v\n" + b.String(), true
}

func (g *perlGen) sub() string {
	var b strings.Builder
	b.WriteString(g.pick("sub f", "sub g", "sub s", "sub y", "sub q", "sub tr", "my $c = sub"))
	if g.oneIn(3) {
		b.WriteString(g.pick(" ", "\n", ""))
		b.WriteByte('(')
		for range g.r.IntN(4) {
			b.WriteString(g.pick("$", "@", "%", ";", `\`, "&", "*", "+", "'", `"`, "#", " ", "[", "]", "{", "/"))
		}
		b.WriteByte(')')
	}
	if g.oneIn(3) {
		b.WriteString(g.pick(" :lvalue", " : method", " :prototype($)", " :prototype(')", " :prototype(\")", "\n:lvalue"))
	}
	b.WriteString(g.pick(" { 1 }", "\n{ 1 }", " { '}' }"))
	if strings.HasPrefix(b.String(), "my") {
		b.WriteByte(';')
	}
	return b.String()
}

func (g *perlGen) angle() string {
	return g.pick("my @g = <*.c>;", "my $l = <STDIN>;", "my $c = $v < 2 ? 1 : 0;",
		"my $c = 1 < 2 && 3 > 2;", "my @g = <x'y>;", "my $c = $v <\n2;", "my $c = $v<2; # >",
		"my @g = <a\"b>;", "my $c = $v < 1 || $v > 3;")
}

// oddWord covers $', the old package separator and filetests.
func (g *perlGen) oddWord() string {
	return g.pick("my $p = $';", `my $p = "x$'";`, "my $p = $' . 'a';", "$main'v = 1;",
		"my $w = $main'v;", `my $w = "$main'v";`, "my $n = -s $0;", "my $n = -s 'a';",
		"my $n = -s;", "my $n = -s($0);", "my $n = -s _;", "my $n = -e '/';",
		"my $n = -s / 2;", "my $n = -s\n'a';", "my $n = (-s $0) / 2;")
}

func (g *perlGen) hashKey() string {
	blank := func() string { return g.pick("", "", " ", "\t", "\n") }
	word := func() string { return g.pick("s", "y", "q", "m", "tr", "qq", "qw", "qx", "qr", "x", "-s") }
	key := "$h{" + blank() + word() + blank() + "}"
	return g.pick(key+" = 1;", "my $k = "+key+";", "$h->{"+word()+"} = 2;", key+"{"+word()+"} = 3;")
}

func (g *perlGen) fatComma() string {
	word := g.pick("s", "y", "q", "m", "tr", "qw", "qx", "x")
	return "my %f = (" + word + g.pick("", " ", "\n", " # c\n", "\t") + "=> 1);"
}

func (g *perlGen) division() string {
	return g.pick("my $d = $v / 2;", "my $d = $v / 2 / 4; # /", "my $d = time / 2;",
		"my @p = split /,/, $v;", "my $d = ($v) / 2;", "my $d = $h{x} / 2; # '",
		"my $d = f() / 2;", "$v /= 2;", "my $d = $v/2; # '", "my $d = 4\n/ 2;",
		"my $d = $v\n/ 2;", "my $d = $v / 2; # '\n")
}

// interpolated covers code inside a string, including the #613 A1
// heredoc inside an interpolated block, which ends its line.
func (g *perlGen) interpolated() (string, bool) {
	switch g.r.IntN(6) {
	case 0:
		return "my $s = \"@{[ <<EOF ]}\";\n" + g.pick("'", "a", `"`) + "\nEOF", true
	case 1:
		return "my $s = \"${\\ <<EOF}\";\n" + g.pick("'", "a") + "\nEOF", true
	}
	return g.pick(`my $s = "@{[ 1 ]}";`, `my $s = "${\ 'x'}";`, `my $s = "@{[ q{a} ]}";`,
		`my $s = "a @{[ 'b' ]} c";`), false
}
