package models

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/Ludocius/creep/internal/gateway"
)

// step is one scripted answer of the endpoint.
type step struct {
	status int
	body   string
	err    error
}

var (
	okStep      = step{status: 200, body: `{"choices":[{"message":{"content":"{\"vulnerable\":true,\"class\":\"sqli\"}"},"finish_reason":"stop"}]}`}
	invalidStep = step{status: 200, body: `{"choices":[{"message":{"content":"no"},"finish_reason":"stop"}]}`}
	exitStep    = step{err: &gateway.CommandExitError{Code: 1}}
	budgetStep  = step{err: errors.Join(&gateway.BudgetError{Limit: gateway.LimitRunCalls}, gateway.ErrNotSent)}
)

// errUnlogged is a result line egress.log could not write: the call was
// sent. It wraps a real system error number, as a full disk's does, which
// satisfies net.Error (this package may not import syscall to name one).
var errUnlogged = func() error {
	_, err := os.Stat("no-such-dir/egress.log")
	return fmt.Errorf("egress log: write: %w", err)
}()

// script answers calls from steps, the last one for good, and counts them.
func script(calls *int, steps []step) SendFunc {
	return func(context.Context, gateway.Call) (*gateway.Reply, error) {
		s := steps[min(*calls, len(steps)-1)]
		*calls++
		if s.err != nil {
			return nil, s.err
		}
		return &gateway.Reply{Status: s.status, Body: []byte(s.body)}, nil
	}
}

var testWaits = []time.Duration{time.Hour, 2 * time.Hour}

// Each permanent failure is sent once, a transient one at most once more
// than the waits, and the waits are shared with the invalid-reply retries,
// so the two bounds add and never multiply (#825).
func TestRetryFailures(t *testing.T) {
	status := func(n int) step { return step{status: n, body: `{"error":"secret body"}`} }
	tests := []struct {
		name      string
		steps     []step
		wantCalls int
		wantWaits int
		want      error // nil: the answer
		gaveUp    bool
	}{
		{"exit, then an answer", []step{exitStep, okStep}, 2, 1, nil, false},
		{"429, then an answer", []step{status(429), okStep}, 2, 1, nil, false},
		{"529 twice, then an answer", []step{status(529), status(500), okStep}, 3, 2, nil, false},
		{"always exits", []step{exitStep}, 3, 2, gateway.ErrCommandFailed, true},
		{"always 503", []step{status(503)}, 3, 2, ErrStatus, true},
		{"timeout", []step{{err: gateway.ErrCommandTimeout}}, 3, 2, gateway.ErrCommandTimeout, true},
		{"400", []step{status(400)}, 1, 0, ErrStatus, true},
		{"401", []step{status(401)}, 1, 0, ErrStatus, true},
		{"403", []step{status(403)}, 1, 0, ErrStatus, true},
		{"404", []step{status(404)}, 1, 0, ErrStatus, true},
		{"consent", []step{{err: errors.Join(&gateway.ConsentError{Endpoint: "x", Err: gateway.ErrNoConsent}, gateway.ErrNotSent)}}, 1, 0, gateway.ErrNoConsent, true},
		{"allowlist", []step{{err: gateway.ErrNotAllowed}}, 1, 0, gateway.ErrNotAllowed, true},
		{"budget", []step{budgetStep}, 1, 0, gateway.ErrBudgetExhausted, true},
		{"run_full or another local error", []step{{err: errors.New("redact: run full")}}, 1, 0, nil, true},
		{"result line not written", []step{{err: errUnlogged}}, 1, 0, fs.ErrNotExist, true},
		{"exit, and its result line not written", []step{{err: errors.Join(exitStep.err, errUnlogged)}}, 1, 0, fs.ErrNotExist, true},
		{"tool use", []step{{err: &gateway.ToolUseError{Created: []string{"x"}}}}, 1, 0, gateway.ErrToolUse, true},
		{"not the contract's envelope", []step{{status: 200, body: `{}`}}, 1, 0, ErrMalformedReply, true},
		{"budget refuses the second try", []step{exitStep, budgetStep}, 2, 1, gateway.ErrBudgetExhausted, true},
		{"budget refuses the try after a 503", []step{status(503), budgetStep}, 2, 1, gateway.ErrBudgetExhausted, true},
		{"invalid replies are not failures", []step{invalidStep}, 2, 0, ErrInvalidOutput, false},
		{"waits are shared by both retries", []step{exitStep, invalidStep, exitStep}, 4, 2, gateway.ErrCommandFailed, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			calls, gaveUp, again := 0, 0, 0
			var slept []time.Duration
			h := newTestHTTP(t, "openai", StructuredSchema, 1, script(&calls, tt.steps)).RetryFailures(FailureRetry{
				Waits:  testWaits,
				Sleep:  func(_ context.Context, d time.Duration) error { slept = append(slept, d); return nil },
				Again:  func() { again++ },
				GaveUp: func(error) { gaveUp++ },
			})
			out, err := Complete[verdict](context.Background(), h, testRequest())
			if calls != tt.wantCalls || !slices.Equal(slept, testWaits[:tt.wantWaits]) {
				t.Errorf("%d calls after waits %v, want %d after %v", calls, slept, tt.wantCalls, testWaits[:tt.wantWaits])
			}
			if again != tt.wantWaits {
				t.Errorf("Again called %d times, want %d", again, tt.wantWaits)
			}
			if tt.want != nil && !errors.Is(err, tt.want) {
				t.Errorf("err = %v, want %v", err, tt.want)
			}
			if answered := err == nil && out.Vulnerable; answered != (tt.want == nil && !tt.gaveUp) {
				t.Errorf("answered = %v (%v)", answered, err)
			}
			if (gaveUp == 1) != tt.gaveUp || gaveUp > 1 {
				t.Errorf("GaveUp called %d times, want %v", gaveUp, tt.gaveUp)
			}
		})
	}
}

// A try the budget refused still says what failed before it, and a client
// without RetryFailures sends once.
func TestRetryKeepsCauseAndIsOptIn(t *testing.T) {
	calls := 0
	h := newTestHTTP(t, "openai", StructuredSchema, 1, script(&calls, []step{exitStep, budgetStep}))
	if _, err := Complete[verdict](context.Background(), h, testRequest()); !errors.Is(err, gateway.ErrCommandFailed) || calls != 1 {
		t.Fatalf("plain client: %v after %d calls, want one", err, calls)
	}
	calls = 0
	r := h.RetryFailures(FailureRetry{Waits: testWaits, Sleep: func(context.Context, time.Duration) error { return nil }})
	_, err := Complete[verdict](context.Background(), r, testRequest())
	var exit *gateway.CommandExitError
	if !errors.Is(err, gateway.ErrBudgetExhausted) || !errors.As(err, &exit) || exit.Code != 1 {
		t.Errorf("err = %v, want the budget refusal and the exit status", err)
	}
}

// A wait ends at once with the context, whether it ended before or during
// it, and nothing more is sent. The waits are hours, so a wait that
// ignored ctx would hang the test rather than race it.
func TestRetryWaitEndsWithContext(t *testing.T) {
	for _, during := range []bool{false, true} {
		ctx, cancel := context.WithCancel(context.Background())
		calls, gaveUp := 0, false
		send := func(context.Context, gateway.Call) (*gateway.Reply, error) {
			calls++
			if !during {
				cancel()
			}
			return nil, exitStep.err
		}
		h := newTestHTTP(t, "openai", StructuredSchema, 1, send).RetryFailures(FailureRetry{
			Waits: testWaits,
			Sleep: func(ctx context.Context, d time.Duration) error {
				if !during {
					t.Error("waited after the context ended")
				}
				time.AfterFunc(time.Millisecond, cancel)
				return Wait(ctx, d)
			},
			GaveUp: func(error) { gaveUp = true },
		})
		if _, err := Complete[verdict](ctx, h, testRequest()); err == nil || calls != 1 || gaveUp {
			t.Errorf("during %v: %v after %d calls, gave up %v; want one call and no cause", during, err, calls, gaveUp)
		}
		cancel()
	}
}
