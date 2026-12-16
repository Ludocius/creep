package redact

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

const (
	// noFileLimit lets a test or benchmark measure File's whole work.
	noFileLimit = 24 * time.Hour
	// expiredFileLimit has passed before File's first detector runs.
	expiredFileLimit = -time.Nanosecond
)

// Protection (#673): a File call past its time limit returns
// ErrFileTooSlow and no text, remembers nothing from the call and leaves
// the run going, so the next file is redacted. The error holds no context
// error, so callers never take it for the scan deadline; a run stopped by
// its own context keeps that cause. Redact, on one fragment, has no file
// limit.
func TestFileTimeLimitFailsClosed(t *testing.T) {
	t.Parallel()
	const secret = "ghp_" + "0123456789abcdefghijABCDEFGHIJ012345"
	text := "token = " + secret + "\n"
	cases := []struct {
		name      string
		limit     time.Duration
		runCtx    bool // NewWithContext with a live context
		runCancel bool // that context canceled with errTestDeadline first
		redact    bool // Redact instead of File
		wantErr   error
	}{
		{name: "within the limit", limit: noFileLimit},
		{name: "default limit", limit: 0},
		{name: "past the limit", limit: expiredFileLimit, wantErr: ErrFileTooSlow},
		{name: "past the limit, live run", limit: expiredFileLimit, runCtx: true, wantErr: ErrFileTooSlow},
		{name: "run stopped first", limit: expiredFileLimit, runCtx: true, runCancel: true, wantErr: errTestDeadline},
		{name: "run stopped, limit live", limit: noFileLimit, runCtx: true, runCancel: true, wantErr: errTestDeadline},
		{name: "redact has no file limit", limit: expiredFileLimit, redact: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := limitedRedactor(t, tc.runCtx, tc.runCancel)
			r.fileLimit = tc.limit
			var out string
			var err error
			if tc.redact {
				out, err = r.Redact(text)
			} else {
				out, err = r.File([]byte(text))
			}
			if !errors.Is(err, tc.wantErr) || (tc.wantErr == nil) != (err == nil) {
				t.Fatalf("err = %v, want %v", err, tc.wantErr)
			}
			if strings.Contains(out, secret) {
				t.Fatalf("output holds the secret: %q", out)
			}
			if errors.Is(err, ErrFileTooSlow) && (errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled)) {
				t.Fatalf("err = %v also reads as a context error, the scan deadline's", err)
			}
			if tc.wantErr != nil {
				if out != "" || len(r.state.byValue) != 0 {
					t.Fatalf("stopped call returned %q and stored %d values", out, len(r.state.byValue))
				}
				return
			}
			if len(r.state.byValue) != 1 {
				t.Fatalf("call stored %d values, want 1", len(r.state.byValue))
			}
		})
	}
}

// limitedRedactor returns New's Redactor, or NewWithContext's with a
// context canceled with errTestDeadline when cancel is set.
func limitedRedactor(t *testing.T, withCtx, cancel bool) *Redactor {
	t.Helper()
	if !withCtx {
		return newRedactor(t)
	}
	ctx, stop := context.WithCancelCause(context.Background())
	t.Cleanup(func() { stop(nil) })
	r, err := NewWithContext(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if cancel {
		stop(errTestDeadline)
	}
	return r
}

// A file past its limit costs the run nothing more: the run is not over,
// and the next file on the same Redactor is redacted in full (#673).
func TestFileTooSlowLeavesRunGoing(t *testing.T) {
	t.Parallel()
	const secret = "ghp_" + "abcdefghij0123456789ABCDEFGHIJ012345"
	r := newRedactor(t)
	r.fileLimit = expiredFileLimit
	if _, err := r.File([]byte("token = " + secret + "\n")); !errors.Is(err, ErrFileTooSlow) {
		t.Fatalf("err = %v, want ErrFileTooSlow", err)
	}
	r.fileLimit = noFileLimit
	out, err := r.File([]byte("token = " + secret + "\n"))
	if err != nil || strings.Contains(out, secret) || !strings.Contains(out, "<SECRET_") {
		t.Fatalf("next file = %q, %v; want it redacted", out, err)
	}
}

// The default limit is MaxFileTime from the call's start, and a run's
// earlier deadline still wins: the limit only shortens a call.
func TestFileContextDeadline(t *testing.T) {
	t.Parallel()
	before := time.Now()
	ctx, cancel := newRedactor(t).fileContext()
	defer cancel()
	after := time.Now()
	got, ok := ctx.Deadline()
	if !ok || got.Before(before.Add(MaxFileTime)) || got.After(after.Add(MaxFileTime)) {
		t.Fatalf("deadline %v, %t; want MaxFileTime from the call", got, ok)
	}
	runDeadline := time.Now().Add(time.Second)
	run, stop := context.WithDeadline(context.Background(), runDeadline)
	defer stop()
	r, err := NewWithContext(run)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel = r.fileContext()
	defer cancel()
	if got, _ := ctx.Deadline(); !got.Equal(runDeadline) {
		t.Fatalf("deadline %v, want the run's %v", got, runDeadline)
	}
}

// Protection (#673): on the documented worst case, which takes minutes
// (BenchmarkFileEveryKeyword), File stops at its limit inside the file and
// fails closed, in every shape. No machine redacts these in 100 ms, so
// the call can only end with ErrFileTooSlow; the test bounds no speed.
func TestFileTooSlowStopsCraftedFile(t *testing.T) {
	t.Parallel()
	for name, text := range worstCaseFiles(t) {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := newRedactor(t)
			r.fileLimit = 100 * time.Millisecond
			out, err := r.File([]byte(text))
			if !errors.Is(err, ErrFileTooSlow) || out != "" || len(r.state.byValue) != 0 {
				t.Fatalf("File = %d bytes, %v, %d values; want no text, ErrFileTooSlow, nothing stored", len(out), err, len(r.state.byValue))
			}
		})
	}
}
