package cli

import (
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/Ludocius/creep/internal/config"
)

// termInfo is what the operating system says about an output.
type termInfo struct {
	tty  bool // a terminal, by isTerminal
	ansi bool // it obeys ANSI sequences
	utf8 bool // it shows Unicode whatever the locale says
}

// termStyle is how much of the terminal look (#809) an output gets.
type termStyle struct {
	tty     bool // a terminal: scan prints its summary, not the full text
	live    bool // ANSI may be written: the progress trail and the banner
	color   bool
	unicode bool
	width   int
}

// Widths of a terminal that does not say its own: the standard library
// cannot ask, so an exported COLUMNS is believed, within reason.
const (
	defaultColumns = 80
	maxColumns     = 1000
)

// termStyle decides the look of w from the operating system and the
// environment. TERM=dumb, a CI variable or a terminal without ANSI turns
// animation and color off; NO_COLOR turns off color alone. Nothing the
// scanned repository holds is read.
func (d scanDeps) termStyle(w io.Writer) termStyle {
	detect, getenv := d.terminal, d.getenv
	if detect == nil {
		detect = detectTerminal
	}
	if getenv == nil {
		getenv = func(string) string { return "" }
	}
	if r, ok := w.(*recordingWriter); ok {
		w = r.w // Run wraps stdout to notice a lost write
	}
	info := detect(w)
	live := info.tty && info.ansi && getenv("TERM") != "dumb" && !config.InCI(getenv)
	return termStyle{
		tty: info.tty, live: live, color: live && getenv("NO_COLOR") == "",
		unicode: info.utf8 || utf8Locale(getenv), width: columnsFrom(getenv),
	}
}

func detectTerminal(w io.Writer) termInfo {
	if !isTerminal(w) {
		return termInfo{}
	}
	f, _ := w.(*os.File) // isTerminal accepts nothing else
	ansi, unicode := consoleSupport(f)
	return termInfo{tty: true, ansi: ansi, utf8: unicode}
}

// utf8Locale reads the locale as POSIX does: the first variable set wins.
func utf8Locale(getenv func(string) string) bool {
	for _, name := range []string{"LC_ALL", "LC_CTYPE", "LANG"} {
		if v := strings.ToLower(getenv(name)); v != "" {
			return strings.Contains(v, "utf-8") || strings.Contains(v, "utf8")
		}
	}
	return false
}

func columnsFrom(getenv func(string) string) int {
	n, err := strconv.Atoi(getenv("COLUMNS"))
	if err != nil || n < 1 || n > maxColumns {
		return defaultColumns
	}
	return n
}
