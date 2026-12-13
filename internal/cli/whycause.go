package cli

import (
	"fmt"
	"unicode/utf8"

	"github.com/Ludocius/creep/internal/reader"
	"github.com/Ludocius/creep/internal/report"
)

// maxWhyReasonRunes bounds a reason ID why prints. ReadJSON already caps an
// ID at 128 characters; why bounds it again so a reason never floods the
// terminal whatever reached the Finding (#482).
const maxWhyReasonRunes = 64

// whyCauses names, in plain words, why a sink has the reason it has. Keys
// are the reason IDs scan writes on a finding: the planner's skips
// (skipName), the reader's skips, evalFailure, applySignal and the
// --max-duration deadline (which writes budget). A reason missing here is
// printed as unknown, never dropped.
var whyCauses = map[string]string{
	reasonPlanBudget:                  "the model budget or the --max-duration deadline ran out before this sink was read",
	reasonStepCap:                     "the planner's step cap was reached before this sink was read",
	reasonLowRisk:                     "the planner ranked this sink low risk and did not read it",
	reasonPlannerRejected:             "the planner refused the run's input, so no sink was read",
	reasonUnmappedKind:                "discovery named a sink kind this creep version has no class for",
	reasonUnmappedClass:               "the sink's class has no reader prompt in this creep version",
	reasonNotEvaluated:                "no stage of the run reached this sink",
	report.ReasonInconclusive:         "the reader read the code and answered inconclusive; check it by hand",
	report.ReasonInvalidOutput:        "the reader's answer broke the output contract and was refused; check it by hand",
	string(report.SkipRunFull):        "the run's redaction store was full, so the scan stopped",
	string(report.SkipSendFailed):     "the model call failed, so the scan stopped",
	string(reader.SkipFileNotScanned): "the sink's file was not scanned in full",
	string(reader.SkipLineRange):      "the sink's line is past the end of its file",
	string(reader.SkipLinesShifted):   "redaction joined lines of the file, so its line numbers would not match",
	string(reader.SkipHintRefused):    "the slice hint was over its limits or redaction refused it",
}

// whyCause returns the plain-words cause of a reason, or a line saying this
// version does not know it; the reason itself is printed beside it.
func whyCause(reason string) string {
	if cause, ok := whyCauses[reason]; ok {
		return cause
	}
	return "not named by this creep version"
}

// whyReason escapes a reason ID and bounds it to maxWhyReasonRunes, so even
// a reason a report check missed cannot move the cursor or fill the screen.
func whyReason(reason string) string { return cutEscaped(reason, maxWhyReasonRunes) }

// suppressionText is a finding's baseline entry on one line (#525). An
// accepted risk's reason is the repository's own text, so it is escaped and
// cut at report.MaxReasonBytes runes, the most a valid reason can hold.
func suppressionText(s report.Suppression) string {
	text := fmt.Sprintf("%s until %s; the gate skips it", cutEscaped(string(s.Kind), maxWhyReasonRunes), cutEscaped(s.Expires, maxWhyReasonRunes))
	if s.Reason == "" {
		return text
	}
	return text + "; reason: " + cutEscaped(s.Reason, report.MaxReasonBytes)
}

// cutEscaped escapes s and keeps at most maxRunes runes of it, marking a cut. It
// cuts at the byte offset of rune maxRunes and escapes the original bytes, so
// invalid UTF-8 prints as \xNN, never as U+FFFD (each invalid byte counts as
// one rune).
func cutEscaped(s string, maxRunes int) string {
	off := 0
	for n := 0; n < maxRunes && off < len(s); n++ {
		_, size := utf8.DecodeRuneInString(s[off:])
		off += size
	}
	if off == len(s) {
		return escapeControl(s)
	}
	return escapeControl(s[:off]) + "... (cut)"
}
