package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Ludocius/creep/internal/exitcode"
	"github.com/Ludocius/creep/internal/reader"
	"github.com/Ludocius/creep/internal/report"
)

// #526: a finding the reader answered records the line its slice was built
// from; one it never answered (skipped, refused, its answer invalid)
// records none, so why never claims a slice that was not read.
func TestRecordSources(t *testing.T) {
	const secret = "AKIAIOSFODNN7EXAMPLE" //nolint:gosec // G101: AWS's documented example key, a canary that must not reach the finding
	tests := []struct {
		name string
		f    report.Finding
		want int
	}{
		{"probable", report.Finding{Status: report.StatusProbable, Line: 40}, 7},
		{"discarded", report.Finding{Status: report.StatusDiscarded, Line: 40}, 7},
		{"inconclusive", report.Finding{Status: report.StatusNotEvaluated, Reason: report.ReasonInconclusive, Line: 40}, 7},
		{"invalid output", report.Finding{Status: report.StatusNotEvaluated, Reason: report.ReasonInvalidOutput, Line: 40}, 0},
		{"budget", report.Finding{Status: report.StatusNotEvaluated, Reason: reasonPlanBudget, Line: 40}, 0},
		{"line out of range", report.Finding{Status: report.StatusNotEvaluated, Reason: string(reader.SkipLineRange), Line: 40}, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			findings := []report.Finding{tt.f}
			// The slice is repository text; only the number and the flag may
			// reach the finding.
			cut := []reader.Slice{{Hypothesis: 3, Source: 7, Text: secret + "\x1b[2J", Sink: secret, NoRequest: true}}
			recordSources(cut, map[reader.HypothesisID]int{3: 0}, findings)
			if got := findings[0].SourceLine; got != tt.want {
				t.Fatalf("SourceLine = %d, want %d", got, tt.want)
			}
			data, err := json.Marshal(findings[0])
			if err != nil {
				t.Fatal(err)
			}
			if bytes.Contains(data, []byte(secret)) || bytes.Contains(data, []byte("\x1b")) {
				t.Fatalf("finding JSON holds target text: %s", data)
			}
		})
	}
}

// why prints the source line next to the sink line for a finding the
// reader answered, and nothing for a report written before #526.
func TestPrintWhySourceLine(t *testing.T) {
	tests := []struct {
		name  string
		f     report.Finding
		want  []string
		never []string
	}{
		{"recorded", report.Finding{Status: report.StatusProbable, Line: 20, SourceLine: 4, Confidence: 80},
			[]string{"  sink line:  20\n  source:     line 4, the source line the reader's slice was built from\n"}, nil},
		{"file-level route", report.Finding{Status: report.StatusDiscarded, Line: 20, SourceLine: 20},
			[]string{"source:     line 20,"}, nil},
		{"report before #526", report.Finding{Status: report.StatusProbable, Line: 20, Confidence: 80},
			[]string{"sink line:  20"}, []string{"source:"}},
		{"not answered", report.Finding{Status: report.StatusNotEvaluated, Reason: reasonPlanBudget, Line: 20, SourceLine: 4},
			[]string{"evidence:   none"}, []string{"source:"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.f.ID, tt.f.Class, tt.f.Path = "f1", "sqli", "a.py"
			var b bytes.Buffer
			printWhy(&b, tt.f)
			for _, w := range tt.want {
				if !strings.Contains(b.String(), w) {
					t.Errorf("output lacks %q:\n%s", w, b.String())
				}
			}
			for _, n := range tt.never {
				if strings.Contains(b.String(), n) {
					t.Errorf("output holds %q:\n%s", n, b.String())
				}
			}
		})
	}
}

// A report.json edited to carry text, escapes, markup, a huge or negative
// number, or a source on a whole-file finding fails as invalid input
// (exit 2) and prints no raw control byte; a valid one prints the number.
func TestWhyPlantedSourceLine(t *testing.T) {
	const planted = `{"schema_version":1,"tool":{"name":"creep","version":"x","commit":"y"},"run":{"incomplete":false},` +
		`"findings":[{"id":"f1","class":"sqli","status":"probable","path":"a.py","line":3,"source_line":SRC}],` +
		`"coverage":{"classes":[],"not_evaluated":[]},"data_handling":{"requests":0,"bytes":0,"endpoints":[],"redactions":{}}}`
	tests := []struct {
		name     string
		src      string
		wantCode int
		want     string
	}{
		{"valid", `2`, exitcode.OK, "source:     line 2, the source line the reader's slice was built from"},
		{"terminal escape", `"\u001b]8;;http://evil\u0007x"`, exitcode.ConfigError, "invalid report input"},
		{"markup", `"<img src=x onerror=alert(1)>"`, exitcode.ConfigError, "invalid report input"},
		{"secret text", `"password = hunter2"`, exitcode.ConfigError, "invalid report input"},
		{"very long text", `"` + strings.Repeat("a", 100000) + `"`, exitcode.ConfigError, "invalid report input"},
		{"overflow", strings.Repeat("9", 400), exitcode.ConfigError, "invalid report input"},
		{"negative", `-3`, exitcode.ConfigError, "invalid report input"},
		{"whole-file finding", `2,"line":0`, exitcode.ConfigError, "invalid report input"},
		{"finding the reader did not answer", `2,"status":"not_evaluated","reason":"budget"`, exitcode.ConfigError, "invalid report input"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			content := strings.Replace(planted, "SRC", tt.src, 1)
			switch tt.name {
			case "whole-file finding":
				content = strings.Replace(strings.Replace(planted, `"line":3,`, "", 1), "SRC", tt.src, 1)
			case "finding the reader did not answer":
				content = strings.Replace(strings.Replace(planted, `"status":"probable",`, "", 1), "SRC", tt.src, 1)
			}
			isolateUserConfig(t)
			t.Chdir(t.TempDir())
			if err := os.Mkdir(stateDir, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(stateDir, "report.json"), []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
			code, out, errOut := runScanWith(noModelDeps, "why", "f1")
			if code != tt.wantCode || !strings.Contains(out+errOut, tt.want) {
				t.Fatalf("exit %d, want %d and %q\nstdout %q\nstderr %q", code, tt.wantCode, tt.want, out, errOut)
			}
			for _, raw := range []string{"\x1b", "\x07", "<img", "hunter2"} {
				if strings.Contains(out+errOut, raw) {
					t.Fatalf("output holds %q: %q", raw, out+errOut)
				}
			}
		})
	}
}
