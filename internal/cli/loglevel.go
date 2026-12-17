package cli

import (
	"fmt"
	"io"
	"slices"
)

// stderrLog sorts what a command prints on stderr by log.level (--log-level,
// #714). Errors, the consent prompt and a run's result (the gate, the
// incomplete mark, --stats) always print; warnings unless the level is
// error; notices (what a run sends, progress, files written) at info and
// debug; diagnostic lines only at debug. A diagnostic line holds counts,
// IDs and enums only, never repository text, and is escaped anyway.
type stderrLog struct {
	w    io.Writer
	rank int // index in logLevels: debug 0, info 1, warn 2, error 3
}

// newStderrLog logs to w at level; an unknown level, which config already
// refuses, logs as info.
func newStderrLog(w io.Writer, level string) stderrLog {
	rank := slices.Index(logLevels, level)
	if rank < 0 {
		rank = slices.Index(logLevels, "info")
	}
	return stderrLog{w: w, rank: rank}
}

// at is w when the level lets lines of level through, else io.Discard.
func (l stderrLog) at(level string) io.Writer {
	if l.w == nil || slices.Index(logLevels, level) < l.rank {
		return io.Discard
	}
	return l.w
}

func (l stderrLog) info() io.Writer { return l.at("info") }
func (l stderrLog) warn() io.Writer { return l.at("warn") }

// debugf prints one diagnostic line for cmd at debug, escaped.
func (l stderrLog) debugf(cmd, format string, args ...any) {
	w := l.at("debug")
	if w == io.Discard {
		return
	}
	fmt.Fprintf(w, "%s: debug: %s\n", cmd, escapeControl(fmt.Sprintf(format, args...)))
}
