package cli

import (
	"fmt"
	"io"
	"io/fs"
	"os"
	"strings"
	"time"
)

// progressEvery is the least time between two walk progress lines.
const progressEvery = time.Second

// walkProgress tells the operator a long walk is moving (#472): on a
// terminal only, so piped or captured output is unchanged, and at most once
// per progressEvery. It prints counts and the position of the current
// top-level directory, never a name: estimate prints no path (ADR 0011), so
// no repository text reaches the terminal through it. A nil *walkProgress
// prints nothing.
type walkProgress struct {
	w     io.Writer
	cmd   string
	now   func() time.Time
	last  time.Time
	files int // entries that are not directories
	top   int // top-level directories entered
	tops  int // top-level directories in the root
}

// newWalkProgress returns progress for cmd on stderr when stderr is a
// terminal, else nil.
func newWalkProgress(stderr io.Writer, cmd string, root *os.Root) *walkProgress {
	if !isTerminal(stderr) {
		return nil
	}
	return startWalkProgress(stderr, cmd, topDirs(root), time.Now)
}

func startWalkProgress(w io.Writer, cmd string, tops int, now func() time.Time) *walkProgress {
	return &walkProgress{w: w, cmd: cmd, now: now, last: now(), tops: tops}
}

// isTerminal reports whether w is a character device, as a terminal is.
func isTerminal(w io.Writer) bool {
	f, ok := w.(*os.File)
	if !ok || f == nil {
		return false
	}
	info, err := f.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}

// topDirs counts the root's directories the walk enters; 0 when the root
// cannot be listed, which the walk then reports itself.
func topDirs(root *os.Root) int {
	entries, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		return 0
	}
	n := 0
	for _, e := range entries {
		if e.IsDir() && !skipDirs[e.Name()] {
			n++
		}
	}
	return n
}

// entry counts the walked entry rel and prints a line when progressEvery
// has passed since the last.
func (p *walkProgress) entry(rel string, dir bool) {
	if p == nil {
		return
	}
	switch {
	case dir && rel != "." && !strings.Contains(rel, "/"):
		p.top++
	case !dir:
		p.files++
	}
	t := p.now()
	if t.Sub(p.last) < progressEvery {
		return
	}
	p.last = t
	fmt.Fprintf(p.w, "%s: walking, %d files seen, top-level directory %d of %d\n", p.cmd, p.files, p.top, max(p.tops, p.top))
}

// restart zeroes the counts before the walk runs again (the fail-closed
// rewalk), so no entry is counted twice.
func (p *walkProgress) restart() {
	if p == nil {
		return
	}
	p.files, p.top = 0, 0
}

// step prints the phase a run has reached, such as the tier it measures.
func (p *walkProgress) step(what string) {
	if p == nil {
		return
	}
	p.last = p.now()
	fmt.Fprintf(p.w, "%s: %s\n", p.cmd, what)
}
