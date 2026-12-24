// Package deps finds the outside programs a tool runs and installs missing
// ones, where the system has a package manager it knows (apt-get).
package deps

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/Maderaojen/specula/internal/msg"
)

// sbinDirs are searched when a program is not on PATH: on some hosts the
// user's PATH leaves out the sbin directories that hold mkfs and friends.
var sbinDirs = []string{"/usr/local/sbin", "/usr/sbin", "/sbin"}

// Resolve returns the full path of a program, or the name unchanged.
func Resolve(name string) string {
	if isPath(name) {
		return name
	}
	if p, err := exec.LookPath(name); err == nil {
		return p
	}
	if runtime.GOOS == "windows" {
		return name
	}
	for _, d := range sbinDirs {
		p := filepath.Join(d, name)
		if fi, err := os.Stat(p); err == nil && fi.Mode().IsRegular() && fi.Mode()&0o111 != 0 {
			return p
		}
	}
	return name
}

// Have reports whether a program can be found.
func Have(name string) bool { return isPath(name) || Resolve(name) != name }

func isPath(name string) bool {
	return strings.ContainsRune(name, '/') || strings.ContainsRune(name, filepath.Separator)
}

// CanInstall reports whether InstallCmd works here: Linux with apt-get.
// Elsewhere, name the missing program and offer nothing.
func CanInstall() bool { return runtime.GOOS == "linux" && Have("apt-get") }

// installScript runs apt-get in the real terminal and waits for Enter, so
// the user can read the result before the screen comes back.
const installScript = `title=$1 prompt=$2 ok=$3 failed=$4 back=$5; shift 5
printf '\n%s\n\n' "$title"
if sudo -p "$prompt" apt-get install -y "$@"; then
  rc=0; printf '\n%s' "$ok"
else
  rc=$?; printf "\n$failed" "$rc"
fi
printf '%s' "$back"
read -r _
exit "$rc"`

// InstallCmd installs packages with apt-get. app is the name of the
// calling program, shown in the prompts. Run it with tea.ExecProcess: it
// uses the real terminal for the sudo password and apt's output, then
// waits for Enter.
func InstallCmd(app string, pkgs []string) *exec.Cmd {
	args := []string{"-c", installScript, app + "-install",
		msg.T("deps.installing", app, strings.Join(pkgs, " ")),
		msg.T("deps.password", app),
		msg.T("deps.done"),
		msg.T("deps.failed"),
		msg.T("deps.back", app),
	}
	return exec.Command("bash", append(args, pkgs...)...)
}
