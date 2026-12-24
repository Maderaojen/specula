package deps

import (
	"os"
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

// The install script, with sudo standing in for the real one: it names the
// calling program, hands over the packages and returns apt's result.
func TestInstallCmd(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no apt-get on Windows, so InstallCmd is never offered")
	}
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
