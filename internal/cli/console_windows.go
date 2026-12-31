package cli

import (
	"os"
	"syscall"
)

// enableVirtualTerminalProcessing is the console mode bit under which a
// Windows console obeys ANSI sequences instead of printing them.
const enableVirtualTerminalProcessing = 0x0004

// consoleSupport reads f's console mode and never changes it: a console
// that is not in ANSI mode gets no sequence. Go writes to a console in
// UTF-16, so Unicode shows whatever the code page is.
func consoleSupport(f *os.File) (ansi, unicode bool) {
	var mode uint32
	if err := syscall.GetConsoleMode(syscall.Handle(f.Fd()), &mode); err != nil {
		return false, false // a device that is no console, such as NUL
	}
	return mode&enableVirtualTerminalProcessing != 0, true
}
