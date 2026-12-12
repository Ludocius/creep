package reader

import (
	"errors"
	"fmt"
)

// HypothesisID names the planner's hypothesis a verdict answers. The
// planner assigns it; reader only echoes it back.
type HypothesisID uint32

// Verdict is the planner-facing verdict. The zero value is not a verdict,
// so a Signal that was never filled in is never read as one.
type Verdict uint8

const (
	VerdictInconclusive Verdict = iota + 1
	VerdictNotVulnerable
	VerdictVulnerable
)

// LineRange is an inclusive range of file line numbers.
type LineRange struct {
	Start uint32
	End   uint32
}

// Signal is the only reader output the planner may receive. It holds IDs,
// enums and numbers and nothing that can carry text (invariant 3);
// signal_test.go fails the build if that changes. The caller copies it
// into the planner's own type, since planner may not import reader.
type Signal struct {
	Hypothesis HypothesisID
	Verdict    Verdict
	Confidence uint8 // 0-100
	Evidence   []LineRange
	// Partial is Slice.Partial: the verdict was reached on a slice that
	// left lines out, so it is partial coverage, never a clean result.
	Partial bool
}

// ErrEvidence means an answer cites a line the model was not shown.
var ErrEvidence = errors.New("reader: evidence outside the lines shown")

// Project turns a validated answer about hypothesis h into a Signal. shown
// lists the line ranges the user turn contained, in ascending order, as
// Slicer.Build gives them. Both ends of every evidence range must be shown
// lines. A range that spans lines the slice skipped is cut to the shown
// lines inside it, so a Signal never cites a line the model did not see:
// models read a slice's numbered lines as one block and cite 65-68 when 67
// was skipped, and refusing that answer cost the verdict (#480). a must
// have passed Validate, which models.Complete runs; Project checks it again
// so a caller cannot skip it.
func Project(h HypothesisID, a Answer, shown []LineRange) (Signal, error) {
	if err := a.Validate(); err != nil {
		return Signal{}, fmt.Errorf("reader: %w", err)
	}
	evidence, err := clipEvidence(a.Evidence, shown)
	if err != nil {
		return Signal{}, err
	}
	return Signal{
		Hypothesis: h,
		Verdict:    verdictOf(a.Verdict),
		Confidence: uint8(*a.Confidence), //nolint:gosec // G115: Validate bounds it to 0..100
		Evidence:   evidence,
	}, nil
}

// clipEvidence cuts each answer range to the shown lines inside it. Both
// ends must be shown, so a range can only bridge gaps the slice itself
// made, never reach past it. Ranges come out ascending and disjoint, since
// answer ranges and shown are; more than MaxEvidence of them is refused,
// so a Signal stays as small as an answer.
func clipEvidence(answer []Evidence, shown []LineRange) ([]LineRange, error) {
	out := make([]LineRange, 0, len(answer))
	for _, e := range answer {
		r := LineRange{Start: uint32(e.Start), End: uint32(e.End)} //nolint:gosec // G115: Validate bounds both to 1..MaxLine
		if !within(LineRange{r.Start, r.Start}, shown) || !within(LineRange{r.End, r.End}, shown) {
			return nil, ErrEvidence
		}
		for _, s := range shown {
			lo, hi := max(r.Start, s.Start), min(r.End, s.End)
			if lo <= hi {
				out = append(out, LineRange{Start: lo, End: hi})
			}
		}
	}
	if len(out) > MaxEvidence {
		return nil, ErrEvidence
	}
	return out, nil
}

func within(r LineRange, shown []LineRange) bool {
	for _, s := range shown {
		if s.Start <= r.Start && r.End <= s.End {
			return true
		}
	}
	return false
}

// verdictOf maps a validated verdict string to its enum.
func verdictOf(s string) Verdict {
	switch s {
	case answerVulnerable:
		return VerdictVulnerable
	case answerNotVulnerable:
		return VerdictNotVulnerable
	}
	return VerdictInconclusive
}
