package view

import (
	"os"

	"golang.org/x/sys/windows"
)

// enableOutput turns on escape sequences in the console, which Bubble Tea
// turns off again while it lends the terminal out.
func enableOutput() (restore func()) {
	h := windows.Handle(os.Stdout.Fd())
	var mode uint32
	if windows.GetConsoleMode(h, &mode) != nil {
		return func() {}
	}
	_ = windows.SetConsoleMode(h, mode|windows.ENABLE_PROCESSED_OUTPUT|windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING)
	return func() { _ = windows.SetConsoleMode(h, mode) }
}

// sizeFd is the descriptor that knows the window size: on Windows the
// screen buffer, not the keyboard.
func sizeFd(int) int { return int(os.Stdout.Fd()) }
