//go:build !windows

package view

// enableOutput prepares the terminal for escape sequences and returns what
// undoes it; only the Windows console needs it.
func enableOutput() (restore func()) { return func() {} }

// sizeFd is the descriptor that knows the window size.
func sizeFd(stdin int) int { return stdin }
