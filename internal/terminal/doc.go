// Package terminal asks the operating system whether a file is a
// terminal and what it can show: its width, and whether it obeys ANSI
// sequences.
//
// It exists because the standard library cannot tell a terminal's width, so
// this one package, and no other, may import golang.org/x/sys (ADR 0049).
// It only reads: it never changes a console's mode, writes to a terminal or
// makes any other system call. internal/tools/linkcheck lists the
// x/sys names it may use.
package terminal
