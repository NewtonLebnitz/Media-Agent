package picore

import (
	"golang.org/x/sys/windows"
	"os"
)

// Raw input is independent from VT processing on the output handle.
func terminalOutput() func() {
	h := windows.Handle(os.Stderr.Fd())
	var mode uint32
	if windows.GetConsoleMode(h, &mode) == nil && mode&windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING == 0 &&
		windows.SetConsoleMode(h, mode|windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING) == nil {
		return func() { _ = windows.SetConsoleMode(h, mode) }
	}
	return func() {}
}
