package cli

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/Ludocius/creep/internal/gateway"
	"github.com/Ludocius/creep/internal/models"
	"github.com/Ludocius/creep/internal/redact"
	"github.com/Ludocius/creep/internal/state"
)

// failedCallWaits are the pauses before discovery or the reader sends a
// call that failed again: three tries in all, over 10 s. They bridge a
// dropped connection or a busy endpoint; a used-up quota or an expired
// login outlasts any wait worth making, so the run then stops the phase
// and says why (#825).
var failedCallWaits = []time.Duration{2 * time.Second, 8 * time.Second}

// phaseModels are the clients discovery or the reader asks: the run's own,
// with failed calls sent again. The first call a phase gives up on ends
// the phase, so its cause is printed once. That a call is tried again is
// said once per phase too, since each try can take model.timeout_seconds.
func (s *session) phaseModels(phase string) (*models.HTTP, []*models.HTTP) {
	again := sync.OnceFunc(func() {
		fmt.Fprintf(s.log.info(), "%s: %s: a model call failed; trying it again, at most %d more times, each counted in the budget\n", s.cmd, phase, len(failedCallWaits))
	})
	waits := failedCallWaits
	if s.mode() == state.ModeReplay {
		waits = nil // the recording would only serve the same failure again
	}
	retry := models.FailureRetry{Waits: waits, Sleep: s.deps.retryWait, Again: again, GaveUp: func(err error) {
		if notice := s.failureNotice(phase, err); notice != "" {
			fmt.Fprintln(s.log.warn(), notice)
		}
	}}
	reruns := make([]*models.HTTP, len(s.reruns))
	for i, m := range s.reruns {
		reruns[i] = m.RetryFailures(retry)
	}
	return s.model.RetryFailures(retry), reruns
}

// failureNotice is the line that says why phase stopped, in fixed text and
// a status number, or "" when the run already says it: a spent budget, the
// redaction cap, or a replay with no recording. The CLI's output and the
// endpoint's body are never shown: they may hold the prompt (ADR 0014).
func (s *session) failureNotice(phase string, err error) string {
	cause := callCause(err)
	if cause == "" {
		return ""
	}
	if alsoUnlogged(err) {
		cause += ", and egress.log could not be written"
	}
	line := fmt.Sprintf("%s: %s stopped: %s; %s", s.cmd, phase, cause, callAdvice(err, s.link))
	if s.mode() == state.ModeLive {
		// --record calls the model again for every request.
		line += ". Once that is fixed, scan again: the finished calls are served from .creep/cache and not sent again"
	}
	return line
}

// unknownCause is callCause's text for a failure it does not know.
const unknownCause = "a model call failed"

// callCause names a failed call in fixed text, or "" for one the run
// explains elsewhere. A try the budget refused after a failure names the
// failure, which the budget reason alone would hide.
func callCause(err error) string {
	var exit *gateway.CommandExitError
	var status *models.StatusError
	switch {
	case errors.As(err, &exit) && exit.Code < 0:
		return "the model command did not start or was killed"
	case errors.As(err, &exit):
		return fmt.Sprintf("the model command exited with status %d", exit.Code)
	case errors.Is(err, gateway.ErrCommandTimeout):
		return "the model command ran past model.timeout_seconds"
	case errors.Is(err, gateway.ErrToolUse):
		return "the model command left files in its working directory, so it has tools enabled"
	case errors.As(err, &status):
		return fmt.Sprintf("the endpoint answered %d", status.Status)
	case errors.Is(err, models.ErrCommandReported):
		return "the model command reported an error in its reply"
	case errors.Is(err, models.ErrMalformedReply):
		return "the reply was not in the format of model.contract"
	case gateway.Transient(err):
		return "the connection to the endpoint failed or timed out"
	case errors.Is(err, gateway.ErrBudgetExhausted), errors.Is(err, redact.ErrRunFull), errors.Is(err, state.ErrNotRecorded):
		return ""
	}
	return unknownCause
}

// alsoUnlogged reports a failure callCause names whose line egress.log
// could not take either: two things to fix (#834).
func alsoUnlogged(err error) bool {
	return errors.Is(err, gateway.ErrEgressLog) && callCause(err) != unknownCause
}

// advisedError is a failed call's error in the words the operator reads.
// It wraps the error, so the exit code creep returns is unchanged.
type advisedError struct {
	text string
	err  error
}

func (e *advisedError) Error() string { return e.text }
func (e *advisedError) Unwrap() error { return e.err }

// adviseCall adds to a failed tool canary, calibration or doctor call what
// the exit status means or, as for a phase, what to check by hand (#834).
// Any other error says what to do itself: tools left on, consent, a budget,
// or an endpoint that creep doctor, which also calls this, checks.
func adviseCall(link modelLink, err error) error {
	var status *models.StatusError
	refused := errors.As(err, &status) && (status.Status == 401 || status.Status == 403 || status.Status == 429)
	// A call and egress.log that both failed are joined with a newline.
	text := strings.ReplaceAll(fmt.Sprint(explainCLIExit(commandProgram(link), err)), "\n", "; ")
	switch {
	case cliExitMeaning(commandProgram(link), err) != "":
	case link.command != nil && errors.Is(err, models.ErrMalformedReply):
		// Its own text reads like a protocol problem of creep's.
		text = callCause(err) + "; " + callAdvice(err, link)
	case refused, errors.Is(err, gateway.ErrCommandFailed), errors.Is(err, gateway.ErrCommandTimeout):
		text += "; " + callAdvice(err, link)
	case !errors.Is(err, gateway.ErrEgressLog):
		return err
	}
	return &advisedError{text: text, err: err}
}

// callAdvice is failureAdvice, and names the log too when that failed.
func callAdvice(err error, link modelLink) string {
	if alsoUnlogged(err) {
		return failureAdvice(err, link) + "; also check that the disk is not full and that .creep can be written"
	}
	return failureAdvice(err, link)
}

// failureAdvice says what to check by hand. A CLI that failed or answered
// with its own error keeps the reason unseen, so the usual ones are named;
// any other failure is not the CLI's, and must not send the operator there.
func failureAdvice(err error, link modelLink) string {
	if meaning := cliExitMeaning(commandProgram(link), err); meaning != "" {
		return meaning
	}
	var status *models.StatusError
	switch {
	case errors.Is(err, gateway.ErrToolUse):
		return "turn its tools off or use a preset"
	case errors.Is(err, gateway.ErrCommandTimeout):
		return "raise model.timeout_seconds in your user config if the model needs longer, or run the CLI by hand to see whether it hangs"
	case errors.Is(err, gateway.ErrCommandFailed), link.command != nil && errors.Is(err, models.ErrMalformedReply):
		return "creep never shows the CLI's own output, so run the CLI by hand to see why: a usage limit or an expired login are common causes"
	case errors.As(err, &status) && status.Status == 429:
		return "check the provider's rate and usage limits"
	case errors.As(err, &status) && (status.Status == 401 || status.Status == 403):
		return "check CREEP_API_KEY and the account's access to the model"
	case status != nil, gateway.Transient(err), errors.Is(err, models.ErrMalformedReply):
		return "check the endpoint with creep doctor"
	}
	return "run creep doctor to check the model's settings, and check that .creep can be written"
}

// retryWaiter pauses between tries; nil is models.Wait. Tests inject one,
// so none waits on the clock.
type retryWaiter func(ctx context.Context, d time.Duration) error
