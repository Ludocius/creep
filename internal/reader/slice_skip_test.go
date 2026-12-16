package reader

import (
	"errors"
	"fmt"
	"testing"

	"github.com/Ludocius/creep/internal/gateway"
	"github.com/Ludocius/creep/internal/redact"
)

// Each redact.File error maps to the reason the report names; only
// ErrRunFull stops the run. A file over redact.MaxFileWork is not sliced,
// is listed as redact_failed and the run goes on (#673).
func TestRedactSkipReasons(t *testing.T) {
	t.Parallel()
	cases := []struct {
		err   error
		want  gateway.SkipReason
		stops bool
	}{
		{fmt.Errorf("x: %w", redact.ErrRunFull), gateway.SkipRunFull, true},
		{fmt.Errorf("x: %w", redact.ErrFileTooLarge), gateway.SkipTooLarge, false},
		{fmt.Errorf("x: %w", redact.ErrLineTooLong), gateway.SkipLineTooLong, false},
		{fmt.Errorf("x: %w", redact.ErrFileTooCostly), gateway.SkipRedactFailed, false},
		{errors.New("other"), gateway.SkipRedactFailed, false},
	}
	for _, tc := range cases {
		got, stops := redactSkip(tc.err)
		if got != tc.want || stops != tc.stops {
			t.Errorf("redactSkip(%v) = %s, %t; want %s, %t", tc.err, got, stops, tc.want, tc.stops)
		}
	}
}
