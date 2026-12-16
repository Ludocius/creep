package redact

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// MaxFileTime bounds the detectors of one File call (#673). Most of a
// crafted file's cost is the vendored rules' regexes: with every keyword
// in it, about 220 of them each scan every chunk, and 9 in 10 of the CPU
// time is spent in regexp's NFA (BenchmarkFileEveryKeyword under pprof).
// Gates cannot cut that: a keyword, a format character or an encoded
// separator on every line opens them all again, so the cost is a matter
// of rules times bytes. The cap bounds it instead: past MaxFileTime, File
// stops within one detector's pass, as at the scan deadline, and fails
// closed with ErrFileTooSlow; callers list the file as not scanned
// (redact_failed) and the run exits 4. Ordinary code costs about 2 s per
// MiB on a 2019 laptop CPU (BenchmarkFileRepoCode), so a minute leaves a
// wide margin for a slow or busy machine, while the worst case it cuts
// takes 1.8 to 4.8 minutes on an idle CI runner (MaxFileBytes). A
// hostile repository then spends at most about a minute per file and
// File call against the scan deadline (budget.max_seconds).
const MaxFileTime = time.Minute

// ErrFileTooSlow is returned by File when its detectors run past
// MaxFileTime. It holds no context error, so a caller that tells the scan
// deadline apart from other failures does not take it for the deadline.
var ErrFileTooSlow = errors.New("file redaction exceeds redact.MaxFileTime")

// fileContext is the context one File call's detectors stop on: the run's,
// if any, cut at the file's time limit with ErrFileTooSlow as its cause.
func (r *Redactor) fileContext() (context.Context, context.CancelFunc) {
	parent := r.ctx
	if parent == nil {
		parent = context.Background()
	}
	limit := r.fileLimit
	if limit == 0 {
		limit = MaxFileTime
	}
	return context.WithTimeoutCause(parent, limit, ErrFileTooSlow)
}

// fileStopped returns why a File call's context is done, or nil: the run's
// cause when the run stopped it, else ErrFileTooSlow.
func fileStopped(ctx context.Context) error {
	if ctx.Err() == nil {
		return nil
	}
	cause := context.Cause(ctx)
	if errors.Is(cause, ErrFileTooSlow) {
		return fmt.Errorf("redact file stopped: %w", ErrFileTooSlow)
	}
	return fmt.Errorf("redact stopped: %w", cause)
}
