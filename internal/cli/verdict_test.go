package cli

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/Ludocius/creep/internal/calibrate"
	"github.com/Ludocius/creep/internal/config"
	"github.com/Ludocius/creep/internal/estimate"
	"github.com/Ludocius/creep/internal/exitcode"
	"github.com/Ludocius/creep/internal/report"
	"github.com/Ludocius/creep/internal/termview"
)

// summaryWidth is the most columns the summary takes.
const summaryWidth = 100

// onTerminal makes deps treat every output as a terminal without ANSI: the
// summary prints, uncolored, and stderr keeps its plain lines. Like the
// real check, it knows no writer Run wrapped.
func onTerminal(deps scanDeps) scanDeps {
	deps.terminal = func(w io.Writer) termview.Info {
		_, bare := w.(*bytes.Buffer)
		return termview.Info{TTY: bare, Width: summaryWidth}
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
		if n := utf8.RuneCountInString(l); n > summaryWidth { // these runs print only narrow runes
			t.Errorf("line of %d columns: %q", n, l)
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
			deps.terminal = func(io.Writer) termview.Info { return termview.Info{TTY: tt.tty} }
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

func stripColor(s string) string {
	return regexp.MustCompile(`\x1b\[[0-9;]*m`).ReplaceAllString(s, "")
}

// What the scan hands the summary: each finding's gap, with a low-risk skip
// as none, the reason in words, and what to do about it, with the limits the
// run had.
func TestVerdictOf(t *testing.T) {
	limits := estimate.Limits{Budget: config.Defaults().Budget}
	rep := func(reason string) *report.Report {
		return &report.Report{Run: report.RunInfo{Incomplete: reason != "", Reason: reason}, Findings: []report.Finding{
			{ID: "sink-1", Status: report.StatusProbable},
			{ID: "sink-2", Status: report.StatusNotEvaluated, Reason: reasonLowRisk},
			{ID: "sink-3", Status: report.StatusProbable, Partial: true},
			{ID: "sink-4", Status: report.StatusNotEvaluated, Reason: reasonStepCap},
		}}
	}
	tests := []struct{ name, reason, why, step string }{
		{"complete", "", "", ""},
		{"partial slice", reasonPartialSlice, "the model saw only part of a code path", "fix what stopped those items, then scan again"},
		{"unreadable file", "read_failed", "a file could not be read", "fix what stopped those items, then scan again"},
		{"budget", reasonPlanBudget, "the budget ran out", fmt.Sprintf("budget.max_tokens %d", limits.MaxTokens)},
		{"step cap", reasonStepCap, "the tier's step limit was reached", "no budget raises it"},
		{"unknown reason", "run_not_ended", "reason run_not_ended", "fix what stopped those items, then scan again"},
		{"hostile reason", "a\x1b[2J", `reason a\x1b[2J`, "fix what stopped those items, then scan again"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			v := verdictOf(rep(tt.reason), gateVerdict{}, nil, limits)
			if want := []string{"", "", reasonPartialSlice, reasonStepCap}; !slices.Equal(v.Gaps, want) {
				t.Errorf("gaps %q, want %q", v.Gaps, want)
			}
			if !v.PartialSlice {
				t.Error("the partial slice is not passed on")
			}
			if v.Why != tt.why || !strings.Contains(strings.Join(v.Steps, " "), tt.step) || (len(v.Steps) == 0) != (tt.step == "") {
				t.Errorf("why %q, steps %q", v.Why, v.Steps)
			}
		})
	}
	stepCap := &report.Report{Findings: []report.Finding{{Status: report.StatusNotEvaluated, Reason: reasonStepCap, Partial: true}}}
	if verdictOf(stepCap, gateVerdict{}, nil, limits).PartialSlice {
		t.Error("a finding that was not evaluated counts as a partial slice")
	}
	for _, written := range [][]string{{".creep/report.md"}, {".creep/report.md", ".creep/report.json"}} {
		if v := verdictOf(rep(""), gateVerdict{}, written, limits); (v.JSONReport != "") != (len(written) == 2) {
			t.Errorf("written %q: JSON report %q", written, v.JSONReport)
		}
	}
}
