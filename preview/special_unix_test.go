//go:build unix

package preview

import (
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/unix"
)

// Opening a pipe nobody writes to would wait for ever.
func TestPipeIsNotRead(t *testing.T) {
	p := filepath.Join(t.TempDir(), "pipe")
	if err := unix.Mkfifo(p, 0o600); err != nil {
		t.Skip(err)
	}
	r := open(t, p)
	if r.Kind != KindInfo || !strings.Contains(r.Note, "管線") {
		t.Errorf("result = %+v", r)
	}
}
