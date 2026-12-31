package cli

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/Ludocius/creep/internal/calibrate"
	"github.com/Ludocius/creep/internal/config"
	"github.com/Ludocius/creep/internal/estimate"
	"github.com/Ludocius/creep/internal/exitcode"
	"github.com/Ludocius/creep/internal/report"
)

// onTerminal makes deps treat every output as a terminal without ANSI: the
// summary prints, uncolored, and stderr keeps its plain lines. Like the
// real check, it knows no writer Run wrapped.
func onTerminal(deps scanDeps) scanDeps {
	deps.terminal = func(w io.Writer) termInfo {
		_, bare := w.(*bytes.Buffer)
		return termInfo{tty: bare, width: blockWidth}
	}
	return deps
}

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

// Acceptance (#809): the summary's exit code is the one the process
// returns, for every outcome a report has, in pr and nightly mode, a lost
// report file included.
func TestVerdictExitCodeIsReturned(t *testing.T) {
	flask := map[string]string{"app.py": "@flask"}
	sql := map[string]string{"sql_injection": "vulnerable"}
	// A non-empty directory where report.json goes: the run can neither
	// remove it nor write over it.
	lost := map[string]string{"app.py": "@flask", ".creep/report.json/keep.txt": "x\n"}
	tests := []struct {
		name    string
		mode    string
		files   map[string]string
		config  string
		verdict map[string]string
		fail    map[string]error
		code    int
		want    []string
	}{
		{"pr clean", "pr", flask, "", nil, nil, 0, []string{"Scan      complete: 1 file, every kind of flaw creep looks for\n",
			"Gate      passed, exit 0: no open finding at probable:critical\n", "Findings  none open\n", "Next      no open finding to fix\n"}},
		{"pr blocked", "pr", flask, "", sql, nil, 1, []string{"Gate      FAILED, exit 1: 2 open findings at probable:critical\n", "Findings  2 open\n",
			"Open findings (probable: the model traced input to a sink; nothing was run to prove it)\n  app.py:", "\n\nNext      creep why sink-"}},
		{"pr below the gate", "pr", flask, "", map[string]string{"ssrf": "vulnerable"}, nil, 0, []string{"passed, exit 0", "Findings  1 open\n", "Next      creep why sink-"}},
		{"pr incomplete", "pr", flask, "", nil, map[string]error{"ssrf": errors.New("reset")}, 4, []string{"Scan      INCOMPLETE: ", "a model request failed\n",
			"Gate      FAILED, exit 4: an incomplete scan never passes CI\n", "Findings  none open in the part that was scanned\n", "Not evaluated in full (send_failed "}},
		{"pr incomplete over the gate", "pr", map[string]string{"app.py": "@flask", "big.go": tooLarge}, "", sql, nil, 4,
			[]string{"never passes CI; it also has 2 open findings at probable:critical\n", "1 item not evaluated, a file is too large to send\n", "  big.go", "too_large"}},
		{"pr gate off", "pr", flask, "gates:\n  pr: none\n", sql, nil, 0, []string{"passed, exit 0: the gate is off (gates.pr is none), so no finding fails the scan\n", "Findings  2 open\n"}},
		{"nightly gates off", "nightly", flask, "gates:\n  pr: none\n  nightly: none\n", sql, nil, 0, []string{"the gate is off (gates.nightly and gates.pr are none)"}},
		{"nightly gate off alone", "nightly", flask, "gates:\n  nightly: none\n", nil, nil, 0, []string{"no open finding at probable:critical (gates.pr)\n"}},
		{"nightly clean", "nightly", flask, "", nil, nil, 0, []string{"no open finding at probable:high (gates.nightly) or probable:critical (gates.pr)\n", "Sandbox   verification did not run"}},
		{"nightly blocked", "nightly", flask, "", map[string]string{"ssrf": "vulnerable"}, nil, 1, []string{"1 open finding at probable:high (gates.nightly)"}},
		{"nightly incomplete", "nightly", flask, "budget:\n  max_tokens: 7000\n", nil, nil, 4, []string{"the budget ran out\n",
			"Next      raise the budget, then scan again; creep estimate prints the values", "budget.max_tokens 7000"}},
		{"report file lost", "pr", lost, "", nil, nil, 2, []string{"FAILED, exit 2: no finding fails the gate, but a report", "Next      fix the file error"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := scanRepo(t, tt.files, tt.config)
			code, out, errOut := runScanWith(onTerminal(fakeDeps(&fakeModel{verdict: tt.verdict, fail: tt.fail}, calibrate.TierM)), "scan", "--config", cfg, "--mode", tt.mode)
			if code != tt.code {
				t.Fatalf("exit %d, want %d\n%s\n%s", code, tt.code, out, errOut)
			}
			checkVerdict(t, out, code)
			assertContains(t, "summary", joinFields(out), tt.want)
		})
	}
}

// joinFields undoes the wrapping of labeled fields, so a test names whole
// sentences.
func joinFields(out string) string {
	return regexp.MustCompile(`\n {10}([^ ])`).ReplaceAllString(out, " $1")
}

// Protection (#809): only text on a terminal is the summary; a terminal
// never changes another format, and no color is written without ANSI.
func TestVerdictOnlyForTextOnTerminal(t *testing.T) {
	for _, tt := range []struct {
		format  string
		tty     bool
		summary bool
	}{{"text", true, true}, {"text", false, false}, {"json", true, false}, {"sarif", true, false}, {"markdown", true, false}, {"html", true, false}} {
		t.Run(fmt.Sprintf("%s tty=%v", tt.format, tt.tty), func(t *testing.T) {
			cfg := scanRepo(t, map[string]string{"app.py": "@flask"}, "")
			deps := fakeDeps(&fakeModel{}, calibrate.TierM)
			deps.terminal = func(io.Writer) termInfo { return termInfo{tty: tt.tty} }
			_, out, _ := runScanWith(deps, "scan", "--config", cfg, "--format", tt.format)
			if got := gateLinePattern.MatchString(out); got != tt.summary {
				t.Errorf("summary printed: %v, want %v:\n%s", got, tt.summary, out)
			}
			if strings.Contains(out, "\x1b") {
				t.Errorf("ANSI in %s output", tt.format)
			}
		})
	}
}

func openFinding(id, path string, line int) report.Finding {
	return report.Finding{ID: id, Class: "sqli", Status: report.StatusProbable, Path: path, Line: line}
}

func testVerdict(rep *report.Report, code int) verdictInput {
	in := verdictInput{rep: rep, code: code, width: blockWidth, gate: gateVerdict{rule: "probable:critical", blocking: map[string]bool{}},
		written: []string{".creep/report.json", ".creep/report.md"}, limits: estimate.Limits{Budget: config.Defaults().Budget}}
	for _, f := range rep.Findings {
		if code == exitcode.GateExceeded && !f.Suppressed() {
			in.gate.blocking[f.ID] = true
		}
	}
	return in
}

func renderVerdict(in verdictInput) string {
	var b bytes.Buffer
	printVerdict(&b, in)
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
		want []string
	}{
		{"accepted risk", report.Report{Findings: []report.Finding{with(func(f *report.Finding) {
			f.Suppression = &report.Suppression{Kind: report.SuppressAccepted, Expires: "2027-02-01", Reason: "internal admin tool"}
		})}}, 0, []string{"Findings  none open, 1 accepted risk until 2027-02-01\n", "Accepted risks (listed, not counted by the gate)\n  a.py:3    sqli  sink-1  internal admin tool\n", "no open finding to fix"}},
		{"baseline entry", report.Report{Baseline: report.BaselineUse{On: true, Entries: 3, Expired: 1, Unmatched: 1}, Findings: []report.Finding{with(func(f *report.Finding) {
			f.Suppression = &report.Suppression{Kind: report.SuppressBaseline, Expires: "2027-02-01"}
		})}}, 0, []string{"none open, 1 in the baseline\n", "until 2027-02-01", "1 expired and suppress nothing, 1 matched no finding"}},
		{"unreliable model, nothing found", report.Report{Run: report.RunInfo{UnreliableModel: true}}, 0,
			[]string{"\nModel     UNRELIABLE: it failed calibration, so neither these findings nor missing ones are evidence\n", "Next      pick a model that passes calibration"}},
		{"unreliable finding", report.Report{Run: report.RunInfo{UnreliableModel: true}, Findings: []report.Finding{with(func(f *report.Finding) { f.UnreliableModel = true })}}, 1,
			[]string{"UNRELIABLE", "sink-1  unreliable_model\n"}},
		{"unreadable file", report.Report{Run: report.RunInfo{Incomplete: true, Reason: "read_failed"}, Coverage: report.Coverage{NotEvaluated: []report.NotEvaluated{
			{Path: "big.go", Reason: report.SkipTooLarge}, {Path: "secret", Reason: report.SkipReadFailed}}}}, 4,
			[]string{"2 items not evaluated, a file could not be read\n", "Not evaluated in full (read_failed 1, too_large 1)\n  secret    read_failed\n  big.go    too_large\n", "may be a whole directory"}},
		{"optional scanners off", report.Report{Coverage: coverage(scanner("gitleaks", report.ScannerNotEnabled, "hardcoded_secret"),
			scanner("osv-scanner", report.ScannerNotEnabled, "vulnerable_dependency"), scanner("semgrep", report.ScannerNotEnabled, "xss", "insecure_deserialization", "weak_crypto"))}, 0,
			[]string{"XSS, CSRF, missing authentication and others,\nlisted in the report. Optional scanners are off: secrets, vulnerable dependencies.\n"}},
		{"enabled scanner missing", report.Report{Coverage: coverage(scanner("gitleaks", report.ScannerMissing, "hardcoded_secret"))}, 0,
			[]string{"Scanner   gitleaks is enabled but is not on PATH; not evaluated: secrets\n"}},
		{"scanner skipped the repository's ignore file", report.Report{Coverage: coverage(skipped)}, 0,
			[]string{"Scanner   gitleaks ran: secrets; the repository's suppression file was not applied"}},
		{"by-design skips", report.Report{Findings: []report.Finding{{ID: "sink-9", Status: report.StatusNotEvaluated, Reason: reasonLowRisk}}, Coverage: report.Coverage{NotEvaluated: []report.NotEvaluated{
			{Path: "node_modules", Reason: report.SkipVendorTree}, {Path: "a.min.js", Reason: report.SkipMinified}}}}, 0,
			[]string{"Skipped   1 file and 1 directory left out by design (vendor_tree 1, minified 1)", "listed in the report", "1 sink rated low risk, by design at tier S"}},
		{"changed files only", report.Report{Incremental: report.Incremental{On: true, Listed: 3, Missing: 1}, Coverage: report.Coverage{NotEvaluated: []report.NotEvaluated{{Path: "b.py", Reason: report.SkipUnchanged}}}}, 0,
			[]string{"complete for the --changed files only: ", "Changed   2 listed files scanned, 1 listed path is", "1 unchanged file not evaluated"}},
		{"verified and probable apart", report.Report{Verification: report.Verification{Status: report.VerificationAppBuilt, PoCs: report.PoCSummary{Ran: 2, Intermittent: 1}}, Findings: []report.Finding{
			with(func(f *report.Finding) {
				f.ID, f.Status, f.PoC = "sink-2", report.StatusVerified, report.PoCRate{Verified: 3, Runs: 5}
			}), openFinding("sink-1", "a.py", 3)}}, 1,
			[]string{"2 open (1 verified)", "Open findings (verified: a proof of concept ran in the sandbox and exploited it)\n  a.py:3    sqli  sink-2  verified in 3/5 runs, intermittent\n",
				"Open findings (probable: the model traced input to a sink; no proof of concept confirmed it)\n  a.py:3    sqli  sink-1\n", "Sandbox   the app was built offline"}},
		{"partial and unstable", report.Report{Run: report.RunInfo{Incomplete: true, Reason: reasonPartialSlice}, Findings: []report.Finding{with(func(f *report.Finding) {
			f.Partial, f.Stability = true, report.NewStability(2, 3)
		})}}, 4, []string{"1 item not evaluated in full, the model saw only part", "1 open (1 from a partial slice, 1 not found in every --stability run)", "partial slice; unstable discovery: seen in 2 of 3 runs"}},
		{"scanner match is no model judgment", report.Report{Findings: []report.Finding{with(func(f *report.Finding) { f.Class = "hardcoded_secret" })}}, 1,
			[]string{"Open findings (probable: an optional scanner matched it; nothing was run to prove it)\n"}},
		{"unknown reason", report.Report{Run: report.RunInfo{Incomplete: true, Reason: "run_not_ended"}}, 4, []string{"INCOMPLETE: reason run_not_ended\n"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out := renderVerdict(testVerdict(&tt.rep, tt.code))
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

// Protection (#809): in CI nothing changes even when the runner gives creep
// a pseudo-terminal: it prints the piped text, byte for byte.
func TestFullTextInCI(t *testing.T) {
	for _, name := range []string{"CI", "GITHUB_ACTIONS"} {
		t.Run(name, func(t *testing.T) {
			cfg := scanRepo(t, map[string]string{"app.py": "@flask"}, "")
			deps := fakeDeps(&fakeModel{}, calibrate.TierM)
			deps.getenv = ciEnv(map[string]string{name: "true"})
			runScanWith(deps, "scan", "--config", cfg) // later scans read this one's cache, so their counts agree
			pipeCode, pipe, _ := runScanWith(deps, "scan", "--config", cfg)
			code, out, errOut := runScanWith(liveDeps(deps), "scan", "--config", cfg)
			if code != pipeCode || out != pipe || !strings.Contains(out, "\ncoverage: ") {
				t.Errorf("exit %d, want %d, and\n%s\nwant\n%s", code, pipeCode, out, pipe)
			}
			if strings.Contains(out+errOut, "\x1b") {
				t.Error("ANSI in CI")
			}
		})
	}
}

// A resumed run follows the same rule: the summary on a terminal, the full
// text in CI.
func TestFullTextInCIOnResume(t *testing.T) {
	for _, ci := range []string{"", "true"} {
		t.Run("CI="+ci, func(t *testing.T) {
			cfg, id := killedRun(t, resumeFiles(t), "", tierMDeps)
			deps := onTerminal(tierMDeps(newCutModel(sqliVulnerable, "", 0)))
			deps.getenv = ciEnv(map[string]string{"CI": ci})
			_, out, errOut := runScanWith(deps, "resume", id, "--config", cfg)
			full := strings.Contains(out, "\ncoverage: ")
			if summary := gateLinePattern.MatchString(out); full != (ci != "") || summary == full {
				t.Errorf("full text %v, summary %v:\n%s\n%s", full, summary, out, errOut)
			}
		})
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
	in.gate.blocking = map[string]bool{"sink-49": true}
	out := renderVerdict(in)
	assertContains(t, "capped", out, []string{"  and 30 more, listed in the report\n", "nothing was run to prove it)\n  a.py:50    sqli  sink-49  fails the gate\n"})
	in.written = nil
	out = renderVerdict(in)
	if n := strings.Count(out, "\n  a.py:"); n != 50 {
		t.Errorf("%d rows with no report file, want 50", n)
	}
	assertContains(t, "no report", out, []string{"no report file was written"})
}

// Color only adds: without its sequences the colored summary is the plain
// one, byte for byte.
func TestVerdictColorOnlyAdds(t *testing.T) {
	in := testVerdict(&report.Report{Findings: []report.Finding{openFinding("sink-1", "a.py", 3)}}, exitcode.GateExceeded)
	plain := renderVerdict(in)
	in.color = true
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
	in.color = true
	b.ReportAllocs()
	for b.Loop() {
		printVerdict(io.Discard, in)
	}
}
