package deps

import (
	"os/exec"
	"runtime"
	"slices"
	"strings"

	"github.com/Maderaojen/specula/internal/msg"
)

// manager is a package manager. Packages are asked for by their Debian name.
type manager struct {
	program string
	install []string // the command, without the packages
	root    bool     // needs sudo
	// names translates Debian names; one that is not here cannot be installed.
	// nil: they are Debian names already.
	names map[string]string
}

var managers = map[string][]manager{
	"linux": {
		{"apt-get", []string{"apt-get", "install", "-y"}, true, nil},
		{"dnf", []string{"dnf", "install", "-y"}, true, map[string]string{
			"poppler-utils": "poppler-utils", "antiword": "antiword", "ffmpeg": "ffmpeg-free", "libheif-examples": "libheif-tools"}},
		{"pacman", []string{"pacman", "-S", "--needed", "--noconfirm"}, true, map[string]string{
			"poppler-utils": "poppler", "antiword": "antiword", "ffmpeg": "ffmpeg", "libheif-examples": "libheif"}},
	},
	"darwin": {
		{"brew", []string{"brew", "install"}, false, map[string]string{
			"poppler-utils": "poppler", "ffmpeg": "ffmpeg", "libheif-examples": "libheif"}},
	},
	"windows": {
		// --source: otherwise winget first wants the terms of the Microsoft Store accepted.
		{"winget", []string{"winget", "install", "--source", "winget", "--exact", "--id"}, false, map[string]string{
			"poppler-utils": "oschwartz10612.Poppler", "ffmpeg": "Gyan.FFmpeg"}},
	},
}

// find is the package manager of this system; tests replace it.
var find = func() (manager, bool) {
	for _, m := range managers[runtime.GOOS] {
		if Have(m.program) {
			return m, true
		}
	}
	return manager{}, false
}

// CanInstall reports whether InstallCmd takes any Debian package: Linux with
// apt-get. For given packages on any system, ask Installable.
func CanInstall() bool {
	m, ok := find()
	return ok && m.names == nil
}

// Installable gives the names that packages, which have Debian names, have on
// this system. ok is false when it cannot install all of them.
func Installable(pkgs []string) (names []string, ok bool) {
	m, ok := find()
	if !ok || len(pkgs) == 0 {
		return nil, false
	}
	for _, p := range pkgs {
		if m.names != nil {
			if p, ok = m.names[p]; !ok {
				return nil, false
			}
		}
		if !slices.Contains(names, p) {
			names = append(names, p)
		}
	}
	return names, true
}

// InstallLine is the command InstallCmd runs, to show it.
func InstallLine(pkgs []string) string {
	m, _ := find()
	names, _ := Installable(pkgs)
	line := strings.Join(slices.Concat(m.install, names), " ")
	if m.root {
		line = "sudo " + line
	}
	return line
}

// installScript runs its arguments in the real terminal and waits for Enter,
// so the user can read the result before the screen comes back.
const installScript = `title=$1 ok=$2 failed=$3 back=$4; shift 4
printf '\n%s\n\n' "$title"
if "$@"; then
  rc=0; printf '\n%s' "$ok"
else
  rc=$?; printf "\n$failed" "$rc"
fi
printf '%s' "$back"
read -r _
exit "$rc"`

// InstallCmd installs packages, which have Debian names. app is the name of
// the calling program, shown in the prompts. Run it with tea.ExecProcess: it
// uses the real terminal for the sudo password and the package manager's
// output, then waits for Enter.
func InstallCmd(app string, pkgs []string) *exec.Cmd {
	m, _ := find()
	names, _ := Installable(pkgs)
	title := msg.T("deps.installing", app, strings.Join(names, " "))
	done, failed, back := msg.T("deps.done"), msg.T("deps.failed"), msg.T("deps.back", app)
	if m.program == "winget" {
		return exec.Command("powershell", "-NoProfile", "-Command", wingetScript(m, names, title, done, failed, back))
	}
	args := []string{"-c", installScript, app + "-install", title, done, failed, back}
	if m.root {
		args = append(args, "sudo", "-p", msg.T("deps.password", app))
	}
	args = append(args, Resolve(m.install[0]))
	if m.root {
		args[len(args)-1] = m.install[0] // sudo has a PATH of its own
	}
	return exec.Command("bash", slices.Concat(args, m.install[1:], names)...)
}

func wingetScript(m manager, names []string, title, done, failed, back string) string {
	quote := func(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }
	lines := []string{"Write-Host ''", "Write-Host " + quote(title), "Write-Host ''", "$rc = 0"}
	for _, n := range names {
		lines = append(lines, "& "+strings.Join(m.install, " ")+" "+quote(n), "if ($LASTEXITCODE -ne 0) { $rc = $LASTEXITCODE }")
	}
	return strings.Join(append(lines,
		"Write-Host ''",
		"if ($rc -eq 0) { Write-Host -NoNewline "+quote(done)+" } else { Write-Host -NoNewline "+quote(failed)+".Replace('%s', [string]$rc) }",
		"Write-Host -NoNewline "+quote(back), "[void][Console]::ReadLine()", "exit $rc"), "\n")
}
