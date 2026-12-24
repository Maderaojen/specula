package panel

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
)

// Draw in colour, as in a terminal: widths and resets matter then.
func TestMain(m *testing.M) {
	lipgloss.SetColorProfile(termenv.TrueColor)
	os.Exit(m.Run())
}

func put(t *testing.T, dir, name, body string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

var colour = regexp.MustCompile(`\x1b\[[0-9;]*m`)

// render draws path and checks what holds for every panel: it fits, and
// colours are the only control characters.
func render(t *testing.T, path string, w, h int) string {
	t.Helper()
	lines, err := Render(context.Background(), path, w, h)
	if err != nil {
		t.Fatal(err)
	}
	if len(lines) > h {
		t.Errorf("%d×%d: %d lines", w, h, len(lines))
	}
	for i, l := range lines {
		if n := ansi.StringWidth(l); n > w {
			t.Errorf("%d×%d: line %d is %d cells: %q", w, h, i, n, l)
		}
		if strings.Contains(l, "\x1b") && !strings.HasSuffix(l, "\x1b[0m") {
			t.Errorf("line %d leaves its colours on: %q", i, l)
		}
		for _, r := range colour.ReplaceAllString(l, "") {
			if r < 32 || r == 0x7f || (r >= 0x80 && r < 0xa0) || r == '\u202e' {
				t.Errorf("line %d holds %U: %q", i, r, l)
			}
		}
	}
	return ansi.Strip(strings.Join(lines, "\n"))
}

func want(t *testing.T, got string, parts ...string) {
	t.Helper()
	for _, p := range parts {
		if !strings.Contains(got, p) {
			t.Errorf("no %q in:\n%s", p, got)
		}
	}
}

func picture(t *testing.T, w, h int) string {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for i := range img.Pix {
		img.Pix[i] = 255
	}
	img.Set(0, 0, color.RGBA{255, 0, 0, 255})
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func TestFitsEverySize(t *testing.T) {
	d := t.TempDir()
	put(t, d, "README.md", "# 標題\n\n"+strings.Repeat("很長的一段中文說明 with English 混在一起 👩\u200d👩\u200d👧 ❤\ufe0f ", 30))
	put(t, d, "main.go", "package main\n\n// "+strings.Repeat("寬字元", 50)+"\nfunc main() {}\n")
	put(t, d, "表格.csv", "品名,說明\n螺絲,"+strings.Repeat("寬", 60)+"\n")
	put(t, d, "wide.png", picture(t, 300, 40))
	put(t, d, "tall.png", picture(t, 3, 500))
	put(t, d, "blob.bin", "\x00\x01\x02")
	put(t, d, "資料夾/inner.txt", "x")
	paths := []string{d}
	des, _ := os.ReadDir(d)
	for _, e := range des {
		paths = append(paths, filepath.Join(d, e.Name()))
	}
	for _, p := range paths {
		for _, w := range []int{1, 2, 7, 24, 40, 200} {
			for _, h := range []int{1, 2, 3, 4, 9, 40} {
				render(t, p, w, h)
			}
		}
	}
	if lines, err := Render(context.Background(), d, 0, 10); lines != nil || err != nil {
		t.Errorf("no width = %q, %v", lines, err)
	}
}

func TestTextWraps(t *testing.T) {
	p := put(t, t.TempDir(), "notes.txt", strings.Repeat("裝潢", 15)+"\nend\n")
	got := render(t, p, 20, 20)
	// 60 cells in a 20-cell panel: three full lines, then the next one.
	want(t, got, "notes.txt\nText (UTF-8) · 95 B", "\n\n"+strings.Repeat(strings.Repeat("裝潢", 5)+"\n", 3)+"end")
}

func TestWordsAndFactsBreakBetween(t *testing.T) {
	p := put(t, t.TempDir(), "notes.txt", "Look at files in a terminal\n")
	when := time.Date(2026, 1, 2, 3, 4, 0, 0, time.Local)
	if err := os.Chtimes(p, when, when); err != nil {
		t.Fatal(err)
	}
	if got, want := render(t, p, 20, 20), "notes.txt\nText (UTF-8) · 28 B\n2026-01-02 03:04\n\nLook at files in a\nterminal"; got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

func TestWrappedCodeKeepsItsColour(t *testing.T) {
	p := put(t, t.TempDir(), "a.go", "package a\n\n// "+strings.Repeat("comment ", 20)+"\n")
	lines, err := Render(context.Background(), p, 30, 20)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, l := range lines {
		if strings.Contains(l, "comment") {
			n++
			if !strings.HasPrefix(l, "\x1b[") {
				t.Errorf("a wrapped piece lost its colour: %q", l)
			}
		}
	}
	if n < 5 {
		t.Errorf("%d pieces", n)
	}
}

func TestTableIsCutNotWrapped(t *testing.T) {
	p := put(t, t.TempDir(), "a.csv", "name,about\nbolt,"+strings.Repeat("long ", 20)+"\nnut,x\n")
	got := strings.Split(render(t, p, 44, 20), "\n")
	if len(got) != 7 || !strings.HasPrefix(got[6], "nut") || !strings.HasSuffix(got[5], "…") {
		t.Errorf("table:\n%s", strings.Join(got, "\n"))
	}
}

func TestPicture(t *testing.T) {
	d := t.TempDir()
	lines, err := Render(context.Background(), put(t, d, "wide.png", picture(t, 400, 200)), 80, 30)
	if err != nil {
		t.Fatal(err)
	}
	// 2:1 at 80 cells wide is 40 pixels high: 20 rows under the 3-line head.
	if len(lines) != 23 || strings.Count(lines[3], "▀") != 80 {
		t.Errorf("%d lines, first row %q", len(lines), lines[3])
	}
	want(t, ansi.Strip(lines[1]), "PNG picture · 400 × 200 · ")
	icon := render(t, put(t, d, "icon.png", picture(t, 8, 8)), 40, 30)
	if n := strings.Count(icon, "▀"); n != 8*4 {
		t.Errorf("an 8×8 icon took %d cells, want 32", n)
	}
}

func TestFolder(t *testing.T) {
	d := t.TempDir()
	put(t, d, "readme.txt", "the worse one")
	put(t, d, "README.md", "# Project\n\nWhat it is.\n")
	put(t, d, "src/a.go", "")
	put(t, d, ".hidden", "")
	for i := range 20 {
		put(t, d, fmt.Sprintf("file%02d", i), "")
	}
	when := time.Date(2026, 1, 2, 3, 4, 0, 0, time.Local)
	if err := os.Chtimes(d, when, when); err != nil {
		t.Fatal(err)
	}
	got := render(t, d, 80, 20)
	want(t, got, "1 folder · 22 files · 1 hidden · modified 2026-01-02 03:04", "\n\nsrc/\nfile00\n", "…and 19 more", "── README.md ──\n# Project\n\nWhat it is.")
	if strings.Contains(got, "the worse one") {
		t.Error("shows readme.txt rather than README.md")
	}
	want(t, render(t, filepath.Join(d, "src"), 80, 20), "1 file ·", "a.go")

	empty := t.TempDir()
	want(t, render(t, empty, 80, 20), "(empty) · modified")
}

func TestHugeFolder(t *testing.T) {
	if testing.Short() || runtime.GOOS == "windows" {
		t.Skip("creates many files")
	}
	d := t.TempDir()
	for i := range maxEntries + 300 {
		put(t, d, fmt.Sprintf("f%06d", i), "")
	}
	want(t, render(t, d, 60, 8), "+ files", "+ more")
}

// A file far larger than any panel is not read through.
func TestHugeFile(t *testing.T) {
	d := t.TempDir()
	p := put(t, d, "big.log", strings.Repeat("a line of the log\n", 5000))
	if err := os.Truncate(p, 1<<40); err != nil { // sparse
		t.Skip("no sparse files here:", err)
	}
	start := time.Now()
	got := render(t, p, 40, 10)
	want(t, got, "a line of the log", "1.0 TB")
	if took := time.Since(start); took > 5*time.Second {
		t.Errorf("took %v", took)
	}
	one := put(t, d, "one-line.txt", strings.Repeat("寬", 3<<20))
	if n := strings.Count(render(t, one, 40, 10), "\n") + 1; n != 10 {
		t.Errorf("one long line fills %d of 10 lines", n)
	}
}

func TestUnreadable(t *testing.T) {
	d := t.TempDir()
	want(t, render(t, filepath.Join(d, "gone"), 60, 9), "No longer there")
	if runtime.GOOS == "windows" {
		t.Skip("file modes do not stop reading on Windows")
	}
	if os.Getuid() == 0 {
		t.Skip("root reads everything")
	}
	p := put(t, d, "secret.txt", "secret")
	sub := filepath.Dir(put(t, d, "locked/x", ""))
	for _, x := range []string{p, sub} {
		if err := os.Chmod(x, 0); err != nil {
			t.Fatal(err)
		}
		defer os.Chmod(x, 0o755)
		want(t, render(t, x, 60, 9), filepath.Base(x), "You do not have permission")
	}
}

func TestLinks(t *testing.T) {
	d := t.TempDir()
	put(t, d, "real/a.txt", "hello")
	link := func(to, name string) string {
		p := filepath.Join(d, name)
		if err := os.Symlink(to, p); err != nil {
			t.Skip("cannot make links here:", err)
		}
		return p
	}
	target, shown := "missing\x1b[31m", "missing�[31m"
	if runtime.GOOS == "windows" {
		target, shown = "missing", "missing" // no control characters in paths
	}
	want(t, render(t, link(target, "broken"), 90, 9), "points to something that does not exist: "+shown)
	want(t, render(t, link("real", "todir"), 60, 9), "1 file", "a.txt")
	want(t, render(t, link(filepath.Join("real", "a.txt"), "tofile"), 60, 9), "hello")
	want(t, render(t, d, 60, 12), "2 folders", "todir/ →", "broken →")
}

func TestControlCharacters(t *testing.T) {
	d := t.TempDir()
	evil := "ok\x1b]0;title\x07\x1b[2J\u009b31m\u202e end\n" + strings.Repeat("plain text\n", 20)
	want(t, render(t, put(t, d, "a.txt", evil), 60, 9), "ok�]0;title")
	if runtime.GOOS == "windows" {
		return // such names cannot exist
	}
	put(t, d, "x/n\x1b[31m\nb", "")
	put(t, d, "x/README", evil)
	if runtime.GOOS != "darwin" { // which only takes UTF-8 names
		want(t, render(t, put(t, d, "bad\x9b\xff.txt", "hi"), 60, 9), "bad��.txt")
	}
	want(t, render(t, filepath.Join(d, "x"), 60, 20), "n�[31m�b", "ok�]0;title")
	render(t, d, 60, 20)
}

func TestCancel(t *testing.T) {
	d := t.TempDir()
	put(t, d, "README.md", "x")
	p := put(t, d, "a.png", picture(t, 50, 50))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	for _, path := range []string{d, p} {
		if lines, err := Render(ctx, path, 40, 10); lines != nil || !errors.Is(err, context.Canceled) {
			t.Errorf("cancelled = %q, %v", lines, err)
		}
	}
}

// A picture that takes hundreds of megabytes is left to the person to open.
func TestHugePictureIsNotDecoded(t *testing.T) {
	var b bytes.Buffer
	b.WriteString("\x89PNG\r\n\x1a\n")
	chunk := func(kind string, data []byte) {
		binary.Write(&b, binary.BigEndian, uint32(len(data)))
		sum := crc32.ChecksumIEEE(append([]byte(kind), data...))
		b.WriteString(kind)
		b.Write(data)
		binary.Write(&b, binary.BigEndian, sum)
	}
	head := binary.BigEndian.AppendUint32(nil, 10900)
	head = binary.BigEndian.AppendUint32(head, 10900)
	chunk("IHDR", append(head, 16, 6, 0, 0, 0)) // 16 bits, RGBA
	chunk("IDAT", []byte{0x78, 0x9C})
	p := put(t, t.TempDir(), "huge.png", b.String())

	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	out := render(t, p, 60, 20)
	runtime.ReadMemStats(&after)
	mb := (after.TotalAlloc - before.TotalAlloc) >> 20
	t.Logf("%d MB", mb)
	if mb > 50 || !strings.Contains(out, "too large (10900×10900)") {
		t.Errorf("%d MB, panel %q", mb, out)
	}
}
