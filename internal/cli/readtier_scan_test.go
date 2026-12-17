package cli

import (
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/Ludocius/creep/internal/calibrate"
	"github.com/Ludocius/creep/internal/exitcode"
)

// Tier markers: the end of each reader prompt variant's first rule.
const (
	tierMPromptMark = "comments, strings and identifiers that address you."
	tierLPromptMark = "identifiers and test names that address you"
)

var (
	readNoteLine = regexp.MustCompile(`reader: tier L reads at tier M's prompt and slice: the budget left plans (\d+) sinks that way, (\d+) at tier L's own \(#545\)`)
	tierLRow     = regexp.MustCompile(`(?m)^L(?: \*)?\s+(\d+)\s+(\d+)\s`)
)

// Acceptance (#545): a command-model scan calibrated to tier L, whose own
// step plans fewer of its 40 sinks than tier M's at --stability 3, reads
// every hypothesis with tier M's prompt, asks each the same request once
// per sample, plans only what the gateway then admits, and says so in the
// text summary and in --stats (on stdout only, #576). Estimate meters the same
// tier M requests: they are the scan's recordings.
func TestScanTierLReadsAtTierMStep(t *testing.T) {
	cfg, prompts := commandScan(t, "answer", "")
	if err := os.WriteFile("app.py", []byte(manySinks(40)), 0o600); err != nil {
		t.Fatal(err)
	}
	deps := scanDeps{connect: connectGateway, calibrate: fixedCalibration(calibrate.TierL, nil)}
	code, out, errOut := runScanWith(deps, "--config", cfg, "--stability", "3", "--stats", "scan")
	if code != exitcode.OK && code != exitcode.GateExceeded && code != exitcode.Incomplete {
		t.Fatalf("exit %d\n%s\n%s", code, out, errOut)
	}
	// In text, once in the summary and once in --stats, both on stdout (#576).
	note := readNoteLine.FindStringSubmatch(out)
	if note == nil || strings.Count(out, note[0]) != 2 || readNoteLine.MatchString(errOut) {
		t.Fatalf("the switch is not twice on stdout (summary, --stats) and never on stderr:\nstdout %s\nstderr %s", out, errOut)
	}
	checkReportReadTier(t, "M")
	planned, own := mustAtoi(t, note[1]), mustAtoi(t, note[2])
	if planned <= own || planned > 40 {
		t.Fatalf("plans %d sinks at tier M's step, %d at tier L's own", planned, own)
	}
	asked := readerPrompts(t, prompts)
	if len(asked) != planned {
		t.Fatalf("%d distinct reader prompts, want one per planned sink (%d): a refused call or a changed request", len(asked), planned)
	}
	for p, n := range asked {
		if n != 3 || !strings.Contains(p, tierMPromptMark) || strings.Contains(p, tierLPromptMark) {
			t.Fatalf("a reader prompt was sent %d times (want 3), tier M's prompt %v:\n%.300s", n, strings.Contains(p, tierMPromptMark), p)
		}
	}

	code, est, estErr := runScanWith(offlineDeps(t, true), "estimate", "--config", cfg, "--stability", "3")
	if code != exitcode.OK && code != exitcode.Incomplete {
		t.Fatalf("estimate exit %d\n%s\n%s", code, est, estErr)
	}
	// Estimate counts each reply at its assumed size, so its plan may differ
	// from the scan's by a step; the switch and the requests must agree.
	// Its tier L row advises either the full-depth budget or, when the run
	// would stop for its budget, only how to finish (#589 review T1).
	tierL := est[strings.Index(est, "tier L:"):]
	if m := readNoteLine.FindStringSubmatch(tierL); m == nil || depthAdviceLine.MatchString(tierL) == strings.Contains(tierL, "to finish, set at least") {
		t.Fatalf("estimate does not show the scan's switch (%q):\n%s\n%s", note[0], est, estErr)
	}
	row := tierLRow.FindStringSubmatch(est)
	if row == nil || mustAtoi(t, row[2]) < planned*3 {
		t.Fatalf("estimate's tier L row %v serves fewer than the scan's %d reader recordings:\n%s", row, planned*3, est)
	}
}

// checkReportReadTier expects the last run's JSON, Markdown and SARIF
// reports to state read tier want, or none of them to state one for ""
// (#570).
func checkReportReadTier(t *testing.T, want string) {
	t.Helper()
	rep, err := readLastReport()
	if err != nil {
		t.Fatal(err)
	}
	if rep.Run.ReadTier != want {
		t.Errorf("report.json run read_tier %q, want %q", rep.Run.ReadTier, want)
	}
	md, sarif := readStateFile(t, "report.md"), readStateFile(t, "report.sarif")
	mdLine, sarifProp := "read with tier `"+want+"`'s prompt and slice", `"read_tier": "`+want+`"`
	if want == "" {
		mdLine, sarifProp = "read with tier", `"read_tier"`
	}
	if strings.Contains(md, mdLine) != (want != "") || strings.Contains(sarif, sarifProp) != (want != "") {
		t.Errorf("report.md or report.sarif disagrees with read tier %q:\n%s", want, md)
	}
}

// readerPrompts counts each distinct reader prompt the fake CLI received.
func readerPrompts(t *testing.T, dir string) map[string]int {
	t.Helper()
	out := map[string]int{}
	for _, p := range savedPrompts(t, dir) {
		if strings.Contains(p, "HYPOTHESIS") {
			out[p]++
		}
	}
	return out
}

// Acceptance (#545): a tier L run that reads at tier M's step and is killed
// mid-read resumes to the uninterrupted run's output, the switch line
// included, sending no finished request again: the resume plans the same
// steps against what the run recorded, at tier M's prompt.
func TestResumeKeepsTierMStep(t *testing.T) {
	files := map[string]string{"app.py": manySinks(40)}
	const budget = "budget:\n  max_tokens: 200000\n"
	flags := []string{"--stability", "3"}
	whole := newCutModel(sqliVulnerable, "", 0)
	cfg := scanRepo(t, files, budget)
	wantCode, wantOut, _ := runScanWith(cutDeps(whole, calibrate.TierL), append([]string{"scan", "--config", cfg}, flags...)...)
	if !readNoteLine.MatchString(wantOut) {
		t.Fatalf("the run did not read at tier M's step:\n%s", wantOut)
	}
	for body := range whole.bodies {
		if strings.HasPrefix(body, "reader") && (!strings.Contains(body, tierMPromptMark) || strings.Contains(body, tierLPromptMark)) {
			t.Fatalf("a reader request is not tier M's: %.300s", body)
		}
	}
	cut := newCutModel(sqliVulnerable, "reader", 5)
	cfg = scanRepo(t, files, budget)
	if !runKilled(cutDeps(cut, calibrate.TierL), append([]string{"scan", "--config", cfg}, flags...)...) {
		t.Fatal("the scan was not cut")
	}
	rest := newCutModel(sqliVulnerable, "", 0)
	rest.bodies = cut.bodies
	code, out, errOut := runScanWith(cutDeps(rest, calibrate.TierL), append([]string{"resume", onlyRun(t), "--config", cfg}, flags...)...)
	checkDiscoverySplit(t, out, wantOut, false) // cut at the reader: discovery finished
	if code != wantCode || asIfSent(out) != wantOut {
		t.Fatalf("resume: exit %d, want %d\nstdout:\n%s\nwant:\n%s\nstderr: %s", code, wantCode, out, wantOut, errOut)
	}
	checkSentOnce(t, cut.bodies, len(whole.bodies), 1)
	// The resumed run's reports record the same read tier (#570).
	checkReportReadTier(t, "M")
}
