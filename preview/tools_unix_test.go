//go:build !windows

package preview

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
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

func TestDocOnlyWhenOpened(t *testing.T) {
	if runtime.GOOS == "darwin" {
		t.Skip("macOS reads .doc itself")
	}
	standIn(t, "antiword", "echo the text")
	p := write(t, "a.doc", []byte("\xD0\xCF\x11\xE0\xA1\xB1\x1A\xE1"))
	if r := open(t, p); r.Kind != KindText || joined(r) != "the text" {
		t.Errorf("opened: %+v", r)
	}
	lim := DefaultLimits
	lim.Lines = 20
	r, err := Open(context.Background(), p, lim)
	if err != nil || r.Kind != KindInfo || !strings.Contains(r.Note, "開啟檔案") {
		t.Errorf("in a panel: %+v, %v", r, err)
	}
}
