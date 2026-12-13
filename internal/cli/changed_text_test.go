package cli

import (
	"bytes"
	"strings"
	"testing"

	"github.com/Ludocius/creep/internal/calibrate"
	"github.com/Ludocius/creep/internal/exitcode"
	"github.com/Ludocius/creep/internal/report"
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
// every other reason per entry, escaped and in order; the header still
// counts every entry, and nothing is printed without gaps.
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
			[]string{"files not evaluated in full: 1\n", "  unchanged: 1 file outside --changed\n"}, []string{"lib/u.py"}},
		{"many unchanged", unchangedGaps(500),
			[]string{"files not evaluated in full: 500\n", "  unchanged: 500 files outside --changed\n"}, []string{"lib/u.py", "  unchanged\n"}},
		{"mixed keeps other reasons listed", append([]report.NotEvaluated{escaped, vendor}, unchangedGaps(3)...),
			[]string{"files not evaluated in full: 4 files and 1 directory\n", "  evil\\x1b[2J.py  too_large\n  node_modules  vendor_tree\n  unchanged: 3 files outside --changed\n"},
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

// #573: the by-design line points at what the text shows above it.
func TestGapsShown(t *testing.T) {
	tests := []struct {
		name string
		gaps []report.NotEvaluated
		want string
	}{
		{"none", nil, "listed"},
		{"no unchanged", []report.NotEvaluated{{Path: "a.min.js", Reason: report.SkipMinified}}, "listed"},
		{"unchanged", unchangedGaps(1), "listed or counted"},
	}
	for _, tt := range tests {
		if got := gapsShown(tt.gaps); got != tt.want {
			t.Errorf("%s: gapsShown = %q, want %q", tt.name, got, tt.want)
		}
	}
}

// #573 acceptance: an incremental scan's text output (with or without
// --stats) counts the unchanged files on one line; every other format on
// stdout still lists each unchanged file and prints no count line.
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
		{"sarif", []string{"--format", "sarif"}, []string{"lib/jobs.py"}, []string{"outside --changed"}},
		{"markdown", []string{"--format", "markdown"}, []string{"lib/jobs.py"}, []string{"outside --changed"}},
		{"html", []string{"--format", "html"}, []string{"lib/jobs.py"}, []string{"outside --changed"}},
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
