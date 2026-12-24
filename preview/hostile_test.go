package preview

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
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

func xlsxOf(t *testing.T, sheet string) []byte {
	return zipOf(t, map[string]string{"xl/worksheets/sheet1.xml": `<worksheet><sheetData>` + sheet + `</sheetData></worksheet>`})
}

func TestFarCell(t *testing.T) {
	for _, ref := range []string{"ZZZZZZZ1", "ZZZZZZZZZZZZZZZZZZZZZZZZ1"} {
		bounded(t, "far.xlsx", xlsxOf(t, `<row r="1"><c r="A1"><v>1</v></c><c r="`+ref+`"><v>2</v></c></row>`), 200)
	}
}

func TestWideCSV(t *testing.T) {
	bounded(t, "wide.csv", []byte(strings.Repeat("a,", 20000)+"\n"+strings.Repeat("b\n", 5000)), 300)
}

func TestDeepXML(t *testing.T) {
	deep := strings.Repeat("<a>", 10<<20)
	bounded(t, "deep.docx", zipOf(t, map[string]string{"word/document.xml": deep}), 200)
	bounded(t, "deep.odt", zipOf(t, map[string]string{"content.xml": deep}), 200)
	bounded(t, "deep.xlsx", xlsxOf(t, deep), 200)
	bounded(t, "strings.xlsx", zipOf(t, map[string]string{"xl/sharedStrings.xml": deep, "xl/worksheets/sheet1.xml": "<a/>"}), 200)
}

func TestManyAttributes(t *testing.T) {
	bounded(t, "attributes.docx", zipOf(t, map[string]string{"word/document.xml": "<a " + strings.Repeat(`a="" `, 6<<20) + "/>"}), 300)
}

// Many cells on one line, and many cells that hold the same long text.
func TestManyCells(t *testing.T) {
	bounded(t, "cells.docx", zipOf(t, map[string]string{"word/document.xml": "<tr>" + strings.Repeat("<tc></tc>", 2<<20) + "</tr>"}), 400)
	bounded(t, "same.xlsx", zipOf(t, map[string]string{
		"xl/sharedStrings.xml":     "<sst><si><t>" + strings.Repeat("a", 1<<20-100) + "\u200b</t></si></sst>",
		"xl/worksheets/sheet1.xml": "<sheetData>" + strings.Repeat("<row>"+strings.Repeat(`<c t="s"><v>0</v></c>`, 100)+"</row>", 1000) + "</sheetData>",
	}), 400)
}

func TestManySlides(t *testing.T) {
	slides := map[string]string{}
	for i := range 40 {
		slides[fmt.Sprintf("ppt/slides/slide%d.xml", i)] = "<a>" + strings.Repeat("<p><t>a</t></p>", 1<<19) + "</a>"
	}
	bounded(t, "slides.pptx", zipOf(t, slides), 400)
}

// Indenting puts every number on a line of its own, far to the right.
func TestDeepJSON(t *testing.T) {
	const deep = 9000
	bounded(t, "deep.json", []byte(strings.Repeat("[", deep)+strings.Repeat("1,", 1<<19)+"1"+strings.Repeat("]", deep)), 400)
}

// psdOf is a Photoshop file: the header, then the sections as they are given.
func psdOf(version, channels uint16, w, h uint32, depth, mode uint16, sections ...any) []byte {
	var b bytes.Buffer
	b.WriteString("8BPS")
	for _, v := range append([]any{version, [6]byte{}, channels, h, w, depth, mode}, sections...) {
		binary.Write(&b, binary.BigEndian, v)
	}
	return b.Bytes()
}

func TestPSDSizes(t *testing.T) {
	none := uint32(0)
	for name, data := range map[string][]byte{
		"colours.psd":  psdOf(1, 3, 1, 1, 8, 3, uint32(1<<32-1)),
		"resource.psd": psdOf(1, 3, 1, 1, 8, 3, none, uint32(100), []byte("8BIM\x04\x04\x00\x00"), uint32(1<<32-1)),
		"layers.psb":   psdOf(2, 3, 1, 1, 8, 3, none, none, uint64(100), uint64(0), none, []byte("8BIMLMsk"), uint64(1<<46), [100]byte{}),
		"channels.psd": psdOf(1, 56, 10000, 10000, 32, 3, none, none, none, uint16(0)),
		"packbits.psb": psdOf(2, 3, 1, 100, 8, 3, none, none, uint64(0), uint16(1), bytes.Repeat([]byte{255}, 1200)),
	} {
		bounded(t, name, data, 200)
	}
}

// jpegWith is a small JPEG with a TIFF structure as its EXIF data.
func jpegWith(t *testing.T, tiff []byte) []byte {
	var b bytes.Buffer
	if err := jpeg.Encode(&b, image.NewGray(image.Rect(0, 0, 8, 4)), nil); err != nil {
		t.Fatal(err)
	}
	app := append([]byte("Exif\x00\x00"), tiff...)
	head := binary.BigEndian.AppendUint16([]byte{0xFF, 0xD8, 0xFF, 0xE1}, uint16(len(app)+2))
	return append(append(head, app...), b.Bytes()[2:]...)
}

// tiffDir is a TIFF directory of tags (id, type, count, value or offset),
// and where the next directory is.
func tiffDir(next uint32, tags ...[4]uint32) []byte {
	b := binary.LittleEndian.AppendUint16(nil, uint16(len(tags)))
	for _, tag := range tags {
		b = binary.LittleEndian.AppendUint16(b, uint16(tag[0]))
		b = binary.LittleEndian.AppendUint16(b, uint16(tag[1]))
		b = binary.LittleEndian.AppendUint32(b, tag[2])
		b = binary.LittleEndian.AppendUint32(b, tag[3])
	}
	return binary.LittleEndian.AppendUint32(b, next)
}

func TestExifSizes(t *testing.T) {
	head := "II*\x00\x08\x00\x00\x00"
	turn := [4]uint32{0x112, 3, 1, 6}
	// Two directories that each name the other as the next.
	loop := head + string(tiffDir(26, turn)) + string(tiffDir(8, turn))
	// A count whose size is 4 bytes once multiplied in 32 bits.
	count := head + string(tiffDir(0, [4]uint32{0x112, 4, 1<<30 + 1, 0}))
	// Many values, all of them the same 60 KB.
	var tags [][4]uint32
	for range 4000 {
		tags = append(tags, [4]uint32{0x112, 1, 60000, 0})
	}
	same := append([]byte(head), tiffDir(0, tags...)...)
	same = append(same, make([]byte, 65000-len(same))...)
	for name, tiff := range map[string][]byte{"loop.jpg": []byte(loop), "count.jpg": []byte(count), "same.jpg": same} {
		if out := bounded(t, name, jpegWith(t, tiff), 200); !strings.Contains(out, "kind 1") {
			t.Errorf("%s is not shown: %s", name, out)
		}
	}
	r := open(t, write(t, "turned.jpg", jpegWith(t, []byte(head+string(tiffDir(0, turn))))))
	if r.Kind != KindImage || r.Image.Bounds().Dx() != 4 {
		t.Errorf("a photo taken sideways is not turned: %+v", r)
	}
}
