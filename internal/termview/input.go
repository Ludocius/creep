package termview

import "github.com/Ludocius/creep/internal/report"

// Verdict is everything the terminal summary (#809) says, as plain values.
type Verdict struct {
	Report *report.Report
	// Gaps holds, for each finding of Report, the reason ID why it was not
	// evaluated in full, "" for one that was or that was left out by design.
	Gaps []string
	// PartialSlice says one of Gaps is a verdict from part of a code path.
	PartialSlice bool
	// Why says an incomplete run's reason in words, Steps what to do about
	// it. Both print as they are, so a caller escapes what it did not write.
	Why   string
	Steps []string
	Gate  Gate
	// Code is the exit code the process returns, computed once and passed in,
	// so the printed code can never be derived differently from the returned
	// one.
	Code int
	// Lost says a report or baseline file could not be written or removed.
	Lost bool
	// Written are the report files of this run, JSONReport the JSON one, ""
	// when it is not among them.
	Written    []string
	JSONReport string
	ReadNote   string // how deep the reader read; escaped here
	// ReadClasses are the classes the model reads for; only an optional
	// scanner finds any other.
	ReadClasses map[string]bool
	Color       bool
	Width       int // the terminal's columns
}

// Gate is what the gate decided about the run.
type Gate struct {
	Nightly bool
	Rule    string // the gates.* values the findings were judged by, "" when every gate is off
	// Blocking holds the ID of every finding that trips a gate.
	Blocking map[string]bool
}

// passedWords says what passing means: nothing, when every gate is off.
func (g Gate) passedWords() string {
	switch {
	case g.Rule != "":
		return "no open finding at " + g.Rule
	case g.Nightly:
		return "the gate is off (gates.nightly and gates.pr are none), so no finding fails the scan"
	}
	return "the gate is off (gates.pr is none), so no finding fails the scan"
}
