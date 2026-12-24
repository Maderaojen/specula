package preview

import (
	"os"
	"path/filepath"
	"testing"
)

// A name that starts with "-" would be an option to an outside program.
func TestNameLikeAnOption(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.WriteFile("-help.pdf", []byte("%PDF-1.4"), 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := Stat("-help.pdf")
	if err != nil {
		t.Fatal(err)
	}
	if want := "." + string(filepath.Separator) + "-help.pdf"; f.Path != want {
		t.Errorf("path given to programs: got %q, want %q", f.Path, want)
	}
	if f.Name != "-help.pdf" {
		t.Errorf("name shown: got %q", f.Name)
	}
}
