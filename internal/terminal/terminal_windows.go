package terminal

import (
	"os"

	"golang.org/x/sys/windows" //nolint:depguard // console queries only; linkcheck holds creep to them (ADR 0049)
)

// Look asks f; ok is false when f is no console, such as NUL. It never
// changes the console's mode: one that is not in ANSI mode gets no
// sequence. Go writes to a console in UTF-16, so Unicode shows whatever the
// code page is.
func Look(f *os.File) (info Info, ok bool) {
	conn, err := f.SyscallConn()
	if err != nil {
		return Info{}, false
	}
	_ = conn.Control(func(fd uintptr) {
		var mode uint32
		if windows.GetConsoleMode(windows.Handle(fd), &mode) != nil {
			return
		}
		info, ok = Info{ANSI: mode&windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING != 0, Unicode: true}, true
		var screen windows.ConsoleScreenBufferInfo
		if windows.GetConsoleScreenBufferInfo(windows.Handle(fd), &screen) == nil {
			info.Columns = int(screen.Window.Right) - int(screen.Window.Left) + 1
		}
	})
	return info, ok
}
