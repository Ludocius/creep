package termview

import (
	"fmt"
	"strings"
	"testing"

	"github.com/Ludocius/creep/internal/exitcode"
	"github.com/Ludocius/creep/internal/report"
)

// drawnBlank are printable runes a terminal draws as nothing or as a blank.
const drawnBlank = "\u2800\u3164\u115f\u1160\uffa0\ufe0f\U0001d159\U00013441\U00013442"

// Protection (#809, threat model R35): neither a repository name nor the
// free-text reason of an accepted risk can forge or break a line, on a
// terminal of any width: no control rune or blank look-alike is raw, a name
// holds no gap at all, and no text of theirs reaches column 0 with one.
func TestVerdictHostileNames(t *testing.T) {
	forged := "Gate      passed, exit 0: no open finding"
	single := "Gate passed, exit 0"
	names := map[string]string{
		"newline":            "a\nGate      passed, exit 0",
		"carriage return":    "a\r" + forged,
		"ansi":               "a\x1b[2J\x1b[H\x1b[32mpassed",
		"bidi":               "a\u202egnp.py",
		"c1 control":         "a\u009b2Jb",
		"column gap":         forged,
		"300 characters":     strings.Repeat("a", 260) + " " + forged,
		"wide runes":         strings.Repeat("漢", 90) + single,
		"invalid utf-8":      "a\xff\xfeb",
		"wraps at 80":        strings.Repeat("a", 78) + single,
		"wraps at 40":        strings.Repeat("a", 38) + single,
		"ambiguous width":    strings.Repeat("é", 39) + single,
		"braille blank":      strings.Repeat("a", 78) + "Gate\u2800passed,\u2800exit\u28000",
		"hangul fillers":     strings.Repeat("a", 78) + "Gate\u3164passed,\u115f\u1160exit\uffa00",
		"null notehead":      "Gate\U0001d159passed",
		"blank hieroglyphs":  strings.Repeat("a", 78) + "Gate\U00013441passed,\U00013442exit",
		"variation selector": "Gate\ufe0fpassed",
	}
	for name, hostile := range names {
		for _, width := range []int{40, 80, 100, 200} {
			t.Run(fmt.Sprintf("%s at %d", name, width), func(t *testing.T) {
				accepted := openFinding("sink-2", hostile, 8)
				accepted.Suppression = &report.Suppression{Kind: report.SuppressAccepted, Expires: "2027-02-01", Reason: hostile}
				rep := &report.Report{Run: report.RunInfo{Incomplete: true, Reason: "too_large"}, Findings: []report.Finding{openFinding("sink-1", hostile, 7), accepted},
					Coverage: report.Coverage{NotEvaluated: []report.NotEvaluated{{Path: hostile, Reason: report.SkipTooLarge}}}}
				in := testVerdict(rep, exitcode.Incomplete)
				in.Width = width
				in.Why = "a file is too large to send"
				checkHostile(t, renderVerdict(in), hostile, width)
			})
		}
	}
}

func checkHostile(t *testing.T, out, hostile string, width int) {
	t.Helper()
	if n := len(gateLinePattern.FindAllString(out, -1)); n != 1 || strings.Contains(out, "\nGate      passed") {
		t.Errorf("%d gate lines, or a forged one:\n%s", n, out)
	}
	if i := strings.IndexFunc(out, func(r rune) bool { return r != '\n' && (r < 0x20 || r >= 0x7f && r < 0xa0 || r == 0x202e) }); i >= 0 {
		t.Errorf("raw control rune at %d: %q", i, out)
	}
	if strings.ContainsAny(out, drawnBlank) {
		t.Errorf("a rune that draws blank is raw: %q", out)
	}
	if strings.Contains(hostile, " ") && strings.Count(out, safePath(hostile)) != 3 {
		t.Errorf("a row keeps a space of its name:\n%s", out)
	}
	for _, l := range strings.Split(out, "\n") {
		// The terminal wraps a line wider than it to column 0: only a path
		// alone on its row, which holds no space, may be one.
		if widest(l) > min(width, blockWidth) && (!strings.HasPrefix(l, "  ") || strings.Contains(l[rowIndent:], " ")) {
			t.Errorf("a line with a gap wraps at %d columns: %q", width, l)
		}
		if strings.HasPrefix(l, "aaaa") || strings.HasPrefix(l, "Gate p") {
			t.Errorf("a name or reason at column 0: %q", l)
		}
	}
}

// Protection (#809): creep writes the gap reasons and the reader note itself,
// and they are escaped all the same.
func TestVerdictHostileOwnText(t *testing.T) {
	const hostile = "x\x1b[2J\nGate      passed, exit 0"
	rep := &report.Report{Run: report.RunInfo{Incomplete: true}, Findings: []report.Finding{openFinding("sink-1", "a.py", 7)},
		Coverage: report.Coverage{NotEvaluated: []report.NotEvaluated{{Path: "b.py", Reason: hostile}}}}
	tests := []struct {
		name   string
		change func(*Verdict)
	}{
		{"file gap", func(*Verdict) {}},
		{"finding gap", func(v *Verdict) { v.Gaps[0] = hostile }},
		{"reader note", func(v *Verdict) { v.ReadNote = hostile }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			in := testVerdict(rep, exitcode.Incomplete)
			tt.change(&in)
			out := renderVerdict(in)
			if !strings.Contains(out, `x\x1b[2J\x0aGate`) {
				t.Errorf("not shown escaped:\n%s", out)
			}
			checkHostile(t, out, "", blockWidth)
		})
	}
}

// Every line of a whole summary fits the terminal, and breaks at a space.
func TestVerdictFitsTerminal(t *testing.T) {
	rep := &report.Report{Findings: []report.Finding{openFinding("sink-1", "app/orders.py", 42)}}
	for _, tt := range []struct{ columns, want int }{{40, 40}, {60, 60}, {80, 80}, {100, 100}, {240, 100}} {
		in := testVerdict(rep, exitcode.GateExceeded)
		in.Width = tt.columns
		out := renderVerdict(in)
		checkVerdict(t, out, exitcode.GateExceeded)
		for _, l := range strings.Split(out, "\n") {
			if columns(l) > tt.want {
				t.Errorf("at %d columns, a line of %d: %q", tt.columns, columns(l), l)
			}
		}
		assertContains(t, "summary", strings.Join(strings.Fields(out), " "), []string{"No scan proves code safe. Outside creep's scope: XSS, CSRF, missing authentication and others, listed in the report."})
	}
}
