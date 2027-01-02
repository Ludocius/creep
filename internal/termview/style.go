package termview

import (
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/Ludocius/creep/internal/config"
	"github.com/Ludocius/creep/internal/terminal"
)

// Info is what the operating system says about an output.
type Info struct {
	TTY  bool // a terminal, not just a character device
	ANSI bool // it obeys ANSI sequences
	UTF8 bool // it shows Unicode whatever the locale says
	// Width is its columns, 0 when it does not say.
	Width int
}

// Style is how much of the terminal look (#809) an output gets.
type Style struct {
	TTY     bool // a terminal: outside CI, scan prints its summary, not the full text
	CI      bool // a CI run, whose stdout keeps the full text even on a terminal
	Live    bool // ANSI may be written: the progress trail and the banner
	Color   bool
	Unicode bool
	Width   int
}

// Widths of a terminal that does not say its own: an exported COLUMNS is
// believed, within reason, and without one it is taken as 80.
const (
	defaultColumns = 80
	maxColumns     = 1000
)

// NewStyle decides the look of an output from what the operating system says
// about it and the environment. TERM=dumb, a CI variable or a terminal
// without ANSI turns animation and color off; NO_COLOR turns off color alone.
// Nothing the scanned repository holds is read.
func NewStyle(info Info, getenv func(string) string) Style {
	ci := config.InCI(getenv)
	live := info.TTY && info.ANSI && getenv("TERM") != "dumb" && !ci
	return Style{
		TTY: info.TTY, CI: ci, Live: live, Color: live && getenv("NO_COLOR") == "",
		Unicode: info.UTF8 || utf8Locale(getenv), Width: widthOf(info.Width, getenv),
	}
}

// Detect asks the operating system about w; only an open file can be a
// terminal.
func Detect(w io.Writer) Info {
	f, ok := w.(*os.File)
	if !ok {
		return Info{}
	}
	info, ok := terminal.Look(f)
	return Info{TTY: ok, ANSI: info.ANSI, UTF8: info.Unicode, Width: info.Columns}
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
