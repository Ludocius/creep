package report

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

// The builders below mirror Markdown's sections (markdown.go) in plain
// text; only the page template turns them into markup.

func (s htmlSection) empty() bool {
	return s.Heading == "" && len(s.Before) == 0 && s.Table == nil && len(s.Items) == 0 && len(s.After) == 0
}

func code(s string) htmlCell { return htmlCell{Text: s, Code: true} }

func enumCell(s string) htmlCell { return code(strings.ReplaceAll(s, "_", " ")) }

func htmlRunSection(r *Report) htmlSection {
	var s htmlSection
	if r.Run.UnreliableModel {
		s.Before = append(s.Before, htmlPara{Text: UnreliableModelNote, Strong: true})
	}
	if text := r.Run.Text(); text != "" {
		s.Before = append(s.Before, htmlPara{Text: text})
	}
	if r.Run.Incomplete {
		s.Before = append(s.Before, htmlPara{Strong: true, Text: fmt.Sprintf("INCOMPLETE RUN (reason %s): not everything was evaluated. "+
			"This is not a clean result, whatever the findings below say.", r.Run.Reason)})
	} else {
		s.Before = append(s.Before, htmlPara{Text: "Run complete. Every planned step and file was evaluated, except the files " +
			ShownAs(r.Coverage.NotEvaluated) + " under Not evaluated."})
	}
	if text := r.Incremental.Text(r.Coverage.NotEvaluated); text != "" {
		s.Before = append(s.Before, htmlPara{Text: "Incremental scan. " + text + ".", Strong: true})
	}
	return s
}

func htmlFindingsSection(findings []Finding) htmlSection {
	s := htmlSection{Heading: "Findings"}
	if len(findings) == 0 {
		s.Before = []htmlPara{{Text: "No findings. This says nothing about what was not evaluated; read the coverage below."}}
		return s
	}
	t := &htmlTable{Head: []string{"ID", "Class", "Status", "Location", "Notes"}}
	for _, f := range findings {
		notes := htmlCell{Text: strings.Join(findingNoteList(f), ", ")}
		t.Rows = append(t.Rows, []htmlCell{code(f.ID), code(f.Class), enumCell(string(f.Status)), code(locationText(f)), notes})
	}
	s.Table = t
	s.After = []htmlPara{{Text: "Run creep why <id> for the evidence behind a finding."}}
	return s
}

func htmlSuppressedSection(b BaselineUse, findings []Finding) htmlSection {
	if !b.On {
		return htmlSection{}
	}
	s := htmlSection{Heading: "Suppressed", Before: []htmlPara{{Text: b.Text(findings) + ".", Strong: true}}}
	if countSuppressed(findings).all() == 0 {
		return s
	}
	s.Table = &htmlTable{Head: []string{"ID", "Class", "Location", "Kind", "Expires", "Reason"}}
	for _, f := range findings {
		if sup := f.Suppression; sup != nil {
			reason := htmlCell{Text: "none"}
			if sup.Reason != "" {
				reason = code(sup.Reason)
			}
			s.Table.Rows = append(s.Table.Rows, []htmlCell{code(f.ID), code(f.Class), code(locationText(f)),
				enumCell(string(sup.Kind)), code(sup.Expires), reason})
		}
	}
	return s
}

func htmlClassesSection(classes []ClassCoverage) htmlSection {
	s := htmlSection{Heading: "Coverage by class"}
	if len(classes) == 0 {
		s.Before = []htmlPara{{Text: "No class was evaluated."}}
		return s
	}
	s.Table = &htmlTable{Head: []string{"Class", "Status", "Calibration detected / tasks", "Recall 95% CI"}}
	for _, c := range classes {
		s.Table.Rows = append(s.Table.Rows, []htmlCell{code(c.Class), enumCell(string(c.Status)),
			{Text: fmt.Sprintf("%d / %d", c.Detected, c.Tasks)}, {Text: fmt.Sprintf("%.3f – %.3f", c.CILow, c.CIHigh)}})
	}
	s.After = []htmlPara{{Text: "The " + CalibrationScopeNote + "."}}
	return s
}

func htmlNotLookedForSection() htmlSection {
	s := htmlSection{Heading: "Not looked for",
		Before: []htmlPara{{Text: "creep does not look for these classes in any language, so this report says nothing about them:"}}}
	for _, c := range notLookedFor {
		s.Items = append(s.Items, fmt.Sprintf("%s (%s, %s)", c.Label, c.Class, c.CWE))
	}
	return s
}

// htmlNotEvaluatedSection lists the files not evaluated in full and counts
// the unchanged ones on one line (#828), after the by-design, vendor and vendor-not-proven lines Markdown prints above it.
func htmlNotEvaluatedSection(c Coverage) htmlSection {
	s := htmlSection{Heading: "Not evaluated", Before: htmlCoverageNotes(c)}
	files := c.NotEvaluated
	if len(files) == 0 {
		s.Before = append(s.Before, htmlPara{Text: "Every file was evaluated."})
		return s
	}
	s.Before = append(s.Before, htmlPara{Text: notEvaluatedSentence(files)})
	listed, unchanged := SplitUnchanged(files)
	if len(listed) > 0 {
		s.Table = &htmlTable{Head: []string{"File", "Reason"}}
	}
	for _, n := range listed {
		s.Table.Rows = append(s.Table.Rows, []htmlCell{code(n.Path), enumCell(string(n.Reason))})
	}
	if note := unchangedNote(unchanged); note != "" {
		s.After = []htmlPara{{Text: note + "."}}
	}
	return s
}

func htmlCoverageNotes(c Coverage) []htmlPara {
	var notes []htmlPara
	if summary := ByDesignSummary(c.NotEvaluated); summary != "" {
		notes = append(notes, htmlPara{Text: "No class covers the " + summary + ", " + ShownAs(c.NotEvaluated) + " under Not evaluated.", Strong: true})
	}
	if c.VendorSkipped != nil {
		notes = append(notes, htmlPara{Text: c.VendorSkipped.Text() + "; each is listed under Not evaluated."})
	}
	if v := VendorTreesText(c.NotEvaluated); v != "" {
		notes = append(notes, htmlPara{Text: v + "; each is listed under Not evaluated."})
	}
	if v := c.VendorNotProven.Text(); v != "" {
		notes = append(notes, htmlPara{Text: v, Strong: true})
	}
	return notes
}

func htmlDiscoverySection(d Discovery) htmlSection {
	if len(d.Inventory) == 0 && len(d.Batches) == 0 {
		return htmlSection{}
	}
	s := htmlSection{Heading: "Inventory"}
	if len(d.Inventory) > 0 {
		parts := make([]string, len(d.Inventory))
		for i, c := range d.Inventory {
			parts[i] = fmt.Sprintf("%s %s %d", c.Kind, c.ID, c.Files)
		}
		s.Before = []htmlPara{{Text: "Files found: " + strings.Join(parts, ", ") + "."}}
	}
	for _, b := range d.Batches {
		s.Items = append(s.Items, b.Text())
	}
	return s
}

func htmlScannersSection(scanners []ScannerCoverage) htmlSection {
	if len(scanners) == 0 {
		return htmlSection{}
	}
	s := htmlSection{Heading: "Optional scanners", Before: []htmlPara{{Text: "Only a scanner marked evaluated ran offline and evaluated its classes; " +
		"for every other status they were not evaluated through it."}}}
	s.Table = &htmlTable{Head: []string{"Scanner", "Status", "Classes"}}
	for _, sc := range scanners {
		status := strings.ReplaceAll(string(sc.Status), "_", " ")
		if note := sc.SkipNote(); note != "" {
			status += "; " + note
		}
		s.Table.Rows = append(s.Table.Rows, []htmlCell{code(sc.Name), code(status), code(htmlList(sc.Classes))})
	}
	return s
}

func htmlVerificationSection(v Verification) htmlSection {
	text := v.Text()
	if text == "" {
		return htmlSection{}
	}
	strong := v.Status == VerificationUnavailable
	return htmlSection{Heading: "Verification", Before: []htmlPara{{Text: strings.ToUpper(text[:1]) + text[1:] + ".", Strong: strong}}}
}

func htmlDataHandlingSection(d DataHandling, disc Discovery) htmlSection {
	s := htmlSection{Heading: "Data handling"}
	if line := strings.TrimSpace(wholeFilesLine(disc)); line != "" {
		s.Before = append(s.Before, htmlPara{Text: line})
	}
	if d.Requests == 0 {
		s.Before = append(s.Before, htmlPara{Text: "No data left the machine: egress.log records no request."})
		return s
	}
	s.Before = append(s.Before, htmlPara{Text: fmt.Sprintf("%d requests, %d bytes after redaction, sent to %d endpoints "+
		"(from egress.log; each payload is in payloads/).", d.Requests, d.Bytes, len(d.Endpoints))})
	s.Table = &htmlTable{Head: []string{"Endpoint", "Models", "Requests", "Bytes", "Tokens in / out", "Outcomes"}}
	for _, ep := range d.Endpoints {
		s.Table.Rows = append(s.Table.Rows, []htmlCell{code(ep.Endpoint), code(htmlList(ep.Models)),
			{Text: fmt.Sprint(ep.Requests)}, {Text: fmt.Sprint(ep.Bytes)},
			{Text: ep.TokenCounts()}, {Text: htmlCounts(ep.Outcomes)}})
	}
	if d.TokensEstimated() {
		s.After = append(s.After, htmlPara{Text: estimatedTokensNote})
	}
	s.After = append(s.After, htmlPara{Text: "Redacted before sending: " + htmlCounts(d.Redactions) + "."})
	return s
}

func htmlList(items []string) string {
	if len(items) == 0 {
		return "none"
	}
	return strings.Join(items, ", ")
}

// htmlCounts prints label counts sorted by label.
func htmlCounts(m map[string]int64) string {
	if len(m) == 0 {
		return "none"
	}
	out := make([]string, 0, len(m))
	for _, k := range slices.Sorted(maps.Keys(m)) {
		out = append(out, fmt.Sprintf("%s %d", k, m[k]))
	}
	return strings.Join(out, ", ")
}
