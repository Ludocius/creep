package cli

import (
	"fmt"
	"strings"

	"github.com/Ludocius/creep/internal/config"
	"github.com/Ludocius/creep/internal/estimate"
	"github.com/Ludocius/creep/internal/report"
)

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
