package preview

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Files made to exhaust the memory are opened in a process of their own,
// which stops itself soon after it has taken more than it may.

const (
	hostileFile  = "SPECULA_TEST_FILE"
	hostileLimit = "SPECULA_TEST_MB"
)

func openHostile() {
	most, _ := strconv.ParseUint(os.Getenv(hostileLimit), 10, 64)
	check := func() uint64 {
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		if m.Sys>>20 > most {
			fmt.Printf("stopped at %d MB\n", m.Sys>>20)
			os.Exit(3)
		}
		return m.Sys >> 20
	}
	go func() {
		for {
			check()
			time.Sleep(2 * time.Millisecond)
		}
	}()
	r, err := Open(context.Background(), os.Getenv(hostileFile), DefaultLimits)
	fmt.Printf("took %d MB; kind %d, %d lines, truncated %v, error %v, note %s\n", check(), r.Kind, len(r.Lines), r.Truncated, err, r.Note)
	os.Exit(0)
}

// bounded opens a file and fails if that takes more than mb of memory or 20
// seconds. It returns what the process printed.
func bounded(t *testing.T, name string, data []byte, mb int) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0])
	cmd.Env = append(os.Environ(), hostileFile+"="+write(t, name, data), hostileLimit+"="+strconv.Itoa(mb))
	out, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		err = errors.New("still busy after 20 seconds")
	}
	first, _, _ := strings.Cut(string(out), "\n")
	t.Logf("%s (%d bytes): %s", name, len(data), first)
	if err != nil {
		t.Errorf("%s: %v", name, err)
	}
	return first
}

func TestWideCSV(t *testing.T) {
	bounded(t, "wide.csv", []byte(strings.Repeat("a,", 20000)+"\n"+strings.Repeat("b\n", 5000)), 300)
}
