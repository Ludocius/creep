package gateway

import (
	"errors"
	"fmt"
	"testing"

	"github.com/Ludocius/creep/internal/redact"
)

// Each redact.File error maps to the reason the report names; only
// ErrRunFull stops the run. A file over redact.MaxFileWork is not sent,
// is listed as redact_failed and the run goes on (#673).
func TestRedactSkipReasons(t *testing.T) {
	t.Parallel()
	cases := []struct {
		err   error
		want  SkipReason
		stops bool
	}{
		{fmt.Errorf("x: %w", redact.ErrRunFull), SkipRunFull, true},
		{fmt.Errorf("x: %w", redact.ErrFileTooLarge), SkipTooLarge, false},
		{fmt.Errorf("x: %w", redact.ErrLineTooLong), SkipLineTooLong, false},
		{fmt.Errorf("x: %w", redact.ErrFileTooCostly), SkipRedactFailed, false},
		{errors.New("other"), SkipRedactFailed, false},
	}
	for _, tc := range cases {
		got, err := redactSkip(tc.err)
		if got != tc.want || (err != nil) != tc.stops {
			t.Errorf("redactSkip(%v) = %s, %v; want %s, stops %t", tc.err, got, err, tc.want, tc.stops)
		}
	}
}
