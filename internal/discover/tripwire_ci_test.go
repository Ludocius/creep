package discover

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// #563: a GitHub Actions expression an outsider writes, pasted into a
// step's script, is a shell candidate on its line; a trusted context, the
// "$VAR" use of a value moved into env:, a condition and other look-alikes
// are not.
func TestTripwireCIExpressionInjection(t *testing.T) {
	rows, err := loadTripwire()
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name, line string
		want       bool
	}{
		// Attacker-controlled contexts in a step's script.
		{"issue title", `      - run: echo "${{ github.event.issue.title }}"`, true},
		{"issue body", `        run: echo '${{ github.event.issue.body }}' | grep x`, true},
		{"pr title", `run: gh pr comment --body "${{ github.event.pull_request.title }}"`, true},
		{"pr body", `run: echo "${{ github.event.pull_request.body }}" > body.md`, true},
		{"pr head ref", `run: git fetch origin ${{ github.event.pull_request.head.ref }}`, true},
		{"pr head label", `run: echo ${{ github.event.pull_request.head.label }}`, true},
		{"head_ref", `run: git checkout ${{ github.head_ref }}`, true},
		{"head_ref no blank", `run: git checkout ${{github.head_ref}}`, true},
		{"comment body", `run: echo "${{ github.event.comment.body }}"`, true},
		{"review body", `run: echo "${{ github.event.review.body }}"`, true},
		{"review comment body", `run: echo "${{ github.event.review_comment.body }}"`, true},
		{"discussion title", `run: echo "${{ github.event.discussion.title }}"`, true},
		{"head commit message", `run: echo "${{ github.event.head_commit.message }}"`, true},
		{"head commit author", `run: echo "${{ github.event.head_commit.author.email }}"`, true},
		{"commits list", `run: echo "${{ github.event.commits[0].message }}"`, true},
		{"workflow_run branch", `run: echo ${{ github.event.workflow_run.head_branch }}`, true},
		{"pages", `run: echo ${{ github.event.pages[0].page_name }}`, true},
		{"or default", `run: echo "${{ github.event.issue.title || 'none' }}"`, true},
		{"workflow_run display title", `run: echo "${{ github.event.workflow_run.display_title }}"`, true},
		{"workflow_run pull requests", `run: git fetch origin ${{github.event.workflow_run.pull_requests[0].head.ref}}`, true},
		{"merge group message", `run: echo "${{ github.event.merge_group.head_commit.message }}"`, true},
		{"check suite branch", `run: git checkout ${{ github.event.check_suite.head_branch }}`, true},
		{"whole event as JSON", `run: echo '${{ toJSON(github.event) }}'`, true},
		{"whole context as JSON", `run: echo '${{ toJSON(github) }}'`, true},
		{"whole context as Json", `run: echo '${{ toJson(github) }}' > ctx.json`, true},
		{"github-script", `script: core.info("${{ github.event.comment.body }}")`, true},
		{"script line comment", `  # ${{ github.event.issue.title }}`, true},
		// Accepted over-approximation: the line that moves the value into
		// a variable or an action input also hits; the reader judges it.
		{"env line", `  TITLE: ${{ github.event.issue.title }}`, true},
		{"with line", `  title: ${{ github.event.pull_request.title }}`, true},
		// Safe twins and look-alikes.
		{"env var use", `run: echo "$TITLE"`, false},
		{"shell head ref", `run: git checkout "$GITHUB_HEAD_REF"`, false},
		{"sha", `run: git checkout ${{ github.sha }}`, false},
		{"secret", `run: deploy --token ${{ secrets.DEPLOY_TOKEN }}`, false},
		{"issue number", `run: gh issue comment ${{ github.event.issue.number }}`, false},
		{"pr head sha", `run: git checkout ${{ github.event.pull_request.head.sha }}`, false},
		{"pr base sha", `BASE_SHA: ${{ github.event.pull_request.base.sha }}`, false},
		{"ref", `group: ci-${{ github.ref }}`, false},
		{"event name", `cancel-in-progress: ${{ github.event_name == 'pull_request' }}`, false},
		{"event name as JSON", `run: echo '${{ toJSON(github.event_name) }}'`, false},
		{"sha as JSON", `run: echo '${{ toJSON(github.sha) }}'`, false},
		{"ref as Json", `run: echo '${{ toJson(github.ref) }}'`, false},
		{"other object as JSON", `run: echo '${{ toJSON(githubx) }}'`, false},
		{"workflow_run id", `run: gh run view ${{ github.event.workflow_run.id }}`, false},
		{"workflow_run head sha", `run: git checkout ${{ github.event.workflow_run.head_sha }}`, false},
		{"merge group head sha", `run: git checkout ${{ github.event.merge_group.head_sha }}`, false},
		{"merge group base ref", `run: echo ${{ github.event.merge_group.base_ref }}`, false},
		{"check suite head sha", `run: git checkout ${{ github.event.check_suite.head_sha }}`, false},
		// Spellings the Actions evaluator reads the same (#585).
		{"two blanks", `run: echo "${{  github.event.issue.title }}"`, true},
		{"other case", `run: echo "${{ github.event.issue.Title }}"`, true},
		{"index syntax", `run: echo "${{ github.event['issue']['title'] }}"`, true},
		// #621: a context anywhere in the expression, up to its "}}".
		{"join", `run: echo "${{ join(github.event.commits.*.message) }}"`, true},
		{"format", `run: echo "${{ format('{0}', github.event.issue.title) }}"`, true},
		{"operator fallback", `run: echo "${{ github.event_name == 'issues' && github.event.issue.title || github.event.pull_request.title }}"`, true},
		{"parenthesis", `run: echo "${{ (github.event.issue.title) }}"`, true},
		{"second context", `run: git checkout "${{ github.ref || github.head_ref }}"`, true},
		{"negation", `run: echo ${{ !github.head_ref }}`, true},
		{"multi-line expression", "run: echo \"${{ github.sha ||\n  github.head_ref }}\"", true},
		{"after the close", `run: echo ${{ github.sha }} github.head_ref`, false},
		{"property named like a context", `run: echo ${{ steps.x.outputs.github.head_ref }}`, false},
		{"dashed name", `run: echo ${{ my-github.head_ref }}`, false},
		// #621: an expression on an if: key keeps the #585 rule: only the
		// context right after "${{" hits.
		{"condition", `if: contains(github.event.issue.title, 'bug')`, false},
		{"wrapped condition", `if: ${{ startsWith(github.event.comment.body, '/retest') }}`, false},
		{"step condition", `      - if: ${{ github.event_name == 'issues' && github.event.issue.title }}`, false},
		{"tabbed condition", "\t-\tif:\t${{ format('{0}', github.head_ref) }}", false},
		{"condition second expression", `if: ${{ true }} && ${{ x || github.head_ref }}`, false},
		{"condition first context", `if: ${{ github.head_ref == 'main' }}`, true},
		{"condition nested first context", `if: ${{ x ${{ github.head_ref }}`, true},
		{"if in a quoted string", `run: echo "if: ${{ x || github.head_ref }}"`, true},
		{"if in a script", `- run: 'if: ${{ format(''{0}'', github.event.issue.title) }}'`, true},
		{"if without blank", `- if:${{ x || github.head_ref }}`, true},
		{"longer key", `ifx: ${{ x || github.head_ref }}`, true},
		{"if as a value", `name: if: ${{ x || github.head_ref }}`, true},
		{"input", `run: echo ${{ inputs.model }}`, false},
		{"github-script payload", `const title = context.payload.issue.title;`, false},
		{"gitlab variable", `script: echo "$CI_MERGE_REQUEST_TITLE"`, false},
		{"other field", `run: echo ${{ github.event.issue.html_url }}`, false},
	}
	for _, tt := range tests {
		hits, _ := tripwire(rows, []byte(tt.line))
		if got := containsHit(hits, 1, SinkShell); got != tt.want {
			t.Errorf("%s: %q gives %+v, want shell hit %v", tt.name, tt.line, hits, tt.want)
		}
	}
}

// A multi-line run: block hits on the script line that holds the
// expression, never on the run: line itself or the step around it.
func TestTripwireCIMultiLineRun(t *testing.T) {
	rows, err := loadTripwire()
	if err != nil {
		t.Fatal(err)
	}
	workflow := strings.Join([]string{
		"on: issue_comment",
		"jobs:",
		"  triage:",
		"    runs-on: ubuntu-latest",
		"    steps:",
		"      - uses: actions/checkout@11bd71901bbe5b1630ceea73d27597364c9af683 # v4.2.2",
		"        with:",
		"          ref: ${{ github.sha }}",
		"      - run: |",
		"          set -eu",
		`          echo "${{github.event.comment.body}}" > comment.txt`,
		"          ./triage.sh comment.txt",
		"      - env:",
		"          BODY: ${{ github.event.issue.body }}",
		`        run: printf '%s' "$BODY"`,
	}, "\n")
	hits, cut := tripwire(rows, []byte(workflow))
	want := []hit{{11, SinkShell}, {14, SinkShell}}
	if cut || !sameHits(hits, want) {
		t.Errorf("hits %+v cut %v, want %+v", hits, cut, want)
	}
}

// #621: an if: key is read on the line of "${{" only, so an expression
// that opens on it keeps the #585 rule across lines, while a block scalar
// under it is not seen as a condition: a known false positive (R33).
func TestTripwireCIConditionLines(t *testing.T) {
	rows, err := loadTripwire()
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name, workflow string
		want           []hit
	}{
		{"expression across lines", "    if: ${{ x ||\n      github.head_ref }}\n    run: make", nil},
		{"condition then script", "    if: ${{ x || github.head_ref }}\n    run: echo ${{ x || github.head_ref }}", []hit{{2, SinkShell}}},
		{"block scalar", "    if: |\n      ${{ x || github.head_ref }}", []hit{{2, SinkShell}}},
		{"folded block scalar", "    if: >-\n      ${{ format('{0}', github.event.issue.title) }}", []hit{{2, SinkShell}}},
		{"flow mapping", "  - { if: ${{ x || github.head_ref }}, run: make }", []hit{{1, SinkShell}}},
		// #634: '…' strings are read as the runner reads them; a
		// condition's end still ignores them, which loses no hit.
		{"close inside a string", "    run: echo ${{ format('}}', github.head_ref) }}", []hit{{1, SinkShell}}},
		{"context inside a string", "    run: echo ${{ contains(x, 'github.head_ref') }}", nil},
		{"condition close inside a string", "    if: ${{ contains(x, '}}') || github.head_ref }}\n    run: echo ${{ github.head_ref }}", []hit{{2, SinkShell}}},
		// Residual (R33): a script line starting "if:" is read as a
		// condition (a false negative).
		{"script line starting if", "    - run: |\n        if: ${{ x || github.head_ref }}", nil},
	}
	for _, tt := range tests {
		hits, cut := tripwire(rows, []byte(tt.workflow))
		if cut || !sameHits(hits, tt.want) {
			t.Errorf("%s: hits %+v cut %v, want %+v", tt.name, hits, cut, tt.want)
		}
	}
}

// creep's own workflows hold no outsider-written context in an
// expression, so the CI rows give no hit there (#563): the table must not
// flood ordinary workflows with candidates.
func TestTripwireCIRowsQuietOnOwnWorkflows(t *testing.T) {
	rows, err := loadTripwire()
	if err != nil {
		t.Fatal(err)
	}
	var ci []signature
	for _, r := range rows {
		if r.path != nil || strings.Contains(string(r.token), "github") {
			ci = append(ci, r)
		}
	}
	if len(ci) == 0 {
		t.Fatal("no CI expression rows; the check would be vacuous")
	}
	paths, err := filepath.Glob(filepath.Join("..", "..", ".github", "workflows", "*.yml"))
	if err != nil || len(paths) == 0 {
		t.Fatalf("workflows: %v, %d files", err, len(paths))
	}
	for _, p := range paths {
		data, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		if hits, _ := tripwire(ci, data); len(hits) != 0 {
			t.Errorf("%s: CI rows hit lines %+v", filepath.Base(p), hits)
		}
	}
}
