//go:build unix

package terminal

import (
	"os"

	"golang.org/x/sys/unix" //nolint:depguard // TIOCGWINSZ only; linkcheck holds creep to it (ADR 0049)
)

// Look asks f; ok is false when f is no terminal: the null device is a
// character device too, but only a terminal has a window size. One that
// names itself in TERM obeys ANSI sequences (the caller refuses TERM=dumb),
// and its locale, not the system, says whether it shows Unicode.
func Look(f *os.File) (info Info, ok bool) {
	conn, err := f.SyscallConn()
	if err != nil {
		return Info{}, false
	}
	_ = conn.Control(func(fd uintptr) {
		size, err := unix.IoctlGetWinsize(int(fd), unix.TIOCGWINSZ)
		if err != nil {
			return
		}
		info, ok = Info{Columns: int(size.Col), ANSI: os.Getenv("TERM") != ""}, true
	})
	return info, ok
}
