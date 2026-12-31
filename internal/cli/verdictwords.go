package cli

import (
	"fmt"
	"slices"
	"strings"

	"github.com/Ludocius/creep/internal/config"
	"github.com/Ludocius/creep/internal/estimate"
	"github.com/Ludocius/creep/internal/report"
)

// count is "1 file" or "3 files".
func count(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

// reasonWords says an incomplete run's reason in plain words; a reason
// missing here prints as its ID.
var reasonWords = map[string]string{
	reasonPlanBudget:                "the budget ran out",
	reasonStepCap:                   "the tier's step limit was reached",
	reasonPlannerRejected:           "the scan plan was refused",
	reasonPartialSlice:              "the model saw only part of a code path",
	reasonScannerFailed:             "an enabled scanner failed",
	report.ReasonInconclusive:       "the model could not decide",
	report.ReasonInvalidOutput:      "the model gave an unusable answer",
	string(report.SkipReadFailed):   "a file could not be read",
	string(report.SkipTooLarge):     "a file is too large to send",
	string(report.SkipRedactFailed): "a file could not be redacted",
	string(report.SkipRunFull):      "redaction reached its limit for one run",
	string(report.SkipSendFailed):   "a model request failed",
	string(report.SkipNotRegular):   "a link or special file was not opened",
	string(report.SkipParseFailed):  "the model gave an unusable discovery answer",
}

func reasonText(reason string) string {
	if words, ok := reasonWords[reason]; ok {
		return words
	}
	return "reason " + escapeControl(reason)
}

// stopWords is reasonText as the end of the progress trail says it.
func stopWords(reason string) string { return strings.TrimPrefix(reasonText(reason), "the ") }

func incompleteWords(rep *report.Report) string {
	why := reasonText(rep.Run.Reason)
	gaps, _ := gapCounts(rep)
	if gaps == 0 {
		return why
	}
	full := ""
	if slices.ContainsFunc(rep.Findings, func(f report.Finding) bool { return findingGap(f) == reasonPartialSlice }) {
		full = " in full"
	}
	return fmt.Sprintf("%s not evaluated%s, %s", count(gaps, "item"), full, why)
}

// classWords claims every kind of flaw only when every class was covered.
func classWords(classes []report.ClassCoverage) string {
	covered := 0
	for _, c := range classes {
		if c.Status == report.ClassCovered {
			covered++
		}
	}
	if covered > 0 && covered == len(classes) {
		return "every kind of flaw creep looks for"
	}
	return fmt.Sprintf("%d of the %d kinds of flaw creep looks for", covered, len(classes))
}

// incompleteSteps is incompleteHint cut to what to do, then the limits the
// run had and, when creep.yaml lowered one, why raising it elsewhere fails.
func incompleteSteps(reason string, l estimate.Limits) []string {
	switch reason {
	case reasonPlanBudget:
		steps := []string{
			"raise the budget, then scan again; creep estimate prints the values",
			fmt.Sprintf("(it was %s %d, %s %d, %s %d; set it in ~/.creep/config.yaml or the policy)",
				config.KeyMaxCalls, l.MaxCalls, config.KeyMaxTokens, l.MaxTokens, config.KeyMaxSeconds, l.MaxSeconds),
		}
		if note := l.ProjectNote([]string{config.KeyMaxCalls, config.KeyMaxTokens, config.KeyMaxSeconds}); note != "" {
			steps = append(steps, note)
		}
		return steps
	case reasonStepCap:
		return []string{incompleteHint(reason, l)}
	}
	return []string{"fix what stopped those items, then scan again"}
}

func lowRiskSkips(findings []report.Finding) int {
	n := 0
	for _, f := range findings {
		if f.Status == report.StatusNotEvaluated && findingGap(f) == "" {
			n++
		}
	}
	return n
}

// gaps lists what made the run incomplete, a file nobody could read first.
func (v *verdictView) gaps() {
	var unread, files, sinks []row
	reasons := map[string]int{}
	for _, g := range v.rep.Coverage.NotEvaluated {
		if g.Reason.ByDesign() {
			continue
		}
		reasons[string(g.Reason)]++
		r := row{path: g.Path, class: string(g.Reason)}
		if g.Reason == report.SkipReadFailed {
			unread = append(unread, r)
		} else {
			files = append(files, r)
		}
	}
	for i := range v.rep.Findings {
		f := v.rep.Findings[i]
		if gap := findingGap(f); gap != "" {
			reasons[gap]++
			sinks = append(sinks, row{path: location(f), class: gap, id: f.ID})
		}
	}
	if len(reasons) == 0 {
		return
	}
	rows := slices.Concat(unread, files, sinks)
	v.list("Not evaluated in full ("+gapReasons(reasons)+")", rows[:min(len(rows), v.limit(maxOtherRows))], len(rows))
	if len(unread) > 0 {
		v.indented(rowIndent, "a read_failed path may be a whole directory the walk could not read")
	}
}

func gapReasons(reasons map[string]int) string {
	names := make([]string, 0, len(reasons))
	for name := range reasons {
		names = append(names, name)
	}
	slices.Sort(names)
	for i, name := range names {
		names[i] = fmt.Sprintf("%s %d", escapeControl(name), reasons[name])
	}
	return strings.Join(names, ", ")
}

// scannerClassWords names the classes only an optional scanner covers.
var scannerClassWords = map[string]string{
	"hardcoded_secret": "secrets", "vulnerable_dependency": "vulnerable dependencies",
	"xss": "XSS", "weak_crypto": "weak cryptography",
}

func scannerClassText(classes []string) string {
	words := make([]string, len(classes))
	for i, c := range classes {
		words[i] = c
		if word, ok := scannerClassWords[c]; ok {
			words[i] = word
		}
	}
	return strings.Join(words, ", ")
}

// scannersOff names what the scanners that are off would add: not a class
// creep's own reader covers, nor one no scan looks for, which the sentence
// before it is about (semgrep's, which creep never runs).
func scannersOff(scanners []report.ScannerCoverage) string {
	elsewhere := map[string]bool{}
	for _, c := range report.NotLookedForClasses() {
		elsewhere[c.Class] = true
	}
	var off []string
	for _, s := range scanners {
		if s.Status != report.ScannerNotEnabled {
			continue
		}
		for _, c := range s.Classes {
			if !readClasses[c] && !elsewhere[c] {
				off = append(off, c)
			}
		}
	}
	return scannerClassText(off)
}

// scannerWords is the line of a scanner the user enabled; "" for one that
// is off, which scannersOff counts.
func scannerWords(s report.ScannerCoverage) string {
	why := "failed"
	switch s.Status {
	case report.ScannerNotEnabled:
		return ""
	case report.ScannerEvaluated:
		text := fmt.Sprintf("%s ran: %s", s.Name, scannerClassText(s.Classes))
		if note := s.SkipNote(); note != "" {
			text += "; " + note
		}
		return text
	case report.ScannerMissing:
		why = "is not on PATH"
	case report.ScannerRefused:
		why = "was refused: its program is inside the repository or the current directory"
	case report.ScannerNotRun:
		why = "was not run: creep has no offline way to run it"
	}
	return fmt.Sprintf("%s is enabled but %s; not evaluated: %s", s.Name, why, scannerClassText(s.Classes))
}
