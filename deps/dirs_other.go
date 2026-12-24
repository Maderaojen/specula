//go:build !windows

package deps

import "runtime"

// moreDirs are searched when a program is not on PATH. On some Linux hosts the
// user's PATH leaves out the sbin directories that hold mkfs and friends; on a
// Mac, a program started outside a login shell does not have Homebrew's.
func moreDirs() []string {
	if runtime.GOOS == "darwin" {
		return []string{"/opt/homebrew/bin", "/usr/local/bin", "/usr/sbin", "/sbin"}
	}
	return []string{"/usr/local/sbin", "/usr/sbin", "/sbin"}
}
