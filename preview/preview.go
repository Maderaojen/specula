// Package preview turns a file into something a terminal can show: lines of
// text, an image, or a few facts about the file. It knows formats, not
// screens; package view draws what it returns, and package panel fits it
// beside a list.
//
// Each format is a Previewer in an ordered registry. The first one whose
// Match accepts the file produces the Result, so specific formats come
// before general ones and the binary fallback comes last. A format that
// needs an outside program says so through Deps; when one is missing,
// Open returns a Missing result naming the package to install, and the
// screen can offer to install it.
//
// Everything in a Result is safe to print: Clean has replaced what a
// terminal would act on.
package preview

import (
	"context"
	"errors"
	"fmt"
	"image"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Maderaojen/specula/deps"
	"github.com/Maderaojen/specula/internal/msg"
)

// Kind is what a Result holds.
type Kind int

const (
	KindText    Kind = iota // Lines (and maybe Styled)
	KindImage               // Image
	KindInfo                // Info only: the file cannot be shown
	KindMissing             // a needed program is missing: Deps
)

// Dep is an outside program a previewer runs, and the package that has it.
type Dep struct {
	Program string
	Package string
}

// File is the file being previewed, with its first bytes for sniffing.
type File struct {
	Path string
	Name string
	Ext  string // lower case, with the dot: ".jpg"
	Size int64
	Mod  time.Time
	Head []byte // up to SniffBytes from the start
	// Special is set for a device, a pipe or a socket: it is never read.
	Special bool
}

// Result is a preview.
type Result struct {
	Kind   Kind
	Format string   // human name: "Text (Big5)", "JPEG picture", "Word document"
	Lines  []string // plain text, one line each, control characters removed
	Styled []string // the same lines with ANSI colour, or nil
	Image  image.Image
	Info   []string // label/value facts, "label\tvalue"
	Note   string   // a caveat: "Text only; …"
	Deps   []Dep    // for KindMissing
	// Truncated is set when only the start of a large file was read.
	Truncated bool
	// Aligned is set when the lines form columns: cut long ones rather than
	// wrap them.
	Aligned bool
}

// Previewer handles one family of formats.
type Previewer interface {
	Name() string
	Match(f File) bool
	Deps() []Dep // outside programs needed; nil when pure Go
	Preview(ctx context.Context, f File, lim Limits) (Result, error)
}

// Limits keep a preview from reading or decoding too much.
type Limits struct {
	TextBytes   int64 // read at most this much text
	ImagePixels int   // refuse to decode larger images
	ImageEdge   int   // shrink decoded images to at most this many pixels a side
	Unzipped    int64 // read at most this much from inside a zip (office files)
	Columns     int   // for tables: widest column
	// Lines stops after this many lines (rows, archive entries), for a
	// caller that shows no more, such as a panel beside a list; 0 reads as far as the other limits allow.
	Lines int
}

// rows is the most table rows or archive entries to read.
func (l Limits) rows(most int) int {
	if l.Lines > 0 {
		return min(most, l.Lines)
	}
	return most
}

// DefaultLimits suit a quick look.
var DefaultLimits = Limits{TextBytes: 4 << 20, ImagePixels: 120_000_000, ImageEdge: 2560, Unzipped: 32 << 20, Columns: 40}

// SniffBytes is how much of a file is read to tell its format.
const SniffBytes = 8192

// registry is ordered: specific formats first, the binary fallback last.
var registry = []Previewer{
	imagePreviewer{},
	heicPreviewer{},
	psdPreviewer{},
	officePreviewer{},
	pdfPreviewer{},
	docPreviewer{},
	archivePreviewer{},
	mediaPreviewer{},
	tablePreviewer{},
	textPreviewer{},
	binaryPreviewer{},
}

// Previewers lists the registry, for documentation and tests.
func Previewers() []Previewer { return registry }

// Stat reads what Open needs to know about a file.
func Stat(path string) (File, error) {
	if strings.HasPrefix(path, "-") {
		path = "." + string(filepath.Separator) + path // not an option to an outside program
	}
	fi, err := os.Stat(path)
	if err != nil {
		return File{}, err
	}
	if fi.IsDir() {
		return File{}, errors.New(msg.T("preview.is_folder"))
	}
	f := File{
		Path: path,
		Name: filepath.Base(path),
		Ext:  strings.ToLower(filepath.Ext(path)),
		Size: fi.Size(),
		Mod:  fi.ModTime(),
	}
	if !fi.Mode().IsRegular() {
		f.Special = true
		return f, nil // a device or a pipe: never read it
	}
	fh, err := os.Open(path)
	if err != nil {
		return f, err
	}
	defer fh.Close()
	buf := make([]byte, SniffBytes)
	n, _ := io.ReadFull(fh, buf)
	f.Head = buf[:n]
	return f, nil
}

// Find returns the previewer that will handle f.
func Find(f File) Previewer {
	for _, p := range registry {
		if p.Match(f) {
			return p
		}
	}
	return binaryPreviewer{}
}

// Open previews the file at path. The error is only for a file that cannot
// be read at all, or a cancelled ctx; a file whose format turns out broken
// gives a KindInfo result that says so.
func Open(ctx context.Context, path string, lim Limits) (Result, error) {
	f, err := Stat(path)
	if err != nil {
		return Result{}, err
	}
	if f.Special {
		return Result{Kind: KindInfo, Format: msg.T("preview.file"), Info: fileInfo(f), Note: msg.T("preview.not_regular")}, nil
	}
	p := Find(f)
	if missing := MissingDeps(p.Deps()); len(missing) > 0 {
		return Result{
			Kind:   KindMissing,
			Format: p.Name(),
			Deps:   missing,
			Info:   fileInfo(f),
		}, nil
	}
	r, err := safely(ctx, p, f, lim)
	if ctx.Err() != nil {
		return Result{}, ctx.Err()
	}
	if err != nil {
		// Fall back to facts about the file rather than an empty screen.
		return Result{Kind: KindInfo, Format: p.Name(), Info: fileInfo(f), Note: msg.T("preview.failed", Clean(err.Error()))}, nil
	}
	if r.Format == "" {
		r.Format = p.Name()
	}
	r.Info = append(fileInfo(f), r.Info...)
	return r, nil
}

// safely turns a panic in a decoder, on a file made to break it, into an
// error.
func safely(ctx context.Context, p Previewer, f File, lim Limits) (r Result, err error) {
	defer func() {
		if e := recover(); e != nil {
			r, err = Result{}, fmt.Errorf("%v", e)
		}
	}()
	return p.Preview(ctx, f, lim)
}

// MissingDeps returns the deps whose program is not installed.
func MissingDeps(needed []Dep) []Dep {
	var out []Dep
	for _, d := range needed {
		if !deps.Have(d.Program) {
			out = append(out, d)
		}
	}
	return out
}

// Packages lists the packages of deps, once each.
func Packages(needed []Dep) []string {
	var out []string
	seen := map[string]bool{}
	for _, d := range needed {
		if !seen[d.Package] {
			seen[d.Package] = true
			out = append(out, d.Package)
		}
	}
	return out
}

func fileInfo(f File) []string {
	return []string{
		fact("info.name", Clean(f.Name)),
		fact("info.size", HumanSize(f.Size)),
		fact("info.modified", f.Mod.Format("2006-01-02 15:04:05")),
	}
}

// fact is one Info entry.
func fact(label, value string) string { return msg.T(label) + "\t" + value }

// HumanSize is n bytes as "17.0 KB".
func HumanSize(n int64) string {
	if n < 1024 {
		return fmt.Sprintf("%d B", n)
	}
	f, u := float64(n), "KMGTPE"
	i := -1
	for f >= 1024 && i < len(u)-1 {
		f /= 1024
		i++
	}
	return fmt.Sprintf("%.1f %cB", f, u[i])
}

func hasExt(f File, exts ...string) bool {
	for _, e := range exts {
		if f.Ext == e {
			return true
		}
	}
	return false
}

// IsImage reports whether f is shown as a picture (the gallery), rather
// than as text.
func IsImage(f File) bool {
	switch Find(f).(type) {
	case imagePreviewer, psdPreviewer, heicPreviewer:
		return true
	}
	return false
}
