package preview

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/png"
	"strings"
	"testing"
)

// cancelAfter is a context that is cancelled once it has been asked n
// times: it stops a preview part of the way through.
type cancelAfter struct {
	context.Context
	n int
}

func (c *cancelAfter) Err() error {
	if c.n--; c.n < 0 {
		return context.Canceled
	}
	return nil
}

func TestCancelStopsDecoding(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 1500, 1500))
	for i := range img.Pix {
		img.Pix[i] = byte(i * i >> 7)
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	p := write(t, "big.png", b.Bytes())
	if _, err := Open(&cancelAfter{context.Background(), 5}, p, DefaultLimits); !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v, want cancelled", err)
	}
}

func TestLines(t *testing.T) {
	lim := DefaultLimits
	lim.Lines = 3
	para := ""
	rows := ""
	for i := range 50 {
		para += fmt.Sprintf("<w:p><w:r><w:t>line %d</w:t></w:r></w:p>", i)
		rows += fmt.Sprintf(`<row><c><v>%d</v></c></row>`, i)
	}
	members := map[string]string{}
	for i := range 20 {
		members[fmt.Sprintf("f%02d", i)] = "x"
	}
	cases := map[string][]byte{
		"a.txt":  []byte(strings.Repeat("x\n", 50)),
		"a.go":   []byte(strings.Repeat("// x\n", 50)),
		"a.docx": zipOf(t, map[string]string{"word/document.xml": `<w:document xmlns:w="w">` + para + `</w:document>`}),
		"a.xlsx": zipOf(t, map[string]string{"xl/worksheets/sheet1.xml": `<worksheet><sheetData>` + rows + `</sheetData></worksheet>`}),
		"a.zip":  zipOf(t, members),
	}
	for name, data := range cases {
		r, err := Open(context.Background(), write(t, name, data), lim)
		if err != nil {
			t.Fatal(err)
		}
		if len(r.Lines) != 3 || !r.Truncated {
			t.Errorf("%s: %d lines, truncated %v", name, len(r.Lines), r.Truncated)
		}
		if r.Styled != nil && len(r.Styled) != len(r.Lines) {
			t.Errorf("%s: %d styled lines for %d", name, len(r.Styled), len(r.Lines))
		}
	}
}

type panics struct{ binaryPreviewer }

func (panics) Match(File) bool                                       { return true }
func (panics) Preview(context.Context, File, Limits) (Result, error) { panic("bad data") }

func TestDecoderPanicIsAnError(t *testing.T) {
	old := registry
	registry = []Previewer{panics{}}
	defer func() { registry = old }()
	r := open(t, write(t, "a.bin", []byte("x")))
	if r.Kind != KindInfo || !strings.Contains(r.Note, "bad data") {
		t.Errorf("result = %+v", r)
	}
}

func TestCleanBytesThatAreNotUTF8(t *testing.T) {
	if got := Clean("a\x9b31mb"); got != "a�31mb" {
		t.Errorf("got %q", got)
	}
}

// A picture that says it is enormous is refused before it is decoded.
func TestHugePSD(t *testing.T) {
	head := "8BPS\x00\x01\x00\x00\x00\x00\x00\x00\x00\x03\x00\x01\x00\x00\x00\x01\x00\x00\x00\x08\x00\x03"
	r := open(t, write(t, "a.psd", []byte(head)))
	if r.Kind != KindInfo || !strings.Contains(r.Note, "65536×65536") {
		t.Errorf("kind %v, note %q", r.Kind, r.Note)
	}
}

func TestFolderIsAnError(t *testing.T) {
	if _, err := Open(context.Background(), t.TempDir(), DefaultLimits); err == nil {
		t.Error("previewed a folder")
	}
}
