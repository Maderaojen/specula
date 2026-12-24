//go:build !windows

package preview

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// standIn puts a script on PATH in the place of an outside program.
func standIn(t *testing.T, name, script string) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+script+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func TestSlowHEIC(t *testing.T) {
	standIn(t, "heif-convert", "exec sleep 10")
	old := toolTime
	toolTime = 100 * time.Millisecond
	defer func() { toolTime = old }()
	start := time.Now()
	r := open(t, write(t, "a.heic", []byte("\x00\x00\x00\x18ftypheic\x00\x00\x00\x00")))
	if r.Kind != KindInfo || !strings.Contains(r.Note, "30 秒") || time.Since(start) > 5*time.Second {
		t.Errorf("after %v: %+v", time.Since(start), r)
	}
}
