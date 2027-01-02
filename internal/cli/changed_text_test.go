package cli

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Ludocius/creep/internal/calibrate"
	"github.com/Ludocius/creep/internal/estimate"
	"github.com/Ludocius/creep/internal/exitcode"
	"github.com/Ludocius/creep/internal/report"
	"github.com/Ludocius/creep/internal/termview"
)

// unchangedGaps is n unchanged entries, numbered so each path is distinct.
func unchangedGaps(n int) []report.NotEvaluated {
	gaps := make([]report.NotEvaluated, n)
	for i := range gaps {
		gaps[i] = report.NotEvaluated{Path: "lib/u" + strings.Repeat("x", i) + ".py", Reason: report.SkipUnchanged}
	}
	return gaps
}

// #573: the text summary counts unchanged entries on one line and lists
// every other reason per entry, escaped and in order. #828: the header
// counts the real gaps apart from what was left out by design. Nothing is
// printed without entries.
func TestPrintGapsCountsUnchanged(t *testing.T) {
	escaped := report.NotEvaluated{Path: "evil\x1b[2J.py", Reason: report.SkipTooLarge}
	vendor := report.NotEvaluated{Path: "node_modules", Reason: report.SkipVendorTree}
	tests := []struct {
		name    string
		gaps    []report.NotEvaluated
		want    []string
		notWant []string
	}{
		{"no gaps", nil, nil, []string{"files not evaluated", "outside --changed"}},
		{"zero unchanged", []report.NotEvaluated{escaped},
			[]string{"files not evaluated in full: 1\n", "  evil\\x1b[2J.py  too_large\n"}, []string{"outside --changed", "\x1b"}},
		{"one unchanged", unchangedGaps(1),
			[]string{"files not evaluated in full: 0, and 1 file left out by design (unchanged 1)\n", "  unchanged: 1 file outside --changed\n"}, []string{"lib/u.py"}},
		{"many unchanged", unchangedGaps(500),
			[]string{"files not evaluated in full: 0, and 500 files left out by design (unchanged 500)\n", "  unchanged: 500 files outside --changed\n"}, []string{"lib/u.py", "  unchanged\n"}},
		{"mixed keeps other reasons listed", append([]report.NotEvaluated{escaped, vendor}, unchangedGaps(3)...),
			[]string{"files not evaluated in full: 1, and 3 files and 1 directory left out by design (vendor_tree 1, unchanged 3)\n", "  evil\\x1b[2J.py  too_large\n  node_modules  vendor_tree\n  unchanged: 3 files outside --changed\n"},
			[]string{"lib/u.py", "\x1b"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer
			printGaps(&buf, tt.gaps)
			out := buf.String()
			for _, s := range tt.want {
				if !strings.Contains(out, s) {
					t.Errorf("output lacks %q:\n%s", s, out)
				}
			}
			for _, s := range tt.notWant {
				if strings.Contains(out, s) {
					t.Errorf("output holds %q:\n%s", s, out)
				}
			}
			if strings.Count(out, "outside --changed") > 1 {
				t.Errorf("more than one count line:\n%s", out)
			}
		})
	}
}

// #828: the terminal summary says where the skipped files are listed, and
// only the JSON report lists the unchanged ones.
func TestVerdictSkippedListed(t *testing.T) {
	minified := []report.NotEvaluated{{Path: "a.min.js", Reason: report.SkipMinified}}
	tests := []struct {
		name    string
		gaps    []report.NotEvaluated
		written []string
		want    string
	}{
		{"no unchanged", minified, []string{".creep/report.md"}, "(minified 1); listed in the report"},
		{"unchanged with JSON", unchangedGaps(2), []string{".creep/report.json", ".creep/report.md"}, "(unchanged 2); listed in report.json"},
		{"unchanged without JSON", unchangedGaps(2), []string{".creep/report.md"}, "(unchanged 2); unchanged files are only counted in the report"},
		{"no report written", unchangedGaps(2), nil, "(unchanged 2); no report file lists them"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var b strings.Builder
			v := verdictOf(&report.Report{Coverage: report.Coverage{NotEvaluated: tt.gaps}}, gateVerdict{}, tt.written, estimate.Limits{})
			v.Width = summaryWidth
			termview.PrintVerdict(&b, v)
			if out := strings.Join(strings.Fields(b.String()), " "); !strings.Contains(out, tt.want) {
				t.Errorf("summary lacks %q:\n%s", tt.want, out)
			}
		})
	}
}

// #828: with json left out of report.formats, the other reports count the
// unchanged files and do not say that a JSON report was written.
func TestChangedReportsWithoutJSON(t *testing.T) {
	cfg := scanRepo(t, map[string]string{"app.py": "@flask", "lib/jobs.py": "print(1)\n", "web/app.js": "@express"}, "report:\n  formats: [markdown, html, sarif]\n")
	code, out, errOut := runScanWith(fakeDeps(&fakeModel{}, calibrate.TierM), "scan", "--changed", changedListFile(t, "web/app.js\n"), "--config", cfg)
	if code != exitcode.OK {
		t.Fatalf("exit %d\n%s\n%s", code, out, errOut)
	}
	if _, err := os.Stat(filepath.Join(stateDir, reportNames["json"])); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("a JSON report was written: %v", err)
	}
	for _, format := range []string{"markdown", "html", "sarif"} {
		data, err := os.ReadFile(filepath.Join(stateDir, reportNames[format]))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(data), "unchanged: 2 files outside --changed; only a JSON report lists their paths") {
			t.Errorf("%s lacks the count line:\n%s", format, data)
		}
		if strings.Contains(string(data), "the JSON report") || strings.Contains(string(data), "lib/jobs.py") {
			t.Errorf("%s points to a JSON report nobody wrote, or names an unchanged file:\n%s", format, data)
		}
	}
}

// #573 acceptance: an incremental scan's text output (with or without
// --stats) counts the unchanged files on one line. #828: so do Markdown,
// HTML and SARIF; only JSON lists each one.
func TestScanChangedTextCountsUnchanged(t *testing.T) {
	cfg := scanRepo(t, map[string]string{"app.py": "@flask", "web/app.js": "@express", "lib/jobs.py": "print(1)\n"}, "")
	list := changedListFile(t, "web/app.js\n")
	tests := []struct {
		name    string
		args    []string
		want    []string
		notWant []string
	}{
		{"text", nil, []string{"  unchanged: 2 files outside --changed\n"}, []string{"app.py  unchanged", "lib/jobs.py  unchanged"}},
		{"text with --stats", []string{"--stats"}, []string{"  unchanged: 2 files outside --changed\n"}, []string{"app.py  unchanged", "lib/jobs.py  unchanged"}},
		{"json", []string{"--format", "json"}, []string{`"path": "lib/jobs.py"`, `"reason": "unchanged"`}, []string{"outside --changed"}},
		{"sarif", []string{"--format", "sarif"}, []string{"unchanged: 2 files outside --changed"}, []string{"lib/jobs.py"}},
		{"markdown", []string{"--format", "markdown"}, []string{"unchanged: 2 files outside --changed"}, []string{"lib/jobs.py"}},
		{"html", []string{"--format", "html"}, []string{"unchanged: 2 files outside --changed"}, []string{"lib/jobs.py"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			args := append([]string{"scan", "--changed", list, "--config", cfg}, tt.args...)
			code, out, errOut := runScanWith(fakeDeps(&fakeModel{}, calibrate.TierM), args...)
			if code != exitcode.OK {
				t.Fatalf("exit %d\n%s\n%s", code, out, errOut)
			}
			for _, s := range tt.want {
				if !strings.Contains(out, s) {
					t.Errorf("stdout lacks %q:\n%s", s, out)
				}
			}
			for _, s := range tt.notWant {
				if strings.Contains(out+errOut, s) {
					t.Errorf("output holds %q:\n%s\n%s", s, out, errOut)
				}
			}
			checkIncrementalReports(t, []string{"app.py", "lib/jobs.py"})
		})
	}
}
