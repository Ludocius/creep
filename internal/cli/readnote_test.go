package cli

import (
	"bytes"
	"strings"
	"testing"

	"github.com/Ludocius/creep/internal/calibrate"
	"github.com/Ludocius/creep/internal/config"
	"github.com/Ludocius/creep/internal/report"
)

// Acceptance (#576): the reader-depth line goes where the incomplete mark
// goes. In text it is in the summary on stdout, plus once in --stats, and
// never on stderr; in any other format (json, sarif, markdown, html) it is
// on stderr only (twice
// with --stats, whose block goes there too), so the report on stdout never
// carries it. It is printed escaped, and a run without the switch prints
// none.
func TestReadNotePlacement(t *testing.T) {
	const note = "reader: tier L reads at tier M's prompt and slice: the budget left plans 9 sinks that way, 3 at tier L's own (#545)"
	tests := []struct {
		format  string
		stats   bool
		note    string
		stdout  int // times the note is on stdout
		stderr  int // times the note is on stderr
		pattern string
	}{
		{"text", false, note, 1, 0, note},
		{"text", true, note, 2, 0, note},
		{"json", false, note, 0, 1, note},
		{"json", true, note, 0, 2, note},
		{"sarif", false, note, 0, 1, note},
		{"sarif", true, note, 0, 2, note},
		{"markdown", false, note, 0, 1, note},
		{"markdown", true, note, 0, 2, note},
		{"html", false, note, 0, 1, note},
		{"html", true, note, 0, 2, note},
		{"text", true, "", 0, 0, "reader: tier L"},
		{"json", true, "", 0, 0, "reader: tier L"},
		{"text", true, "reader: \x1b[2Jtier L", 2, 0, `reader: \x1b[2Jtier L`},
		{"json", true, "reader: \x1b[2Jtier L", 0, 2, `reader: \x1b[2Jtier L`},
	}
	for _, tt := range tests {
		name := tt.format
		if tt.stats {
			name += " with --stats"
		}
		t.Run(name, func(t *testing.T) {
			var out, errOut bytes.Buffer
			e := env{stdout: &out, stderr: &errOut}
			s := &session{opts: globalOptions{stats: tt.stats}, stats: newRunStats(nil)}
			s.cfg.Output.Format = tt.format
			s.stats.setReadNote(tt.note)
			// As finish does: the result, then the stats block.
			if err := printScan(e, tt.format, s.limits, calibrate.Calibration{}, &report.Report{}, nil, tt.note); err != nil {
				t.Fatal(err)
			}
			s.printStats(e)
			if got := strings.Count(out.String(), tt.pattern); got != tt.stdout {
				t.Errorf("stdout has the line %d times, want %d:\n%s", got, tt.stdout, out.String())
			}
			if got := strings.Count(errOut.String(), tt.pattern); got != tt.stderr {
				t.Errorf("stderr has the line %d times, want %d:\n%s", got, tt.stderr, errOut.String())
			}
			if strings.ContainsRune(out.String()+errOut.String(), '\x1b') {
				t.Error("a control character reached the terminal unescaped")
			}
		})
	}
}

// Acceptance (#577): tier L's full-depth advice is formatted as the "to
// finish" advice: only the keys whose need passes their set limit, each
// with its value now, budget.max_seconds when the deadline would cut the
// calls, where to set them and, for a key creep.yaml lowered, how to raise
// it. A need equal to its limit fits; an unset limit caps nothing.
func TestDepthAdvice(t *testing.T) {
	where := "in your user file (~/.creep/config.yaml) or the policy; the repository's creep.yaml can only lower them"
	b := config.Budget{MaxCalls: 500, MaxTokens: 700000, MaxSeconds: 7200}
	tests := []struct {
		name    string
		fit     budgetFit
		budget  config.Budget
		project map[string]bool
		want    []string // substrings of the first line; nil: no advice
		notWant []string
		note    bool // a second line names the keys creep.yaml lowered
	}{
		{"tokens only", budgetFit{calls: 300, tokens: 900000, seconds: 1500}, b, nil,
			[]string{"budget.max_tokens: 900000 (now 700000)", where}, []string{keyMaxCalls, keyMaxSeconds}, false},
		{"calls at the limit fit", budgetFit{calls: 500, tokens: 900000, seconds: 2500}, b, nil,
			[]string{"budget.max_tokens: 900000 (now 700000)"}, []string{keyMaxCalls}, false},
		{"every key", budgetFit{calls: 1600, tokens: 900000, seconds: 8000}, b, nil,
			[]string{"budget.max_calls: 1600 (now 500), budget.max_tokens: 900000 (now 700000), budget.max_seconds: 8000 at 5s per call (now 7200)"}, nil, false},
		{"deadline past its maximum", budgetFit{calls: 400, tokens: 1, seconds: config.MaxScanSeconds + 5}, b, nil,
			[]string{"past its maximum 86400, so scan less (now 7200)"}, []string{keyMaxCalls, keyMaxTokens}, false},
		{"unset limits cap nothing", budgetFit{calls: 1600, tokens: 900000, seconds: 8000}, config.Budget{MaxTokens: 700000}, nil,
			[]string{"budget.max_tokens: 900000 (now 700000)"}, []string{keyMaxCalls, keyMaxSeconds}, false},
		{"lowered by creep.yaml", budgetFit{calls: 300, tokens: 900000, seconds: 1500}, b, map[string]bool{keyMaxTokens: true, keyMaxCalls: true},
			[]string{"budget.max_tokens: 900000 (now 700000)"}, nil, true},
		{"everything fits", budgetFit{calls: 500, tokens: 700000, seconds: 7200}, b, nil, nil, nil, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := depthAdvice(tt.fit, budgetLimits{Budget: tt.budget, fromProject: tt.project})
			if tt.want == nil {
				if got != nil {
					t.Fatalf("advice when every limit fits: %q", got)
				}
				return
			}
			if len(got) == 0 || !strings.HasPrefix(got[0], "to read every sink at tier L's own prompt and slice (#545), set at least ") {
				t.Fatalf("advice %q", got)
			}
			for _, w := range tt.want {
				if !strings.Contains(got[0], w) {
					t.Errorf("advice lacks %q: %s", w, got[0])
				}
			}
			for _, w := range tt.notWant {
				if strings.Contains(got[0], w) {
					t.Errorf("advice names %s, which needs no raise: %s", w, got[0])
				}
			}
			if strings.Contains(strings.Join(got, "\n"), "stops early") || strings.Contains(strings.Join(got, "\n"), "scan less: run creep") {
				t.Errorf("depth advice says the run stops, which it does not: %q", got)
			}
			if hasNote := len(got) == 2 && strings.Contains(got[1], "the repository's creep.yaml lowered budget.max_tokens,"); hasNote != tt.note || len(got) > 2 {
				t.Errorf("creep.yaml note %v, want %v: %q", hasNote, tt.note, got)
			}
		})
	}
}
