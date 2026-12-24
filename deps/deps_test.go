package deps

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Maderaojen/specula/locale"
)

func TestResolve(t *testing.T) {
	if p := Resolve("go"); !filepath.IsAbs(p) {
		t.Errorf("Resolve(go) = %s", p)
	}
	if Have("definitely-not-a-program-xyz") {
		t.Error("Have found a missing program")
	}
}

func TestOnlyAbsoluteFolders(t *testing.T) {
	t.Chdir(t.TempDir())
	file := "tool"
	if runtime.GOOS == "windows" {
		file += ".exe"
	}
	if err := os.Mkdir("bin", 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join("bin", file), nil, 0o755); err != nil {
		t.Fatal(err)
	}
	if p := findIn([]string{"bin", "", "."}, "tool"); p != "" {
		t.Errorf("found %s in a relative folder", p)
	}
	full, err := filepath.Abs("bin")
	if err != nil {
		t.Fatal(err)
	}
	if p := findIn([]string{"bin", full}, "tool"); p != filepath.Join(full, file) {
		t.Errorf("found %q in %s", p, full)
	}
}

// The install script, with sudo standing in for the real one: it names the
// calling program, hands over the packages and returns apt's result.
func TestInstallCmd(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("runs the script of Linux and macOS")
	}
	use(t, managers["linux"][0])
	locale.Use(locale.TraditionalChinese)
	defer locale.Use(locale.English)
	run := func(code string) (string, error) {
		bin := t.TempDir()
		script := "#!/bin/sh\necho \"sudo:$*\"\nexit " + code + "\n"
		if err := os.WriteFile(filepath.Join(bin, "sudo"), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
		cmd := InstallCmd("demo", []string{"poppler-utils", "ffmpeg"})
		cmd.Env = append(os.Environ(), "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"))
		cmd.Stdin = strings.NewReader("\n")
		out, err := cmd.CombinedOutput()
		return string(out), err
	}
	out, err := run("0")
	want := "\n[demo] 安裝 poppler-utils ffmpeg\n\n" +
		"sudo:-p [demo] 安裝套件需要管理員權限，請輸入 %p 的密碼： apt-get install -y poppler-utils ffmpeg\n" +
		"\n✓ 安裝完成。按 Enter 回到 demo…"
	if err != nil || out != want {
		t.Errorf("%v\ngot  %q\nwant %q", err, out, want)
	}
	out, err = run("100")
	if err == nil || !strings.Contains(out, "✗ 安裝失敗（代碼 100）。") {
		t.Errorf("a failure reads %q, %v", out, err)
	}
}

func use(t *testing.T, m manager) {
	old := find
	find = func() (manager, bool) { return m, m.program != "" }
	t.Cleanup(func() { find = old })
}

// The same packages under the names of each system, and no offer for what a
// system does not have.
func TestInstallable(t *testing.T) {
	all := []string{"poppler-utils", "ffmpeg", "libheif-examples"}
	for _, c := range []struct {
		m    manager
		line string
	}{
		{managers["linux"][0], "sudo apt-get install -y poppler-utils ffmpeg libheif-examples"},
		{managers["linux"][1], "sudo dnf install -y poppler-utils ffmpeg-free libheif-tools"},
		{managers["linux"][2], "sudo pacman -S --needed --noconfirm poppler ffmpeg libheif"},
		{managers["darwin"][0], "brew install poppler ffmpeg libheif"},
	} {
		use(t, c.m)
		if _, ok := Installable(all); !ok {
			t.Errorf("%s: not offered", c.m.program)
		}
		if got := InstallLine(all); got != c.line {
			t.Errorf("got  %s\nwant %s", got, c.line)
		}
	}
	use(t, managers["windows"][0])
	if names, ok := Installable([]string{"poppler-utils"}); !ok || names[0] != "oschwartz10612.Poppler" {
		t.Errorf("winget: %v %v", names, ok)
	}
	if _, ok := Installable([]string{"poppler-utils", "libheif-examples"}); ok {
		t.Error("winget is offered for a package it does not have")
	}
	use(t, manager{})
	if _, ok := Installable(all); ok || CanInstall() {
		t.Error("offered without a package manager")
	}
}

// The Windows script, with winget standing in for the real one.
func TestWingetScript(t *testing.T) {
	sh, err := exec.LookPath("pwsh")
	if err != nil {
		if sh, err = exec.LookPath("powershell"); err != nil {
			t.Skip("no PowerShell here")
		}
	}
	for _, code := range []string{"0", "5"} {
		script := "function winget { Write-Host \"winget:$args\"; $global:LASTEXITCODE = " + code + " }\n" +
			wingetScript(managers["windows"][0], []string{"Gyan.FFmpeg"}, "it's on", "DONE", "FAILED %s", "BACK")
		cmd := exec.Command(sh, "-NoProfile", "-Command", script)
		cmd.Stdin = strings.NewReader("\n")
		out, err := cmd.CombinedOutput()
		want := map[string]string{"0": "DONE", "5": "FAILED 5"}[code]
		for _, w := range []string{"it's on", "winget:install --source winget --exact --id Gyan.FFmpeg", want, "BACK"} {
			if !strings.Contains(string(out), w) {
				t.Errorf("%q is missing:\n%s", w, out)
			}
		}
		if (err == nil) != (code == "0") {
			t.Errorf("code %s: %v", code, err)
		}
	}
}
