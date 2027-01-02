package cli

import (
	"errors"
	"fmt"
	"io"

	"github.com/Ludocius/creep/internal/termview"
)

// printError is the single place errors reach the terminal. Messages may
// carry user input verbatim (the flag package echoes unknown flag names), so
// control characters are escaped to keep escape sequences off the terminal.
func printError(w io.Writer, prefix string, err error) {
	fmt.Fprintf(w, "%s: %s\n", prefix, escapeControl(err.Error()))
	switch {
	case errors.Is(err, errNoModel):
		printModelHint(w, err, presetExample)
	case errors.Is(err, errNoHTTPModel):
		printModelHint(w, err, httpExample)
	}
}

// escapeControl is termview.Escape: how every command prints text it did not
// write itself.
func escapeControl(s string) string { return termview.Escape(s) }
