package cli

import (
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/Ludocius/creep/internal/config"
	"github.com/Ludocius/creep/internal/terminal"
)

// termInfo is what the operating system says about an output.
type termInfo struct {
	tty  bool // a terminal, not just a character device
	ansi bool // it obeys ANSI sequences
	utf8 bool // it shows Unicode whatever the locale says
	// width is its columns, 0 when it does not say.
	width int
}

// termStyle is how much of the terminal look (#809) an output gets.
type termStyle struct {
	tty     bool // a terminal: outside CI, scan prints its summary, not the full text
	ci      bool // a CI run, whose stdout keeps the full text even on a terminal
	live    bool // ANSI may be written: the progress trail and the banner
	color   bool
	unicode bool
	width   int
}

// Widths of a terminal that does not say its own: an exported COLUMNS is
// believed, within reason, and without one it is taken as 80.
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
	ci := config.InCI(getenv)
	live := info.tty && info.ansi && getenv("TERM") != "dumb" && !ci
	return termStyle{
		tty: info.tty, ci: ci, live: live, color: live && getenv("NO_COLOR") == "",
		unicode: info.utf8 || utf8Locale(getenv), width: widthOf(info.width, getenv),
	}
}

func detectTerminal(w io.Writer) termInfo {
	f, ok := w.(*os.File)
	if !ok {
		return termInfo{}
	}
	info, ok := terminal.Look(f)
	return termInfo{tty: ok, ansi: info.ANSI, utf8: info.Unicode, width: info.Columns}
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

// widthOf is the terminal's own answer, then COLUMNS, then 80.
func widthOf(asked int, getenv func(string) string) int {
	if asked > 0 {
		return min(asked, maxColumns)
	}
	n, err := strconv.Atoi(getenv("COLUMNS"))
	if err != nil || n < 1 || n > maxColumns {
		return defaultColumns
	}
	return n
}
