//go:build !unix

package termimg

// The Windows console does not report pixel sizes.
func cellSize(int) (Cell, bool) { return Cell{}, false }
