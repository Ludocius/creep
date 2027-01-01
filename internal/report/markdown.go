package report

import (
	"bufio"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
)

// WriteMarkdown writes r as a human report: run status, findings, coverage
// by class with the 95% interval, not-evaluated files and data handling.
// Every string from the repository or egress.log is a code span (codeSpan).
func WriteMarkdown(w io.Writer, r *Report) error {
	bw := bufio.NewWriter(w)
	fmt.Fprintf(bw, "# creep report\n\n%s %s (commit %s) · report schema %d\n\n",
		r.Tool.Name, codeSpan(r.Tool.Version), codeSpan(r.Tool.Commit), r.SchemaVersion)
	writeRunStatus(bw, r.Run, ShownAs(r.Coverage.NotEvaluated))
	writeIncremental(bw, r.Incremental.Text(r.Coverage.NotEvaluated))
	writeFindings(bw, r.Findings)
	writeNeedsReview(bw, r.Findings)
	writeSuppressions(bw, r.Baseline, r.Findings)
	writeClasses(bw, r.Coverage.Classes)
	writeNotLookedFor(bw)
	writeByDesign(bw, r.Coverage.NotEvaluated)
	writeVendorSkipped(bw, r.Coverage.VendorSkipped)
	if v := VendorTreesText(r.Coverage.NotEvaluated); v != "" {
		fmt.Fprintf(bw, "%s; each is listed under Not evaluated.\n\n", v)
	}
	if v := r.Coverage.VendorNotProven.Text(); v != "" {
		fmt.Fprintf(bw, "**%s**\n\n", v)
	}
	writeNotEvaluated(bw, r.Coverage.NotEvaluated)
	writeDiscovery(bw, r.Discovery)
	writeScanners(bw, r.Coverage.Scanners)
	writeVerification(bw, r.Verification)
	writeDataHandling(bw, r.DataHandling, r.Discovery)
	if err := bw.Flush(); err != nil {
		return fmt.Errorf("write Markdown report: %w", err)
	}
	return nil
}

func writeRunStatus(w io.Writer, run RunInfo, shown string) {
	if run.UnreliableModel {
		fmt.Fprint(w, "> **"+UnreliableModelNote+"**\n\n")
	}
	if line := run.line(codeSpan); line != "" {
		fmt.Fprint(w, line+"\n\n")
	}
	if !run.Incomplete {
		fmt.Fprintf(w, "**Run complete.** Every planned step and file was evaluated, except the files %s under Not evaluated.\n\n", shown)
		return
	}
	fmt.Fprintf(w, "> **INCOMPLETE RUN** (reason %s): not everything was evaluated. This is not a clean result, whatever the findings below say.\n\n",
		codeSpan(run.Reason))
}

func writeFindings(w io.Writer, findings []Finding) {
	fmt.Fprint(w, "## Findings\n\n")
	if len(findings) == 0 {
		fmt.Fprint(w, "No findings. This says nothing about what was not evaluated; read the coverage below.\n\n")
		return
	}
	fmt.Fprint(w, "| ID | Class | Status | Location | Notes |\n|---|---|---|---|---|\n")
	for _, f := range findings {
		loc := f.Path
		if f.Line > 0 {
			loc = fmt.Sprintf("%s:%d", f.Path, f.Line)
		}
		fmt.Fprintf(w, "| %s | %s | %s | %s | %s |\n", codeSpan(f.ID), codeSpan(f.Class), statusText(string(f.Status)), codeSpan(loc), findingNotes(f))
	}
	fmt.Fprintf(w, "\nRun `creep why <id>` for the evidence behind a finding.\n\n")
}

func writeClasses(w io.Writer, classes []ClassCoverage) {
	fmt.Fprint(w, "## Coverage by class\n\n")
	if len(classes) == 0 {
		fmt.Fprint(w, "No class was evaluated.\n\n")
		return
	}
	fmt.Fprint(w, "| Class | Status | Calibration detected / tasks | Recall 95% CI |\n|---|---|---|---|\n")
	for _, c := range classes {
		fmt.Fprintf(w, "| %s | %s | %d / %d | %.3f – %.3f |\n",
			codeSpan(c.Class), statusText(string(c.Status)), c.Detected, c.Tasks, c.CILow, c.CIHigh)
	}
	// A fixed sentence, not the report's field, so a report read back says it too.
	fmt.Fprintf(w, "\nThe %s.\n\n", CalibrationScopeNote)
}

// writeNotLookedFor lists, under the class table, the classes no scan
// looks for, so a covered table never reads as covering them (#365). It
// reads the fixed list, not the report, so a report read back lists them too.
func writeNotLookedFor(w io.Writer) {
	fmt.Fprint(w, "## Not looked for\n\ncreep does not look for these classes in any language, so this report says nothing about them:\n\n")
	for _, c := range notLookedFor {
		fmt.Fprintf(w, "- %s (%s, %s)\n", c.Label, codeSpan(c.Class), c.CWE)
	}
	fmt.Fprint(w, "\n")
}

// writeByDesign says, under the class table, which files no class covers
// although the run is complete: those left out by design (#213).
func writeByDesign(w io.Writer, files []NotEvaluated) {
	summary := ByDesignSummary(files)
	if summary == "" {
		return
	}
	fmt.Fprintf(w, "**No class covers the %s**, %s under Not evaluated.\n\n", summary, ShownAs(files))
}

// writeVendorSkipped states how much the vendor rule left unread (R9).
func writeVendorSkipped(w io.Writer, v *VendorSkipped) {
	if v == nil {
		return
	}
	fmt.Fprintf(w, "%s; each is listed under Not evaluated.\n\n", v.Text())
}

// writeNotEvaluated lists the files not evaluated in full, and counts the
// unchanged ones on one line (#828).
func writeNotEvaluated(w io.Writer, files []NotEvaluated) {
	fmt.Fprint(w, "## Not evaluated\n\n")
	if len(files) == 0 {
		fmt.Fprint(w, "Every file was evaluated.\n\n")
		return
	}
	fmt.Fprintf(w, "%s\n\n", notEvaluatedSentence(files))
	listed, unchanged := SplitUnchanged(files)
	if len(listed) > 0 {
		fmt.Fprint(w, "| File | Reason |\n|---|---|\n")
		for _, n := range listed {
			fmt.Fprintf(w, "| %s | %s |\n", codeSpan(n.Path), statusText(string(n.Reason)))
		}
		fmt.Fprint(w, "\n")
	}
	if note := unchangedNote(unchanged); note != "" {
		fmt.Fprintf(w, "%s.\n\n", note)
	}
}

func writeScanners(w io.Writer, scanners []ScannerCoverage) {
	if len(scanners) == 0 {
		return
	}
	fmt.Fprint(w, "## Optional scanners\n\nOnly a scanner marked evaluated ran offline and evaluated its classes; for every other status they were not evaluated through it.\n\n")
	fmt.Fprint(w, "| Scanner | Status | Classes |\n|---|---|---|\n")
	for _, s := range scanners {
		status := statusText(string(s.Status))
		if note := s.SkipNote(); note != "" {
			status += "; " + note
		}
		fmt.Fprintf(w, "| %s | %s | %s |\n", codeSpan(s.Name), status, codeList(s.Classes))
	}
	fmt.Fprint(w, "\n")
}

func writeDataHandling(w io.Writer, d DataHandling, disc Discovery) {
	fmt.Fprint(w, "## Data handling\n\n")
	fmt.Fprint(w, wholeFilesLine(disc))
	if d.Requests == 0 {
		fmt.Fprint(w, "No data left the machine: `egress.log` records no request.\n")
		return
	}
	fmt.Fprintf(w, "%d requests, %d bytes after redaction, sent to %d endpoints (from `egress.log`; each payload is in `payloads/`).\n\n",
		d.Requests, d.Bytes, len(d.Endpoints))
	fmt.Fprint(w, "| Endpoint | Models | Requests | Bytes | Tokens in / out | Outcomes |\n|---|---|---|---|---|---|\n")
	for _, ep := range d.Endpoints {
		fmt.Fprintf(w, "| %s | %s | %d | %d | %s | %s |\n", codeSpan(ep.Endpoint), codeList(ep.Models),
			ep.Requests, ep.Bytes, ep.TokenCounts(), countList(ep.Outcomes))
	}
	if d.TokensEstimated() {
		fmt.Fprintf(w, "\n%s\n", estimatedTokensNote)
	}
	fmt.Fprintf(w, "\nRedacted before sending: %s.\n", countList(d.Redactions))
}

// findingNotes is findingNoteList as Markdown code spans.
func findingNotes(f Finding) string {
	notes := findingNoteList(f)
	for i, n := range notes {
		notes[i] = codeSpan(n)
	}
	return strings.Join(notes, ", ")
}

// findingNoteList says why a finding was not decided, that its verdict came
// from a cut slice, how many PoC runs verified it, or how many stability
// runs saw it: IDs and numbers, never repository text.
func findingNoteList(f Finding) []string {
	var notes []string
	if f.Reason != "" {
		notes = append(notes, strings.ReplaceAll(f.Reason, "_", " "))
	}
	if f.FileRole != "" {
		notes = append(notes, f.FileRole+" file")
	}
	if f.Partial {
		notes = append(notes, "partial slice")
	}
	if rate := f.PoC.Text(); rate != "" {
		notes = append(notes, rate)
	}
	if f.Stability != nil {
		notes = append(notes, f.Stability.Text())
	}
	if f.Suppression != nil {
		notes = append(notes, fmt.Sprintf("suppressed: %s until %s", f.Suppression.Kind, f.Suppression.Expires))
	}
	if f.UnreliableModel {
		notes = append(notes, LabelUnreliableModel)
	}
	return notes
}

// statusText prints a closed-enum value; underscores read as spaces.
func statusText(s string) string { return codeSpan(strings.ReplaceAll(s, "_", " ")) }

func codeList(items []string) string {
	if len(items) == 0 {
		return "none"
	}
	out := make([]string, len(items))
	for i, s := range items {
		out[i] = codeSpan(s)
	}
	return strings.Join(out, ", ")
}

// countList prints label counts sorted by label.
func countList(m map[string]int64) string {
	if len(m) == 0 {
		return "none"
	}
	out := make([]string, 0, len(m))
	for _, k := range slices.Sorted(maps.Keys(m)) {
		out = append(out, fmt.Sprintf("%s %d", codeSpan(k), m[k]))
	}
	return strings.Join(out, ", ")
}
