package discover

import (
	"strings"
	"testing"
)

// #585: an expression row matches the spellings the Actions evaluator
// reads as the same context (any blanks after "${{", any letter case,
// index syntax) and nothing it reads as another one.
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
		// Near misses: another context, another property, or not Actions.
		{"other property", "${{ github.event.issue.title", "${{ github.event.issue.number }}", false},
		{"underscore for dot", "${{ github.event.issue.title", "${{ github.event.issue_title }}", false},
		{"longer context name", "${{ github.event.issue.title", "${{ githubx.event.issue.title }}", false},
		{"other context", "${{ github.event.issue.title", "${{ secrets.github.event.issue.title }}", false},
		{"no dollar", "${{ github.event.issue.title", "{{ github.event.issue.title }}", false},
		{"split open", "${{ github.event.issue.title", "${ { github.event.issue.title }}", false},
		{"blank before dot", "${{ github.event.issue.title", "${{ github .event.issue.title }}", false},
		{"blank in index", "${{ github.event.issue.title", "${{ github.event[ 'issue' ].title }}", false},
		{"double-quoted index", "${{ github.event.issue.title", `${{ github.event["issue"]["title"] }}`, false},
		{"unclosed index", "${{ github.event.issue.title", "${{ github.event['issue['title'] }}", false},
		{"open property missing", "${{ github.event.head_commit.author.", "${{ github.event.head_commit.author }}", false},
		{"non-ASCII letter", "${{ github.event.check_suite.head_branch", "${{ github.event.checK_suite.head_branch }}", false},
		{"function wrap", "${{ github.event.issue.title", "${{ format('{0}', github.event.issue.title) }}", false},
		{"bare condition", "${{ github.event.issue.title", "if: github.event.issue.title == 'x'", false},
		// Truncated input never reads past the end.
		{"open at end", "${{ github.head_ref", "x ${{", false},
		{"blanks at end", "${{ github.head_ref", "x ${{   ", false},
		{"cut name", "${{ github.head_ref", "x ${{ github.head_r", false},
		{"cut index", "${{ github.event.issue.title", "${{ github.event['issue'", false},
		{"cut after dot", "${{ github.event.issue.title", "${{ github.", false},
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
// matched: zero or one blank after "${{", the table's own letter case.
func TestExprRowsKeepExactMatches(t *testing.T) {
	rows, err := loadTripwire()
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, r := range rows {
		if r.path == nil {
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
// wrong line: a huge blank run, a flood of "${{" and dense near misses.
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
		{"blank run", "${{" + strings.Repeat(" \t", mib/2) + "github.head_ref }}", []hit{{1, SinkShell}}},
		{"line break run", "${{" + strings.Repeat("\n", 1000) + "github.head_ref }}", []hit{{1, SinkShell}}},
		{"open flood", strings.Repeat("${{", mib/3), nil},
		{"near miss flood", strings.Repeat("${{ GitHub.Event.Issue.Titl ", mib/28), nil},
		{"index flood", strings.Repeat("${{ github['event']['issue'", mib/27), nil},
		{"hit after flood", strings.Repeat("${{ github.sha }}\n", 1000) + "${{ GITHUB.HEAD_REF }}", []hit{{1001, SinkShell}}},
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
		"${{ github.event\tx",
	} {
		if _, err := parseSignature("shell\t" + token + "\tfixture"); err == nil {
			t.Errorf("parseSignature accepted expression row %q", token)
		}
	}
}
