package cli

import (
	"fmt"
	"io"
	"math"
	"slices"
	"strings"

	"github.com/Ludocius/creep/internal/estimate"
	"github.com/Ludocius/creep/internal/exitcode"
	"github.com/Ludocius/creep/internal/report"
)

// verdictInput is everything the terminal summary (#809) says. code is the
// exit code the process returns, computed once by finish and passed in, so
// the printed code can never be derived differently from the returned one.
type verdictInput struct {
	rep      *report.Report
	gate     gateVerdict
	code     int
	lost     bool // a report or baseline file could not be written or removed
	written  []string
	readNote string
	limits   estimate.Limits
	color    bool
	width    int // the terminal's columns
}

// verdictView prints verdictInput: the verdict first, then what to look at,
// then what no scan covers. It only restates the report, so it sends
// nothing and decides nothing.
type verdictView struct {
	verdictInput
	textBlock
	open     []*report.Finding // the gate counts them; those that fail it first
	accepted []*report.Finding
	baseline []*report.Finding
}

// Rows printed per list before the rest are only counted, so the verdict
// stays on screen. With no report file to point at, every row prints.
const (
	maxOpenRows  = 20
	maxOtherRows = 10
)

func printVerdict(w io.Writer, in verdictInput) {
	v := &verdictView{verdictInput: in, textBlock: newTextBlock(in.color, in.width)}
	v.split()
	v.blank()
	if v.rep.Run.UnreliableModel {
		v.mark("Model", "UNRELIABLE", red, ": it failed calibration, so neither these findings nor missing ones are evidence")
	}
	v.scan()
	v.gateLine()
	v.findings()
	v.leftOut()
	v.openLists()
	v.suppressedLists()
	v.gaps()
	v.next()
	v.footer()
	_, _ = io.WriteString(w, v.b.String())
}

// split parts the findings a person must look at by what the gate does with
// them; discarded and not-evaluated ones are not findings.
func (v *verdictView) split() {
	var rest []*report.Finding
	for i := range v.rep.Findings {
		f := &v.rep.Findings[i]
		switch {
		case f.Status != report.StatusVerified && f.Status != report.StatusProbable:
		case f.Suppressed() && f.Suppression.Kind == report.SuppressAccepted:
			v.accepted = append(v.accepted, f)
		case f.Suppressed():
			v.baseline = append(v.baseline, f)
		case v.gate.blocking[f.ID]:
			v.open = append(v.open, f)
		default:
			rest = append(rest, f)
		}
	}
	v.open = append(v.open, rest...)
}

func (v *verdictView) scan() {
	if v.rep.Run.Incomplete {
		v.mark("Scan", "INCOMPLETE", red, ": "+incompleteWords(v.rep))
		return
	}
	scope := ""
	if v.rep.Incremental.On {
		scope = " for the --changed files only"
	}
	v.field("Scan", fmt.Sprintf("complete%s: %s, %s", scope,
		count(v.rep.Discovery.WholeFiles+v.rep.Discovery.CachedFiles, "file"), classWords(v.rep.Coverage.Classes)))
}

// gateLine follows the exit code alone, so "passed" prints only for the
// exit 0 the process returns.
func (v *verdictView) gateLine() {
	blocking := fmt.Sprintf("%s at %s", count(len(v.gate.blocking), "open finding"), v.gate.rule)
	failed := fmt.Sprintf("FAILED, exit %d", v.code)
	switch v.code {
	case exitcode.OK:
		v.mark("Gate", fmt.Sprintf("passed, exit %d", v.code), green, ": "+v.gate.passedWords())
	case exitcode.GateExceeded:
		v.mark("Gate", failed, red, ": "+blocking)
	case exitcode.Incomplete:
		text := ": an incomplete scan never passes CI"
		if v.gate.exceeded() {
			text += "; it also has " + blocking
		}
		v.mark("Gate", failed, red, text)
	default:
		v.mark("Gate", failed, red, ": no finding fails the gate, but a report or baseline file could not be written or removed")
	}
}

func (v *verdictView) findings() {
	parts := []string{v.openWords()}
	if n := len(v.accepted); n > 0 {
		until := v.accepted[0].Suppression.Expires
		for _, f := range v.accepted {
			until = min(until, f.Suppression.Expires)
		}
		text := count(n, "accepted risk") + " until " + until
		if n > 1 {
			text = count(n, "accepted risk") + ", the first until " + until
		}
		parts = append(parts, text)
	}
	if n := len(v.baseline); n > 0 {
		parts = append(parts, fmt.Sprintf("%d in the baseline", n))
	}
	v.field("Findings", strings.Join(parts, ", "))
	if b := v.rep.Baseline; b.Expired > 0 || b.Unmatched > 0 {
		v.field("Baseline", fmt.Sprintf("%d expired and suppress nothing, %d matched no finding of this run (not read as fixed)", b.Expired, b.Unmatched))
	}
}

func (v *verdictView) openWords() string {
	if len(v.open) == 0 {
		if v.rep.Run.Incomplete {
			return "none open in the part that was scanned"
		}
		return "none open"
	}
	text := fmt.Sprintf("%d open", len(v.open))
	var notes []string
	add := func(what string, is func(*report.Finding) bool) {
		n := 0
		for _, f := range v.open {
			if is(f) {
				n++
			}
		}
		if n > 0 {
			notes = append(notes, fmt.Sprintf("%d %s", n, what))
		}
	}
	add("verified", func(f *report.Finding) bool { return f.Status == report.StatusVerified })
	add("from a partial slice", func(f *report.Finding) bool { return f.Partial })
	add("not found in every --stability run", func(f *report.Finding) bool { return f.Stability != nil && f.Stability.Unstable })
	if len(notes) > 0 {
		text += " (" + strings.Join(notes, ", ") + ")"
	}
	return text
}

// leftOut counts what the scan left out on purpose, and prints the notes
// that change how the result reads. It is never a reason to fail.
func (v *verdictView) leftOut() {
	gaps := v.rep.Coverage.NotEvaluated
	if files := report.ByDesignSummary(gaps); files != "" {
		if report.VendorTreesText(gaps) != "" {
			files += "; a vendor_tree directory counts once, whatever it holds"
		}
		v.field("Skipped", files+"; "+v.skippedListed())
	}
	if n := lowRiskSkips(v.rep.Findings); n > 0 {
		v.field("Skipped", fmt.Sprintf("%s rated low risk, by design at tier S; %s", count(n, "sink"), v.listed()))
	}
	if text := v.rep.Incremental.Text(gaps); text != "" {
		v.field("Changed", strings.TrimPrefix(text, "incremental scan (--changed): "))
	}
	for _, s := range v.rep.Coverage.Scanners {
		if text := scannerWords(s); text != "" {
			v.field("Scanner", text)
		}
	}
	switch text := v.rep.Verification.Text(); {
	case text != "":
		v.field("Sandbox", text)
	case v.gate.nightly:
		v.field("Sandbox", "verification did not run (sandbox.enabled is false); findings stay probable")
	}
	for _, note := range []string{v.rep.Coverage.VendorNotProven.Text(), visibleText(v.readNote)} {
		if note != "" {
			v.field("Note", note)
		}
	}
}

// listed says where every entry a count stands for can be read.
func (v *verdictView) listed() string {
	if len(v.written) == 0 {
		return "no report file lists them"
	}
	return "listed in the report"
}

// skippedListed is listed for the files left out by design: only the JSON
// report lists the unchanged ones, the others count them (#828).
func (v *verdictView) skippedListed() string {
	_, unchanged := report.SplitUnchanged(v.rep.Coverage.NotEvaluated)
	switch {
	case unchanged == 0 || len(v.written) == 0:
		return v.listed()
	case slices.Contains(v.written, stateDir+"/"+reportNames["json"]):
		return "listed in " + reportNames["json"]
	}
	return "unchanged files are only counted in the report"
}

// openLists prints one list per kind of evidence, so a verified finding, a
// model's judgment and a scanner's match are never read as the same thing.
func (v *verdictView) openLists() {
	proof := "nothing was run to prove it"
	if v.rep.Verification.Status != report.VerificationOff {
		proof = "no proof of concept confirmed it"
	}
	probable := func(byModel bool) func(*report.Finding) bool {
		return func(f *report.Finding) bool {
			return f.Status == report.StatusProbable && readClasses[f.Class] == byModel
		}
	}
	mixed := v.gate.exceeded() && len(v.gate.blocking) < len(v.open)
	for _, k := range []struct {
		text string
		in   func(*report.Finding) bool
	}{
		{"verified: a proof of concept ran in the sandbox and exploited it", func(f *report.Finding) bool { return f.Status == report.StatusVerified }},
		{"probable: the model traced input to a sink; " + proof, probable(true)},
		{"probable: an optional scanner matched it; " + proof, probable(false)},
	} {
		var rows []row
		total, limit := 0, v.limit(maxOpenRows)
		for _, f := range v.open {
			if !k.in(f) {
				continue
			}
			if total++; total > limit {
				continue
			}
			r := findingRow(f)
			r.color = red
			if mixed && v.gate.blocking[f.ID] {
				r.notes = append([]string{"fails the gate"}, r.notes...)
			}
			rows = append(rows, r)
		}
		v.list("Open findings ("+k.text+")", rows, total)
	}
}

func (v *verdictView) suppressedLists() {
	for _, l := range []struct {
		head     string
		findings []*report.Finding
	}{
		{"Accepted risks (listed, not counted by the gate)", v.accepted},
		{"In the baseline (listed, not counted by the gate)", v.baseline},
	} {
		rows := make([]row, min(len(l.findings), v.limit(maxOtherRows)))
		for i := range rows {
			f := l.findings[i]
			rows[i] = findingRow(f)
			var notes []string
			if f.Status == report.StatusVerified {
				notes = append(notes, "verified")
			}
			if len(l.findings) > 1 || f.Suppression.Kind != report.SuppressAccepted {
				notes = append(notes, "until "+f.Suppression.Expires)
			}
			if f.Suppression.Reason != "" {
				notes = append(notes, visibleText(f.Suppression.Reason))
			}
			rows[i].notes = append(notes, rows[i].notes...)
		}
		v.list(l.head, rows, len(l.findings))
	}
}

func findingRow(f *report.Finding) row {
	r := row{path: location(*f), class: f.Class, id: f.ID}
	if f.Partial {
		r.notes = append(r.notes, "partial slice")
	}
	for _, note := range []string{f.PoC.Text(), f.Stability.Text()} {
		if note != "" {
			r.notes = append(r.notes, note)
		}
	}
	if f.UnreliableModel {
		r.notes = append(r.notes, report.LabelUnreliableModel)
	}
	return r
}

// limit is how many rows of a list print: all of them when no report file
// holds the rest.
func (v *verdictView) limit(rows int) int {
	if len(v.written) == 0 {
		return math.MaxInt
	}
	return rows
}

// list prints a heading and its rows, then how many of total are not shown.
func (v *verdictView) list(head string, rows []row, total int) {
	if total == 0 {
		return
	}
	v.blank()
	v.indented(0, head)
	v.rows(rows)
	if more := total - len(rows); more > 0 {
		v.line(fmt.Sprintf("  and %d more, %s", more, v.listed()))
	}
}

// next names what to do about each reason the result is not final.
func (v *verdictView) next() {
	var steps []string
	switch {
	case v.rep.Run.UnreliableModel:
		steps = append(steps, "pick a model that passes calibration (creep doctor), then scan again")
	case len(v.open) > 0 && slices.Contains(v.written, stateDir+"/"+reportNames["json"]):
		steps = append(steps, "creep why "+v.open[0].ID)
	case len(v.open) > 0:
		steps = append(steps, "look at the first finding (creep why needs json in report.formats)")
	}
	if v.rep.Run.Incomplete {
		steps = append(steps, incompleteSteps(v.rep.Run.Reason, v.limits)...)
	}
	if v.lost {
		steps = append(steps, "fix the file error printed on stderr, then scan again")
	}
	if len(steps) == 0 {
		steps = []string{"no open finding to fix"}
	}
	v.blank()
	label := "Next"
	for _, s := range steps {
		v.field(label, s)
		label = ""
	}
}

// footer is what no scan covers, then the report files.
func (v *verdictView) footer() {
	v.blank()
	text := "No scan proves code safe. Outside creep's scope: XSS, CSRF, missing authentication and others"
	if len(v.written) > 0 {
		text += ", listed in the report"
	}
	text += "."
	if off := scannersOff(v.rep.Coverage.Scanners); off != "" {
		text += " Optional scanners are off: " + off + "."
	}
	v.indented(0, text)
	if len(v.written) == 0 {
		v.field("Details", "no report file was written; piped output (creep scan | more) is the full text")
		return
	}
	details := strings.Join(v.written, "  ")
	if labelWidth+columns(details) > v.textBlock.width {
		v.field("Details", details)
		return
	}
	v.line(pad("Details", labelWidth) + details)
}
