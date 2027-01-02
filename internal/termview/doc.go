// Package termview draws what creep shows a person on a terminal: the
// summary of a scan, the progress trail with the messages above it, and the
// first-use banner (#809).
//
// It exists because a look is not wiring: internal/cli decides when each
// part prints and hands it plain values (a report, the gate's verdict, the
// exit code, phase IDs and counts), and this package turns them into lines.
// It decides nothing about a result, sends nothing, and reads only the
// terminal and the environment variables that describe it.
//
// The text it prints can come from the scanned repository or a model. Escape
// is the one rule for showing such text, used by every command, and the
// summary's rows go further, so no file name can pose as one of its lines
// (threat model R35). The trail prints phase IDs, counts, times and fixed
// words, never such text (R13).
package termview
