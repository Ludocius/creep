//go:build !windows

package cli

import "os"

// consoleSupport: a terminal that names itself in TERM obeys ANSI
// sequences (TERM=dumb is refused by termStyle); its locale says whether
// it shows Unicode.
func consoleSupport(*os.File) (ansi, unicode bool) { return os.Getenv("TERM") != "", false }
