package gateway

import "errors"

// ErrNotSent marks a call refused or failed before egress.log confirmed
// its request line (a consent or budget refusal, an invalid call, a wait
// ended by ctx, a request line that could not be written): not a byte of
// it left the host. Callers that count the requests sent test for it
// with errors.Is, so their counts agree with egress.log (#715). A call
// whose request line egress.log confirmed never carries it, even when it
// failed.
var ErrNotSent = errors.New("nothing was sent")

// notSentError adds ErrNotSent to an error without changing its message,
// so errors.As still finds a *ConsentError or a *BudgetError inside.
type notSentError struct{ err error }

func (e *notSentError) Error() string   { return e.err.Error() }
func (e *notSentError) Unwrap() []error { return []error{e.err, ErrNotSent} }

// notSent marks err as a call that sent nothing; nil stays nil.
func notSent(err error) error {
	if err == nil {
		return nil
	}
	return &notSentError{err: err}
}
