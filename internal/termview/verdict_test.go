package termview

import (
	"bytes"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/Ludocius/creep/internal/exitcode"
	"github.com/Ludocius/creep/internal/report"
)

var gateLinePattern = regexp.MustCompile(`(?m)^Gate      (passed|FAILED), exit (\d)`)

// checkVerdict fails unless out states code, says "passed" only for 0, and
// always says a scan proves nothing safe.
func checkVerdict(t *testing.T, out string, code int) {
	t.Helper()
	m := gateLinePattern.FindStringSubmatch(out)
	if m == nil {
		t.Fatalf("no gate line in:\n%s", out)
	}
	if printed, _ := strconv.Atoi(m[2]); printed != code {
		t.Errorf("printed exit %s, returned %d:\n%s", m[2], code, out)
	}
	if strings.Contains(out, "passed, ") != (code == exitcode.OK) {
		t.Errorf("exit %d and %q:\n%s", code, m[1], out)
	}
	assertContains(t, "summary", out, []string{"No scan proves code safe."})
	checkWidth(t, out)
}

func checkWidth(t *testing.T, out string) {
	t.Helper()
	for _, l := range strings.Split(out, "\n") {
		if columns(l) > blockWidth {
			t.Errorf("line of %d columns: %q", columns(l), l)
		}
	}
}

func assertContains(t *testing.T, name, text string, want []string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(text, w) {
			t.Errorf("%s missing %q:\n%s", name, w, text)
		}
	}
}

// joinFields undoes the wrapping of labeled fields, so a test names whole
// sentences.
func joinFields(out string) string {
	return regexp.MustCompile(`\n {10}([^ ])`).ReplaceAllString(out, " $1")
}

func openFinding(id, path string, line int) report.Finding {
	return report.Finding{ID: id, Class: "sqli", Status: report.StatusProbable, Path: path, Line: line}
}

// testVerdict is a verdict on rep with no gap in a finding; a test that has
// one sets Gaps and Why, as the caller of PrintVerdict does.
func testVerdict(rep *report.Report, code int) Verdict {
	in := Verdict{Report: rep, Gaps: make([]string, len(rep.Findings)), Code: code, Width: blockWidth,
		Gate:    Gate{Rule: "probable:critical", Blocking: map[string]bool{}},
		Written: []string{".creep/report.json", ".creep/report.md"}, JSONReport: ".creep/report.json",
		ReadClasses: map[string]bool{"sqli": true, "insecure_deserialization": true}}
	for _, f := range rep.Findings {
		if code == exitcode.GateExceeded && !f.Suppressed() {
			in.Gate.Blocking[f.ID] = true
		}
	}
	return in
}

func renderVerdict(in Verdict) string {
	var b bytes.Buffer
	PrintVerdict(&b, in)
	return b.String()
}

// Protection (#809): nothing that weakens the result is hidden: each row
// is a report the full text qualifies, and the words that must survive.
func TestVerdictHidesNothing(t *testing.T) {
	with := func(change func(*report.Finding)) report.Finding {
		f := openFinding("sink-1", "a.py", 3)
		change(&f)
		return f
	}
	scanner := func(name string, status report.ScannerStatus, classes ...string) report.ScannerCoverage {
		return report.ScannerCoverage{Name: name, Status: status, Classes: classes}
	}
	skipped := scanner("gitleaks", report.ScannerEvaluated, "hardcoded_secret")
	skipped.RepoIgnoreSkipped = true
	coverage := func(s ...report.ScannerCoverage) report.Coverage { return report.Coverage{Scanners: s} }
	tests := []struct {
		name string
		rep  report.Report
		code int
		gap  string // the first finding's
		why  string
		want []string
	}{
		{"accepted risk", report.Report{Findings: []report.Finding{with(func(f *report.Finding) {
			f.Suppression = &report.Suppression{Kind: report.SuppressAccepted, Expires: "2027-02-01", Reason: "internal admin tool"}
		})}}, 0, "", "", []string{"Findings  none open, 1 accepted risk until 2027-02-01\n", "Accepted risks (listed, not counted by the gate)\n  a.py:3    sqli  sink-1  internal admin tool\n", "no open finding to fix"}},
		{"baseline entry", report.Report{Baseline: report.BaselineUse{On: true, Entries: 3, Expired: 1, Unmatched: 1}, Findings: []report.Finding{with(func(f *report.Finding) {
			f.Suppression = &report.Suppression{Kind: report.SuppressBaseline, Expires: "2027-02-01"}
		})}}, 0, "", "", []string{"none open, 1 in the baseline\n", "until 2027-02-01", "1 expired and suppress nothing, 1 matched no finding"}},
		{"unreliable model, nothing found", report.Report{Run: report.RunInfo{UnreliableModel: true}}, 0, "", "",
			[]string{"\nModel     UNRELIABLE: it failed calibration, so neither these findings nor missing ones are evidence\n", "Next      pick a model that passes calibration"}},
		{"unreliable finding", report.Report{Run: report.RunInfo{UnreliableModel: true}, Findings: []report.Finding{with(func(f *report.Finding) { f.UnreliableModel = true })}}, 1, "", "",
			[]string{"UNRELIABLE", "sink-1  unreliable_model\n"}},
		{"unreadable file", report.Report{Run: report.RunInfo{Incomplete: true, Reason: "read_failed"}, Coverage: report.Coverage{NotEvaluated: []report.NotEvaluated{
			{Path: "big.go", Reason: report.SkipTooLarge}, {Path: "secret", Reason: report.SkipReadFailed}}}}, 4, "", "a file could not be read",
			[]string{"2 items not evaluated, a file could not be read\n", "Not evaluated in full (read_failed 1, too_large 1)\n  secret    read_failed\n  big.go    too_large\n", "may be a whole directory"}},
		{"optional scanners off", report.Report{Coverage: coverage(scanner("gitleaks", report.ScannerNotEnabled, "hardcoded_secret"),
			scanner("osv-scanner", report.ScannerNotEnabled, "vulnerable_dependency"), scanner("semgrep", report.ScannerNotEnabled, "xss", "insecure_deserialization", "weak_crypto"))}, 0, "", "",
			[]string{"XSS, CSRF, missing authentication and others,\nlisted in the report. Optional scanners are off: secrets, vulnerable dependencies.\n"}},
		{"enabled scanner missing", report.Report{Coverage: coverage(scanner("gitleaks", report.ScannerMissing, "hardcoded_secret"))}, 0, "", "",
			[]string{"Scanner   gitleaks is enabled but is not on PATH; not evaluated: secrets\n"}},
		{"scanner skipped the repository's ignore file", report.Report{Coverage: coverage(skipped)}, 0, "", "",
			[]string{"Scanner   gitleaks ran: secrets; the repository's suppression file was not applied"}},
		{"by-design skips", report.Report{Findings: []report.Finding{{ID: "sink-9", Status: report.StatusNotEvaluated, Reason: "low_risk"}}, Coverage: report.Coverage{NotEvaluated: []report.NotEvaluated{
			{Path: "node_modules", Reason: report.SkipVendorTree}, {Path: "a.min.js", Reason: report.SkipMinified}}}}, 0, "", "",
			[]string{"Skipped   1 file and 1 directory left out by design (vendor_tree 1, minified 1)", "listed in the report", "1 sink rated low risk, by design at tier S"}},
		{"changed files only", report.Report{Incremental: report.Incremental{On: true, Listed: 3, Missing: 1}, Coverage: report.Coverage{NotEvaluated: []report.NotEvaluated{{Path: "b.py", Reason: report.SkipUnchanged}}}}, 0, "", "",
			[]string{"complete for the --changed files only: ", "Changed   2 listed files scanned, 1 listed path is", "1 unchanged file not evaluated"}},
		{"verified and probable apart", report.Report{Verification: report.Verification{Status: report.VerificationAppBuilt, PoCs: report.PoCSummary{Ran: 2, Intermittent: 1}}, Findings: []report.Finding{
			with(func(f *report.Finding) {
				f.ID, f.Status, f.PoC = "sink-2", report.StatusVerified, report.PoCRate{Verified: 3, Runs: 5}
			}), openFinding("sink-1", "a.py", 3)}}, 1, "", "",
			[]string{"2 open (1 verified)", "Open findings (verified: a proof of concept ran in the sandbox and exploited it)\n  a.py:3    sqli  sink-2  verified in 3/5 runs, intermittent\n",
				"Open findings (probable: the model traced input to a sink; no proof of concept confirmed it)\n  a.py:3    sqli  sink-1\n", "Sandbox   the app was built offline"}},
		{"partial and unstable", report.Report{Run: report.RunInfo{Incomplete: true, Reason: "partial_slice"}, Findings: []report.Finding{with(func(f *report.Finding) {
			f.Partial, f.Stability = true, report.NewStability(2, 3)
		})}}, 4, "partial_slice", "the model saw only part of a code path", []string{"1 item not evaluated in full, the model saw only part", "1 open (1 from a partial slice, 1 not found in every --stability run)", "partial slice; unstable discovery: seen in 2 of 3 runs"}},
		{"scanner match is no model judgment", report.Report{Findings: []report.Finding{with(func(f *report.Finding) { f.Class = "hardcoded_secret" })}}, 1, "", "",
			[]string{"Open findings (probable: an optional scanner matched it; nothing was run to prove it)\n"}},
		{"unknown reason", report.Report{Run: report.RunInfo{Incomplete: true, Reason: "run_not_ended"}}, 4, "", "reason run_not_ended", []string{"INCOMPLETE: reason run_not_ended\n"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			in := testVerdict(&tt.rep, tt.code)
			in.Why = tt.why
			if tt.gap != "" {
				in.Gaps[0], in.PartialSlice = tt.gap, tt.gap == "partial_slice"
			}
			out := renderVerdict(in)
			checkVerdict(t, out, tt.code)
			assertContains(t, "summary", joinFields(out), tt.want)
		})
	}
}

// The classes the footer calls outside creep's scope, and semgrep's that
// scannersOff leaves to it, must stay classes no scan looks for.
func TestVerdictFooterNamesClassesNotLookedFor(t *testing.T) {
	have := map[string]bool{}
	for _, c := range report.NotLookedForClasses() {
		have[c.Class] = true
	}
	for _, class := range []string{"xss", "csrf", "missing_auth", "weak_crypto"} {
		if !have[class] {
			t.Errorf("the footer says creep never looks for %s, but it does", class)
		}
	}
}

// Lists are capped with a count and a pointer, blocking findings first; with
// no report file to point at, every row prints.
func TestVerdictCapsLists(t *testing.T) {
	rep := &report.Report{}
	for i := range 50 {
		rep.Findings = append(rep.Findings, openFinding(fmt.Sprintf("sink-%d", i), "a.py", i+1))
	}
	in := testVerdict(rep, exitcode.GateExceeded)
	in.Gate.Blocking = map[string]bool{"sink-49": true}
	out := renderVerdict(in)
	assertContains(t, "capped", out, []string{"  and 30 more, listed in the report\n", "nothing was run to prove it)\n  a.py:50    sqli  sink-49  fails the gate\n"})
	in.Written, in.JSONReport = nil, ""
	out = renderVerdict(in)
	if n := strings.Count(out, "\n  a.py:"); n != 50 {
		t.Errorf("%d rows with no report file, want 50", n)
	}
	assertContains(t, "no report", out, []string{"no report file was written"})
}

// creep why reads the JSON report, so the next step names it only when this
// run wrote one.
func TestVerdictNextNeedsJSON(t *testing.T) {
	in := testVerdict(&report.Report{Findings: []report.Finding{openFinding("sink-1", "a.py", 3)}}, exitcode.GateExceeded)
	assertContains(t, "with JSON", renderVerdict(in), []string{"Next      creep why sink-1\n"})
	in.Written, in.JSONReport = []string{".creep/report.md"}, ""
	assertContains(t, "without JSON", renderVerdict(in), []string{"Next      look at the first finding (creep why needs json in report.formats)\n"})
}

// Color only adds: without its sequences the colored summary is the plain
// one, byte for byte.
func TestVerdictColorOnlyAdds(t *testing.T) {
	in := testVerdict(&report.Report{Findings: []report.Finding{openFinding("sink-1", "a.py", 3)}}, exitcode.GateExceeded)
	plain := renderVerdict(in)
	in.Color = true
	colored := renderVerdict(in)
	assertContains(t, "colored", colored, []string{red + "FAILED, exit 1" + reset + ":", "  " + red + "a.py:3" + reset + "    sqli"})
	if got := stripColor(colored); got != plain {
		t.Errorf("color changed the text:\n%s\nwant\n%s", got, plain)
	}
}

func stripColor(s string) string {
	return regexp.MustCompile(`\x1b\[[0-9;]*m`).ReplaceAllString(s, "")
}

// BenchmarkVerdict1000 is the summary of 1,000 findings (#809: under 1 ms).
func BenchmarkVerdict1000(b *testing.B) {
	rep := &report.Report{}
	for i := range 1000 {
		rep.Findings = append(rep.Findings, openFinding(fmt.Sprintf("sink-%d", i), fmt.Sprintf("app/module%d/handlers.py", i), i+1))
	}
	in := testVerdict(rep, exitcode.GateExceeded)
	in.Color = true
	b.ReportAllocs()
	for b.Loop() {
		PrintVerdict(io.Discard, in)
	}
}
