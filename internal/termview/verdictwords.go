package termview

import (
	"fmt"
	"slices"
	"strings"

	"github.com/Ludocius/creep/internal/report"
)

// count is "1 file" or "3 files".
func count(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

func (v *verdictView) incompleteWords() string {
	gaps := 0
	for _, g := range v.Report.Coverage.NotEvaluated {
		if !g.Reason.ByDesign() {
			gaps++
		}
	}
	full := ""
	for i, f := range v.Report.Findings {
		if v.Gaps[i] == "" {
			continue
		}
		gaps++
		if f.Partial && f.Status != report.StatusNotEvaluated {
			full = " in full"
		}
	}
	if gaps == 0 {
		return v.Why
	}
	return fmt.Sprintf("%s not evaluated%s, %s", count(gaps, "item"), full, v.Why)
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

// lowRiskSkips counts the sinks left out by design.
func (v *verdictView) lowRiskSkips() int {
	n := 0
	for i, f := range v.Report.Findings {
		if f.Status == report.StatusNotEvaluated && v.Gaps[i] == "" {
			n++
		}
	}
	return n
}

// gaps lists what made the run incomplete, a file nobody could read first.
func (v *verdictView) gaps() {
	var unread, files, sinks []row
	reasons := map[string]int{}
	for _, g := range v.Report.Coverage.NotEvaluated {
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
	for i, f := range v.Report.Findings {
		if gap := v.Gaps[i]; gap != "" {
			reasons[gap]++
			sinks = append(sinks, row{path: Location(f), class: gap, id: f.ID})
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
		names[i] = fmt.Sprintf("%s %d", Escape(name), reasons[name])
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
func scannersOff(scanners []report.ScannerCoverage, readClasses map[string]bool) string {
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
