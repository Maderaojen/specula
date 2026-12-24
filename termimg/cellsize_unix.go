//go:build unix

package termimg

import "golang.org/x/sys/unix"

func cellSize(fd int) (Cell, bool) {
	ws, err := unix.IoctlGetWinsize(fd, unix.TIOCGWINSZ)
	if err != nil || ws.Col == 0 || ws.Row == 0 {
		return Cell{}, false
	}
	return Cell{W: int(ws.Xpixel) / int(ws.Col), H: int(ws.Ypixel) / int(ws.Row)}, true
}
