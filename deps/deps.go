// Package deps finds the outside programs a tool runs and installs missing
// ones with the package manager of the system: apt-get, dnf, pacman, Homebrew
// or winget.
package deps

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// Resolve returns the full path of a program, or the name unchanged.
func Resolve(name string) string {
	if isPath(name) {
		return name
	}
	if p, err := exec.LookPath(name); err == nil {
		return p
	}
	if p := findIn(moreDirs(), name); p != "" {
		return p
	}
	return name
}

// findIn looks for a program in dirs. A folder that is not an absolute path,
// from a variable that is not set for example, would be one inside the current
// folder, where anybody may have put a program: it is skipped.
func findIn(dirs []string, name string) string {
	for _, d := range dirs {
		if !filepath.IsAbs(d) {
			continue
		}
		p := filepath.Join(d, name)
		if runtime.GOOS == "windows" {
			p += ".exe"
		}
		if fi, err := os.Stat(p); err == nil && fi.Mode().IsRegular() && (runtime.GOOS == "windows" || fi.Mode()&0o111 != 0) {
			return p
		}
	}
	return ""
}

// Have reports whether a program can be found.
func Have(name string) bool { return isPath(name) || Resolve(name) != name }

func isPath(name string) bool {
	return strings.ContainsRune(name, '/') || strings.ContainsRune(name, filepath.Separator)
}
