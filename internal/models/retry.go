package models

import (
	"context"
	"errors"
	"time"

	"github.com/Ludocius/creep/internal/gateway"
)

// statusTooManyRequests is HTTP 429; this package may not import net/http.
const statusTooManyRequests = 429

// FailureRetry sends a call that failed for a reason that may pass (see
// transient) again. The zero value never does.
type FailureRetry struct {
	// Waits are the pauses before each further try, so their number bounds
	// the tries. One Complete shares them across its invalid-reply retries:
	// the two bounds add up and never multiply.
	Waits []time.Duration
	// Sleep pauses, or returns an error at once when ctx ends. nil is Wait.
	Sleep func(ctx context.Context, d time.Duration) error
	// Again, when set, is told before each wait, so a caller can say that
	// the call is being sent again.
	Again func()
	// GaveUp, when set, gets the error of each call Complete gives up on,
	// permanent ones included; never an invalid reply's, nor one of a call
	// that ctx ended.
	GaveUp func(err error)
}

// RetryFailures returns a copy of h whose Complete follows r. h itself is
// unchanged.
func (h *HTTP) RetryFailures(r FailureRetry) *HTTP {
	c := *h
	c.failures = r
	return &c
}

// Wait pauses for d, or returns ctx's error as soon as ctx ends.
func Wait(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// answer sends req until the endpoint replies, a failure is permanent or
// waits is used up. Every try is one whole gateway call, so consent, the
// budget and egress.log apply to each. waits is what the Complete has left.
func (h *HTTP) answer(ctx context.Context, req Request, reason string, waits *[]time.Duration) (reply, error) {
	var last error
	for {
		r, err := h.attempt(ctx, req, reason)
		if err == nil {
			return r, nil
		}
		if last != nil && errors.Is(err, gateway.ErrNotSent) {
			// The budget refused the further try: keep why it was needed.
			err = errors.Join(err, last)
		}
		if h.pause(ctx, err, waits) {
			last = err
			continue
		}
		if h.failures.GaveUp != nil && ctx.Err() == nil {
			h.failures.GaveUp(err)
		}
		return reply{}, err
	}
}

// pause takes the next wait for a transient failure and reports whether to
// try again.
func (h *HTTP) pause(ctx context.Context, err error, waits *[]time.Duration) bool {
	if ctx.Err() != nil || len(*waits) == 0 || !transient(err) {
		return false
	}
	sleep := h.failures.Sleep
	if sleep == nil {
		sleep = Wait
	}
	if h.failures.Again != nil {
		h.failures.Again()
	}
	d := (*waits)[0]
	*waits = (*waits)[1:]
	return sleep(ctx, d) == nil
}

// transient reports a failure that may pass: HTTP 429 or 5xx, an error a
// CLI reported in its reply, or one the gateway calls transient. Any other
// status, any other malformed envelope and a refusal are permanent.
func transient(err error) bool {
	if errors.Is(err, gateway.ErrNotSent) {
		return false
	}
	var status *StatusError
	if errors.As(err, &status) {
		return status.Status == statusTooManyRequests || status.Status >= 500
	}
	return errors.Is(err, ErrCommandReported) || gateway.Transient(err)
}
