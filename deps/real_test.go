package deps

import (
	"os"
	"strings"
	"testing"
)

// Really installs a package, so only where that is wanted: the workflow
// install.yml, on machines that are thrown away.
func TestRealInstall(t *testing.T) {
	if os.Getenv("SPECULA_REAL_INSTALL") == "" {
		t.Skip("SPECULA_REAL_INSTALL is not set")
	}
	pkgs := []string{"poppler-utils"}
	if _, ok := Installable(pkgs); !ok {
		t.Fatal("not offered here")
	}
	t.Log(InstallLine(pkgs))
	cmd := InstallCmd("specula", pkgs)
	cmd.Stdin = strings.NewReader("\n")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	for _, program := range []string{"pdftotext", "pdfinfo"} {
		if !Have(program) {
			t.Errorf("%s is not found after installing, without a new terminal\n%s", program, out)
		}
	}
}
