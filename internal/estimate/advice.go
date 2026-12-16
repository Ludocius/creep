package estimate

import (
	"fmt"
	"strings"

	"github.com/Ludocius/creep/internal/config"
)

// The budget keys the advice names.
const (
	KeyMaxCalls   = "budget.max_calls"
	KeyMaxTokens  = "budget.max_tokens"
	KeyMaxSeconds = "budget.max_seconds"
)

// ScanLessAdvice is the other way to finish: a smaller scan, which needs no
// larger budget and suits a repository past the tier's step cap.
const ScanLessAdvice = "or scan less: run creep from a subdirectory (its own creep.yaml applies), or scan with --changed"

// Limits is the run's budget and which of its keys the repository's
// creep.yaml set: raising one of those in the user file does nothing, so
// guidance must say so (#473).
type Limits struct {
	config.Budget
	FromProject map[string]bool
}

// NewLimits reads the budget of r and which of its keys creep.yaml set.
func NewLimits(r *config.Resolved) Limits {
	l := Limits{Budget: r.Config.Budget, FromProject: map[string]bool{}}
	for _, k := range []string{KeyMaxCalls, KeyMaxTokens, KeyMaxSeconds} {
		l.FromProject[k] = r.FromProject(k)
	}
	return l
}

// ProjectNote names the keys among keys that the repository's creep.yaml
// lowered and how to lift them; "" when it lowered none.
func (l Limits) ProjectNote(keys []string) string {
	var lowered []string
	for _, k := range keys {
		if l.FromProject[k] {
			lowered = append(lowered, k)
		}
	}
	if len(lowered) == 0 {
		return ""
	}
	return fmt.Sprintf("the repository's creep.yaml lowered %s, so neither the user file nor the policy's defaults raise it (both apply before creep.yaml): raise it in that creep.yaml, or pass --config <file> with your own settings, which replaces it", strings.Join(lowered, " and "))
}

// FitAdvice names each budget key the tier needs raised and the least value
// that fits, then where to set it; nil when every limit fits. A need equal
// to its limit fits: the gateway refuses only past it (#473).
func FitAdvice(f Fit, l Limits) []string {
	out := raiseAdvice("over budget, the scan stops early (budget, exit 4); to finish", f, l)
	if out == nil {
		return nil
	}
	return append(out, ScanLessAdvice)
}

// DepthAdvice is FitAdvice for the budget at which tier L reads every
// sink at its own prompt and slice (#545, #577): the same keys, values
// and where to set them, without the stop, which a run at tier M's step
// does not make.
func DepthAdvice(f Fit, l Limits) []string {
	return raiseAdvice("to read every sink at tier L's own prompt and slice (#545)", f, l)
}

// raiseAdvice is why, then each key whose need passes its set limit with
// the least value that fits and its value now, then where to set them;
// nil when every limit fits. An unset limit (0) caps nothing, so it needs
// no raise.
func raiseAdvice(why string, f Fit, l Limits) []string {
	var keys, over []string
	add := func(key, text string) {
		keys = append(keys, key)
		over = append(over, text)
	}
	b := l.Budget
	if b.MaxCalls > 0 && f.Calls > b.MaxCalls {
		add(KeyMaxCalls, fmt.Sprintf("%s: %d (now %d)", KeyMaxCalls, f.Calls, b.MaxCalls))
	}
	if b.MaxTokens > 0 && f.Tokens > b.MaxTokens {
		add(KeyMaxTokens, fmt.Sprintf("%s: %d (now %d)", KeyMaxTokens, f.Tokens, b.MaxTokens))
	}
	if b.MaxSeconds > 0 && f.Seconds > b.MaxSeconds {
		add(KeyMaxSeconds, secondsAdvice(f.Seconds, b.MaxSeconds))
	}
	if len(over) == 0 {
		return nil
	}
	out := []string{why + ", set at least " + strings.Join(over, ", ") +
		" in your user file (~/.creep/config.yaml) or the policy; the repository's creep.yaml can only lower them. These are lower bounds: leave room for retries"}
	if note := l.ProjectNote(keys); note != "" {
		out = append(out, note)
	}
	return out
}

// secondsAdvice names the deadline a tier needs at CallSeconds per call,
// or says that even the largest budget.max_seconds is too short.
func secondsAdvice(need, now int) string {
	if need > config.MaxScanSeconds {
		return fmt.Sprintf("budget.max_seconds: %d at %ds per call, past its maximum %d, so scan less (now %d)", need, CallSeconds, config.MaxScanSeconds, now)
	}
	return fmt.Sprintf("budget.max_seconds: %d at %ds per call (now %d)", need, CallSeconds, now)
}

// StepCapAdvice says that no budget reaches the n sinks past the tier's
// step cap, and what does.
func StepCapAdvice(n int) string {
	return fmt.Sprintf("%d sinks are past the tier's step cap, which no budget raises: %s", n, strings.TrimPrefix(ScanLessAdvice, "or "))
}
