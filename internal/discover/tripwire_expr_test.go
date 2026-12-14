package discover

import (
	"strings"
	"testing"
)

// #585, #622: an expression row matches the spellings the Actions
// evaluator reads as the same context (blanks between tokens, any letter
// case, index syntax, a call in any case) and nothing it reads as another
// one.
func TestExprRowMatches(t *testing.T) {
	tests := []struct {
		name, token, line string
		want              bool
	}{
		{"one blank", "${{ github.event.issue.title", "echo ${{ github.event.issue.title }}", true},
		{"no blank", "${{ github.event.issue.title", "echo ${{github.event.issue.title}}", true},
		{"many blanks", "${{ github.event.issue.title", "echo ${{       github.event.issue.title }}", true},
		{"tab", "${{ github.event.issue.title", "echo ${{\tgithub.event.issue.title }}", true},
		{"tabs and blanks", "${{ github.event.issue.title", "echo ${{ \t \t github.event.issue.title }}", true},
		{"line break", "${{ github.event.issue.title", "echo \"${{\n  github.event.issue.title\n}}\"", true},
		{"crlf", "${{ github.event.issue.title", "echo ${{\r\n github.event.issue.title }}", true},
		{"vertical tab and form feed", "${{ github.event.issue.title", "${{\v\fgithub.event.issue.title", true},
		{"upper case", "${{ github.event.issue.title", "echo ${{ GITHUB.EVENT.ISSUE.TITLE }}", true},
		{"mixed case", "${{ github.event.pull_request.head.ref", "${{ GitHub.Event.Pull_Request.Head.Ref }}", true},
		{"index syntax", "${{ github.event.issue.title", "${{ github.event['issue']['title'] }}", true},
		{"index then dot", "${{ github.event.issue.title", "${{ github['event']['issue'].title }}", true},
		{"index upper case", "${{ github.head_ref", "${{ GITHUB['HEAD_REF'] }}", true},
		{"last name is a prefix", "${{ github.event.commits", "${{ github.event.commits[0].message }}", true},
		{"last index is a prefix", "${{ github.event.commits", "${{ github.event['commits'][0]['message'] }}", true},
		{"open property dot", "${{ github.event.head_commit.author.", "${{ github.event.head_commit.author.email }}", true},
		{"open property index", "${{ github.event.head_commit.author.", "${{ github.event.head_commit.author['name'] }}", true},
		{"second expression", "${{ github.head_ref", "${{ github.sha }} ${{ github.head_ref }}", true},
		{"nested open", "${{ github.head_ref", "${{${{ github.head_ref }}", true},
		// #622: the lexer skips blanks around "." and inside "[ ]" too.
		{"blanks around dots", "${{ github.event.issue.title", "${{ github . event . issue . title }}", true},
		{"blank before dot", "${{ github.event.issue.title", "${{ github .event.issue.title }}", true},
		{"blank after dot", "${{ github.event.issue.title", "${{ github. event.issue.title }}", true},
		{"tabs and line breaks around dots", "${{ github.event.issue.title", "${{ github\n\t.\r\n event\v.\fissue .title }}", true},
		{"blanks in index", "${{ github.event.issue.title", "${{ github.event[ 'issue' ][ 'title' ] }}", true},
		{"blank before index", "${{ github.event.issue.title", "${{ github.event ['issue'] ['title'] }}", true},
		{"blank in index then dot", "${{ github.event.issue.title", "${{ github[ 'event' ] . issue.title }}", true},
		{"blank before open property", "${{ github.event.head_commit.author.", "${{ github.event.head_commit.author .email }}", true},
		{"blank in open property index", "${{ github.event.head_commit.author.", "${{ github.event.head_commit.author[ 'name' ] }}", true},
		{"blank before last prefix index", "${{ github.event.commits", "${{ github.event [ 'commits' ][0] }}", true},
		// #622: the toJSON rows fold case and skip blanks as calls.
		{"call", "${{ tojson(github)", "${{ toJSON(github) }}", true},
		{"call lower case", "${{ tojson(github)", "${{ tojson(github) }}", true},
		{"call upper case", "${{ tojson(github)", "${{ TOJSON(GITHUB) }}", true},
		{"call blanks", "${{ tojson(github.event)", "${{ toJSON( github.event ) }}", true},
		{"call blanks around dot", "${{ tojson(github.event)", "${{ toJson(github . event) }}", true},
		{"call line breaks", "${{ tojson(github.event)", "${{ toJSON(\n  github.event\n) }}", true},
		{"call index", "${{ tojson(github.event)", "${{ toJSON(github[ 'event' ]) }}", true},
		{"call open property", "${{ tojson(github.event.", "${{ toJSON(github.event.issue) }}", true},
		{"call open property index", "${{ tojson(github.event.", "${{ toJSON(github.event['issue']) }}", true},
		{"call wrapped", "${{ tojson(github)", "${{ format('{0}', toJSON(github)) }}", true},
		{"call after dot", "${{ tojson(github)", "x.toJSON(github)", true},
		{"call at start", "${{ tojson(github)", "toJSON(github)", true},
		// #624 A1: the runner skips whitespace between a name and "(".
		{"call blank before paren", "${{ tojson(github)", "${{ toJSON (github) }}", true},
		{"call line break before paren", "${{ tojson(github)", "toJSON\n(github)", true},
		{"call blanks before paren", "${{ tojson(github.event)", "${{ toJSON \t\r\n (github.event) }}", true},
		// #624 A2: the runner skips .NET whitespace, non-ASCII included.
		{"nbsp after open", "${{ github.event.issue.title", "${{\u00a0github.event.issue.title }}", true},
		{"wide spaces around dot", "${{ github.event.issue.title", "${{ github\u2003.\u3000event\u2028.issue\u0085.title }}", true},
		{"wide spaces in index", "${{ github.event.issue.title", "${{ github.event[\u202f'issue'\u205f][\u1680'title'\u200a] }}", true},
		{"nbsp before paren", "${{ tojson(github)", "${{ toJSON\u00a0(github) }}", true},
		{"wide spaces in call", "${{ tojson(github.event)", "${{ toJSON(\u2029github.event\u2000) }}", true},
		// Near misses: another context, another property, or not Actions.
		{"other property", "${{ github.event.issue.title", "${{ github.event.issue.number }}", false},
		{"underscore for dot", "${{ github.event.issue.title", "${{ github.event.issue_title }}", false},
		{"longer context name", "${{ github.event.issue.title", "${{ githubx.event.issue.title }}", false},
		{"other context", "${{ github.event.issue.title", "${{ secrets.github.event.issue.title }}", false},
		{"no dollar", "${{ github.event.issue.title", "{{ github.event.issue.title }}", false},
		{"split open", "${{ github.event.issue.title", "${ { github.event.issue.title }}", false},
		{"blank in index string", "${{ github.event.issue.title", "${{ github.event[' issue'].title }}", false},
		{"blank at index string end", "${{ github.event.issue.title", "${{ github.event['issue ']['title'] }}", false},
		{"blank in name", "${{ github.event.issue.title", "${{ github.ev ent.issue.title }}", false},
		{"two dots", "${{ github.event.issue.title", "${{ github . . event.issue.title }}", false},
		{"dot then index", "${{ github.event.issue.title", "${{ github.['event'].issue.title }}", false},
		{"unopened index", "${{ github.event.issue.title", "${{ github.event 'issue' ].title }}", false},
		{"blank-separated name", "${{ github.event.issue.title", "${{ github event.issue.title }}", false},
		{"double-quoted index", "${{ github.event.issue.title", `${{ github.event["issue"]["title"] }}`, false},
		{"unclosed index", "${{ github.event.issue.title", "${{ github.event['issue['title'] }}", false},
		{"open property missing", "${{ github.event.head_commit.author.", "${{ github.event.head_commit.author }}", false},
		{"non-ASCII letter", "${{ github.event.check_suite.head_branch", "${{ github.event.checK_suite.head_branch }}", false},
		{"bare condition", "${{ github.event.issue.title", "if: github.event.issue.title == 'x'", false},
		// #621: a context anywhere in the expression, not after ".".
		{"function wrap", "${{ github.event.issue.title", "${{ format('{0}', github.event.issue.title) }}", true},
		{"after operator", "${{ github.head_ref", "${{ github.ref||github.head_ref }}", true},
		{"after parenthesis", "${{ github.head_ref", "${{ (github.head_ref) }}", true},
		{"after comma no blank", "${{ github.head_ref", "${{ format('{0}',GitHub.Head_Ref) }}", true},
		{"after index", "${{ github.head_ref", "${{ x[0] || github.head_ref }}", true},
		{"wide space before", "${{ github.head_ref", "${{ x || github.head_ref }}", true},
		{"unclosed at end", "${{ github.head_ref", "${{ x || github.head_ref", true},
		{"nested open", "${{ github.head_ref", "${{ x ${{ y || github.head_ref }}", true},
		{"second line", "${{ github.head_ref", "${{ x\n|| github.head_ref }}", true},
		{"split close", "${{ github.head_ref", "${{ x } } || github.head_ref", true},
		{"property", "${{ github.head_ref", "${{ x.github.head_ref }}", false},
		{"property blanks", "${{ github.head_ref", "${{ x . github.head_ref }}", false},
		{"property wide blanks", "${{ github.head_ref", "${{ x .　github.head_ref }}", false},
		{"longer name before", "${{ github.head_ref", "${{ xgithub.head_ref }}", false},
		{"dashed name before", "${{ github.head_ref", "${{ x-github.head_ref }}", false},
		{"after close", "${{ github.head_ref", "${{ x }} github.head_ref", false},
		{"between expressions", "${{ github.head_ref", "${{ x }} github.head_ref ${{ y }}", false},
		{"no open", "${{ github.head_ref", "x || github.head_ref }}", false},
		// #634: '…' strings are read as the runner's template reader does.
		{"close inside a string", "${{ github.event.issue.title", "${{ format('}}', github.event.issue.title) }}", true},
		{"json payload", "${{ github.event.issue.title", `${{ format('{{"title":"{0}"}}', github.event.issue.title) }}`, true},
		{"escaped quote", "${{ github.head_ref", "${{ format('it''s {0}', github.head_ref) }}", true},
		{"close between escaped quotes", "${{ github.head_ref", "${{ format('''}}''', github.head_ref) }}", true},
		{"after a string", "${{ github.head_ref", "${{ 'x'||github.head_ref }}", true},
		{"open inside a string", "${{ github.head_ref", "${{ format('${{ github.head_ref }}') }}", true},
		{"unclosed quote then expression", "${{ github.head_ref", "${{ 'x }}\nrun: echo ${{ github.head_ref }}", true},
		{"apostrophe in a comment", "${{ github.head_ref", "# ${{ don't }}\nrun: echo ${{ github.head_ref }}", true},
		{"quote outside expressions", "${{ github.head_ref", "it's ${{ github.head_ref }} 'x", true},
		{"context inside a string", "${{ github.event.issue.title", "${{ format('github.event.issue.title {0}', github.sha) }}", false},
		{"context after escaped quote", "${{ github.head_ref", "${{ format('it''s github.head_ref') }}", false},
		{"unclosed quote", "${{ github.head_ref", "${{ format('{0}, github.head_ref) }}", false},
		{"double quotes are no string", "${{ github.head_ref", `${{ format("}}", github.head_ref) }}`, false},
		// Residuals (ADR 0017 #634): a "${{" inside a string restarts the
		// expression, so a later quote reads as opening a string, and a
		// "${{ }}" inside one ends it; the runner pastes the title in both.
		{"open inside a string then context", "${{ github.event.issue.title", "${{ format('${{ {0}', github.event.issue.title) }}", false},
		{"expression inside a string", "${{ github.event.issue.title", "${{ format('${{}}', github.event.issue.title) }}", false},
		// Call near misses: another function, argument or spelling.
		{"call longer name", "${{ tojson(github)", "${{ xtoJSON(github) }}", false},
		{"call nbsp in name", "${{ tojson(github)", "${{ to\u00a0JSON(github) }}", false},
		{"call blank before longer name", "${{ tojson(github)", "${{ x toJSONx (github) }}", false},
		{"call blanks only", "${{ tojson(github)", "   (github)", false},
		{"call other argument", "${{ tojson(github)", "${{ toJSON(githubx) }}", false},
		{"call property of closed row", "${{ tojson(github)", "${{ toJSON(github.sha) }}", false},
		{"call other property", "${{ tojson(github.event)", "${{ toJSON(github.event_name) }}", false},
		{"call open property missing", "${{ tojson(github.event.", "${{ toJSON(github.event) }}", false},
		{"call unclosed index", "${{ tojson(github.event)", "${{ toJSON(github['event') }}", false},
		{"call other function", "${{ tojson(github)", "${{ fromJSON(github) }}", false},
		{"call non-ASCII letter", "${{ tojson(github)", "${{ toJ\u017fON(github) }}", false},
		{"call cut", "${{ tojson(github)", "toJSON( github ", false},
		{"call cut at paren", "${{ tojson(github)", "toJSON(", false},
		{"call name only", "${{ tojson(github)", "(github)", false},
		// Truncated input never reads past the end.
		{"open at end", "${{ github.head_ref", "x ${{", false},
		{"blanks at end", "${{ github.head_ref", "x ${{   ", false},
		{"cut name", "${{ github.head_ref", "x ${{ github.head_r", false},
		{"cut index", "${{ github.event.issue.title", "${{ github.event['issue'", false},
		{"cut after dot", "${{ github.event.issue.title", "${{ github.", false},
		{"cut after blank dot", "${{ github.event.issue.title", "${{ github . ", false},
		{"cut in blank index", "${{ github.event.issue.title", "${{ github[ ", false},
		{"cut before index close", "${{ github.event.issue.title", "${{ github.event[ 'issue' ", false},
	}
	for _, tt := range tests {
		s, err := parseSignature("shell\t" + tt.token + "\tfixture")
		if err != nil {
			t.Fatalf("%s: %v", tt.name, err)
		}
		if got := s.matches([]byte(tt.line)); got != tt.want {
			t.Errorf("%s: %q in %q = %v, want %v", tt.name, tt.token, tt.line, got, tt.want)
		}
	}
}

// No expression row stops matching what the exact rows it replaced
// matched: zero or one blank after "${{", the table's own letter case,
// and the six exact toJSON rows #622 folded into three call rows.
func TestExprRowsKeepExactMatches(t *testing.T) {
	rows, err := loadTripwire()
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, r := range rows {
		if r.path == nil || r.fn != nil {
			continue
		}
		n++
		rest := string(joinPath(r.path))
		for _, line := range []string{
			"run: echo ${{ " + rest + "x }}",
			"run: echo ${{" + rest + "x }}",
			strings.ToUpper("run: echo ${{ " + rest + "x }}"),
		} {
			hits, _ := tripwire(rows, []byte(line))
			if !containsHit(hits, 1, r.kind) {
				t.Errorf("row %q: %q gives %+v, want a %s hit", rest, line, hits, r.kind)
			}
		}
	}
	if n == 0 {
		t.Fatal("no expression rows; the check would be vacuous")
	}
	// The exact rows matched case-sensitively anywhere not after an
	// identifier byte, whatever came after them.
	for _, exact := range []string{"toJSON(github)", "toJson(github)", "toJSON(github.event)", "toJSON(github.event.", "toJson(github.event)", "toJson(github.event."} {
		for _, line := range []string{
			exact,
			"run: echo '${{ " + exact + "x }}'",
			"${{ format('{0}', " + exact + "x) }}",
			"if: x." + exact + "x",
		} {
			hits, _ := tripwire(rows, []byte(line))
			if !containsHit(hits, 1, SinkShell) {
				t.Errorf("exact row %q: %q gives %+v, want a shell hit", exact, line, hits)
			}
		}
	}
}

func joinPath(path [][]byte) []byte {
	var b []byte
	for i, name := range path {
		if i > 0 {
			b = append(b, '.')
		}
		b = append(b, name...)
	}
	return b
}

// A hostile file cannot make expression rows match wrongly or report the
// wrong line: a huge blank run, a flood of "${{", of "(" or of blank runs
// around "." and in "[ ]" (#622), and dense near misses.
func TestExprRowsHostileLines(t *testing.T) {
	rows, err := loadTripwire()
	if err != nil {
		t.Fatal(err)
	}
	const mib = 1 << 20
	tests := []struct {
		name, text string
		want       []hit
	}{
		{"dot blank flood", "${{ github" + strings.Repeat(". ", mib/2), nil},
		{"index blank flood", "${{ github" + strings.Repeat("[ ", mib/2), nil},
		{"blank dot flood", strings.Repeat("${{ github . event . ", mib/20), nil},
		{"blank index flood", strings.Repeat("${{ github [ 'event' ] [ '", mib/26), nil},
		{"blank run before dot", "${{ github" + strings.Repeat(" ", mib) + ".head_ref }}", []hit{{1, SinkShell}}},
		{"blank run in index", "${{ github[" + strings.Repeat("\n", 1000) + "'head_ref' ] }}", []hit{{1, SinkShell}}},
		{"paren flood", strings.Repeat("(", mib), nil},
		{"call flood", strings.Repeat("toJSON( ", mib/8), nil},
		{"call near miss flood", strings.Repeat("ToJson( github . event_name )\n", mib/30), nil},
		{"call blank run", "toJSON(" + strings.Repeat(" \n", mib/2) + "github )", []hit{{1, SinkShell}}},
		// #624: blank runs before "(", each read back once by its "(".
		{"blank paren flood", strings.Repeat(" (", mib/2), nil},
		{"name blank paren flood", strings.Repeat("toJSON  \t (", mib/12), nil},
		{"blank run before paren", "toJSON" + strings.Repeat(" \n", mib/2) + "(github)", []hit{{1, SinkShell}}},
		{"wide space run before paren", "toJSON" + strings.Repeat("\u3000", mib/3) + "(github)", []hit{{1, SinkShell}}},
		{"wide space flood", "${{ github" + strings.Repeat("\u00a0.", mib/3), nil},
		{"cut wide space flood", strings.Repeat("${{\xe2\x80github(", mib/12), nil},
		{"call after flood", strings.Repeat("(toJSON(github.sha)\n", 1000) + "x(TOJSON( GITHUB ))", []hit{{1001, SinkShell}}},
		{"blank run", "${{" + strings.Repeat(" \t", mib/2) + "github.head_ref }}", []hit{{1, SinkShell}}},
		{"line break run", "${{" + strings.Repeat("\n", 1000) + "github.head_ref }}", []hit{{1, SinkShell}}},
		{"open flood", strings.Repeat("${{", mib/3), nil},
		{"near miss flood", strings.Repeat("${{ GitHub.Event.Issue.Titl ", mib/28), nil},
		{"index flood", strings.Repeat("${{ github['event']['issue'", mib/27), nil},
		{"hit after flood", strings.Repeat("${{ github.sha }}\n", 1000) + "${{ GITHUB.HEAD_REF }}", []hit{{1001, SinkShell}}},
		// #621: an expression runs to the next "}}" or the end, read once.
		{"long unclosed expression", "${{ " + strings.Repeat("github.sha || ", mib/14), nil},
		{"hit after long unclosed expression", "${{ " + strings.Repeat("github.sha ||\n", mib/14) + "github.head_ref", []hit{{1, SinkShell}}},
		{"unclosed at end", "${{ x ||" + strings.Repeat(" \n", mib/2) + " github.head_ref", []hit{{1, SinkShell}}},
		{"close flood", strings.Repeat("}}", mib/2), nil},
		{"close flood after open", "${{" + strings.Repeat("}}github.head_ref ", mib/18), nil},
		{"empty expression flood", strings.Repeat("${{}}", mib/5), nil},
		{"nested open flood", strings.Repeat("${{ ", mib/4) + "github.head_ref", []hit{{1, SinkShell}}},
		{"name flood", "${{ " + strings.Repeat("github ", mib/7), nil},
		{"index name flood", "${{ " + strings.Repeat("github['github'", mib/16), nil},
		{"property flood", "${{ x" + strings.Repeat(" . github", mib/9), nil},
		{"condition flood", strings.Repeat("if: ${{ x || github.head_ref }}\n", mib/32), nil},
		{"condition open flood", "if: " + strings.Repeat("${{ x || github.head_ref ", mib/25), nil},
		{"condition blank prefix", strings.Repeat(" ", mib) + "- if: ${{ x || github.head_ref }}", nil},
		{"hit after conditions", strings.Repeat("if: ${{ x || github.head_ref }}\n", 1000) + "${{ x || github.head_ref }}", []hit{{1001, SinkShell}}},
		// #634: a string is read once, to its quote, a "${{" or the end.
		{"quote flood", "${{ " + strings.Repeat("'", mib+1) + "github.head_ref }}", nil},
		{"escaped quote flood", "${{ " + strings.Repeat("''", mib/2) + "github.head_ref }}", []hit{{1, SinkShell}}},
		{"escaped quote flood in a string", "${{ 'x" + strings.Repeat("''", mib/2) + "' || github.head_ref }}", []hit{{1, SinkShell}}},
		{"megabyte unclosed quote", "${{ '" + strings.Repeat("github.head_ref }} ", mib/19), nil},
		{"close flood in a string", "${{ '" + strings.Repeat("}}", mib/2) + "' || github.head_ref }}", []hit{{1, SinkShell}}},
		{"quoted open flood", strings.Repeat("${{ '", mib/5), nil},
		{"hit after unclosed quote", "${{ '" + strings.Repeat("x }}\n", mib/5) + "${{ github.head_ref }}", []hit{{mib/5 + 1, SinkShell}}},
	}
	for _, tt := range tests {
		hits, cut := tripwire(rows, []byte(tt.text))
		if cut || !sameHits(hits, tt.want) {
			t.Errorf("%s: hits %+v cut %v, want %+v", tt.name, hits, cut, tt.want)
		}
	}
}

func TestParseExprRowRejects(t *testing.T) {
	for _, token := range []string{
		"${{",
		"${{   ",
		"${{ GitHub.head_ref",
		"${{ github..head_ref",
		"${{ .github",
		"${{ github['event']",
		"${{ github.event }}",
		"${{ (github)",
		"${{ toJSON(github)",
		"${{ to json(github)",
		"${{ tojson()",
		"${{ tojson(github.)",
		"${{ tojson(github))",
		"${{ tojson(tojson(github)",
		"${{ tojson(github['event'])",
		"${{ github.event\tx",
	} {
		if _, err := parseSignature("shell\t" + token + "\tfixture"); err == nil {
			t.Errorf("parseSignature accepted expression row %q", token)
		}
	}
}

// #622: resuming a row's walk where the row before it passed their
// shared names gives the same answer as walking it alone, whichever rows
// are skipped, on every spelling and cut of every path row: the shipped
// rows, and rows whose last name is another row's inner one.
func TestSharedWalkMatchesRowByRow(t *testing.T) {
	all, err := loadTripwire()
	if err != nil {
		t.Fatal(err)
	}
	var shipped []signature
	for _, r := range all {
		if r.path != nil && r.fn == nil {
			shipped = append(shipped, r)
		}
	}
	var nested []signature
	for _, token := range []string{"${{ a.b", "${{ a.b.c", "${{ a.b.", "${{ a.b.c.d", "${{ a.b", "${{ a.bc.d", "${{ a.b.c"} {
		r, err := parseSignature("shell\t" + token + "\tfixture")
		if err != nil {
			t.Fatal(err)
		}
		nested = append(nested, r)
	}
	for _, rows := range [][]signature{shipped, nested} {
		for _, line := range walkLines(rows) {
			text := []byte(line)
			j := skipSpace(text, len(exprOpen))
			for skip := range 3 {
				match := sharedWalk(rows, text)
				for k, r := range rows {
					if (k+skip)%3 == 0 {
						continue
					}
					if got, want := match(k, j), r.pathAt(text, j); got != want {
						t.Fatalf("row %q on %q (skip %d): shared %v, alone %v", joinPath(r.path), line, skip, got, want)
					}
				}
			}
		}
	}
}

// walkLines spells each row's path four ways, plus a further name, and
// cuts each spelling at every byte.
func walkLines(rows []signature) []string {
	spell := []func(names []string) string{
		func(n []string) string { return strings.Join(n, ".") },
		func(n []string) string { return strings.ToUpper(strings.Join(n, " . ")) },
		func(n []string) string { return n[0] + "[ '" + strings.Join(n[1:], "' ][ '") + "' ]" },
		func(n []string) string { return n[0] + "\n['" + strings.Join(n[1:], "'] .") },
	}
	var lines []string
	for _, r := range rows {
		names := strings.Split(string(joinPath(r.path))+".x", ".")
		for _, f := range spell {
			full := "${{ " + f(names) + " }}"
			for cut := len("${{ "); cut <= len(full); cut++ {
				lines = append(lines, full[:cut])
			}
		}
	}
	return lines
}
