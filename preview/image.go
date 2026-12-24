package preview

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"image"
	_ "image/gif" // decoders register themselves
	_ "image/jpeg"
	_ "image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"

	"github.com/oov/psd"
	"github.com/rwcarlsen/goexif/exif"
	_ "golang.org/x/image/bmp"
	"golang.org/x/image/draw"
	_ "golang.org/x/image/tiff"
	_ "golang.org/x/image/webp"

	"github.com/Maderaojen/specula/deps"
	"github.com/Maderaojen/specula/internal/msg"
)

// imagePreviewer decodes the common image formats in Go.
type imagePreviewer struct{}

func (imagePreviewer) Name() string { return msg.T("preview.image") }
func (imagePreviewer) Deps() []Dep  { return nil }

var imageMagic = []struct {
	magic  string
	format string
}{
	{"\xFF\xD8\xFF", "JPEG"},
	{"\x89PNG\r\n\x1a\n", "PNG"},
	{"GIF87a", "GIF"},
	{"GIF89a", "GIF"},
	{"BM", "BMP"},
	{"II*\x00", "TIFF"},
	{"MM\x00*", "TIFF"},
}

func imageFormat(head []byte) string {
	for _, m := range imageMagic {
		if bytes.HasPrefix(head, []byte(m.magic)) {
			return m.format
		}
	}
	if len(head) >= 12 && string(head[0:4]) == "RIFF" && string(head[8:12]) == "WEBP" {
		return "WebP"
	}
	return ""
}

func (imagePreviewer) Match(f File) bool { return imageFormat(f.Head) != "" }

func (imagePreviewer) Preview(ctx context.Context, f File, lim Limits) (Result, error) {
	fh, err := openSource(ctx, f.Path)
	if err != nil {
		return Result{}, err
	}
	defer fh.Close()
	cfg, format, err := image.DecodeConfig(fh)
	if err != nil {
		return Result{}, msg.Errorf("preview.image_unknown", err)
	}
	if cfg.Width*cfg.Height > lim.ImagePixels {
		return Result{}, msg.Errorf("preview.image_too_large", cfg.Width, cfg.Height)
	}
	if _, err := fh.Seek(0, 0); err != nil {
		return Result{}, err
	}
	img, _, err := image.Decode(fh)
	if err != nil {
		return Result{}, err
	}
	info := []string{fact("info.dimensions", fmt.Sprintf("%d × %d", cfg.Width, cfg.Height))}
	// A terminal never shows more than a few thousand pixels: shrink first,
	// so turning a 12-megapixel photo upright stays quick.
	img = Fit(img, lim.ImageEdge)
	if format == "jpeg" || format == "tiff" {
		if x, err := readExif(ctx, f.Path); err == nil {
			img = orient(img, x.orientation)
			info = append(info, x.info...)
		}
	}
	return Result{Kind: KindImage, Format: msg.T("preview.image_format", imageFormat(f.Head)), Image: img, Info: info}, nil
}

type exifData struct {
	orientation int
	info        []string
}

func readExif(ctx context.Context, path string) (exifData, error) {
	fh, err := openSource(ctx, path)
	if err != nil {
		return exifData{}, err
	}
	defer fh.Close()
	size, err := fh.Size()
	if err != nil {
		return exifData{}, err
	}
	part, err := exifPart(fh, size)
	if err != nil {
		return exifData{}, err
	}
	if err := checkExif(part); err != nil {
		return exifData{}, err
	}
	x, err := exif.Decode(part)
	if err != nil {
		return exifData{}, err
	}
	var d exifData
	if tag, err := x.Get(exif.Orientation); err == nil {
		if v, err := tag.Int(0); err == nil {
			d.orientation = v
		}
	}
	if t, err := x.DateTime(); err == nil {
		d.info = append(d.info, fact("info.taken", t.Format("2006-01-02 15:04:05")))
	}
	make_, model := exifString(x, exif.Make), exifString(x, exif.Model)
	if make_ != "" || model != "" {
		d.info = append(d.info, fact("info.camera", Clean(make_+" "+model)))
	}
	if lat, long, err := x.LatLong(); err == nil {
		d.info = append(d.info, fact("info.location", fmt.Sprintf("%.5f, %.5f", lat, long)))
	}
	return d, nil
}

func exifString(x *exif.Exif, f exif.FieldName) string {
	tag, err := x.Get(f)
	if err != nil {
		return ""
	}
	s, err := tag.StringVal()
	if err != nil {
		return ""
	}
	return s
}

// orient turns an image upright according to its EXIF orientation (1–8),
// as phones store photos sideways and leave the turning to the viewer.
func orient(img image.Image, o int) image.Image {
	if o <= 1 || o > 8 {
		return img
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	ow, oh := w, h
	if o >= 5 {
		ow, oh = h, w
	}
	out := image.NewRGBA(image.Rect(0, 0, ow, oh))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			var nx, ny int
			switch o {
			case 2: // mirrored
				nx, ny = w-1-x, y
			case 3: // upside down
				nx, ny = w-1-x, h-1-y
			case 4:
				nx, ny = x, h-1-y
			case 5:
				nx, ny = y, x
			case 6: // turned left: turn right
				nx, ny = h-1-y, x
			case 7:
				nx, ny = h-1-y, w-1-x
			case 8: // turned right: turn left
				nx, ny = y, w-1-x
			}
			out.Set(nx, ny, img.At(b.Min.X+x, b.Min.Y+y))
		}
	}
	return out
}

// Fit shrinks img so neither side exceeds edge pixels, keeping its shape.
func Fit(img image.Image, edge int) image.Image {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if edge <= 0 || (w <= edge && h <= edge) {
		return img
	}
	if w >= h {
		h, w = max(1, h*edge/w), edge
	} else {
		w, h = max(1, w*edge/h), edge
	}
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.ApproxBiLinear.Scale(out, out.Bounds(), img, b, draw.Src, nil)
	return out
}

// psdPreviewer shows the flattened picture a Photoshop file stores.
type psdPreviewer struct{}

func (psdPreviewer) Name() string      { return "Photoshop" }
func (psdPreviewer) Deps() []Dep       { return nil }
func (psdPreviewer) Match(f File) bool { return bytes.HasPrefix(f.Head, []byte("8BPS")) }

func (psdPreviewer) Preview(ctx context.Context, f File, lim Limits) (Result, error) {
	fh, err := openSource(ctx, f.Path)
	if err != nil {
		return Result{}, err
	}
	defer fh.Close()
	// The size is at the start of the file: look before decoding.
	if h := f.Head; len(h) >= 22 {
		ph, pw := binary.BigEndian.Uint32(h[14:]), binary.BigEndian.Uint32(h[18:])
		if uint64(ph)*uint64(pw) > uint64(lim.ImagePixels) {
			return Result{}, msg.Errorf("preview.image_too_large", pw, ph)
		}
	}
	size, err := fh.Size()
	if err != nil {
		return Result{}, err
	}
	// No other kind of picture takes more than 8 bytes a pixel.
	merged, err := mergedPSD(fh, size, 8*int64(lim.ImagePixels))
	if err != nil {
		return Result{}, err
	}
	img, _, err := psd.Decode(merged, nil)
	if err != nil {
		return Result{}, err
	}
	b := img.Picker.Bounds()
	info := []string{fact("info.dimensions", fmt.Sprintf("%d × %d", b.Dx(), b.Dy()))}
	if n, err := psdLayers(fh, size); err == nil {
		info = append(info, fact("info.layers", strconv.Itoa(n)))
	}
	return Result{
		Kind:   KindImage,
		Format: msg.T("preview.psd"),
		Image:  Fit(img.Picker, lim.ImageEdge),
		Note:   msg.T("preview.psd_note"),
		Info:   info,
	}, nil
}

// heicPreviewer converts iPhone photos with libheif's heif-convert.
type heicPreviewer struct{}

func (heicPreviewer) Name() string { return msg.T("preview.heic") }
func (heicPreviewer) Deps() []Dep {
	return []Dep{{Program: "heif-convert", Package: "libheif-examples"}}
}

func (heicPreviewer) Match(f File) bool {
	if len(f.Head) < 12 || string(f.Head[4:8]) != "ftyp" {
		return false
	}
	brand := string(f.Head[8:12])
	return brand == "heic" || brand == "heix" || brand == "mif1" || brand == "msf1" || brand == "hevc" || brand == "avif"
}

func (h heicPreviewer) Preview(ctx context.Context, f File, lim Limits) (Result, error) {
	dir, err := os.MkdirTemp("", "specula-heic-")
	if err != nil {
		return Result{}, err
	}
	defer os.RemoveAll(dir)
	out := filepath.Join(dir, "preview.jpg")
	cmd := exec.CommandContext(ctx, deps.Resolve("heif-convert"), "-q", "85", f.Path, out)
	if out, err := cmd.CombinedOutput(); err != nil {
		return Result{}, msg.Errorf("preview.tool_failed", "heif-convert", err, bytes.TrimSpace(out))
	}
	conv, err := Stat(out)
	if err != nil {
		return Result{}, err
	}
	r, err := imagePreviewer{}.Preview(ctx, conv, lim)
	r.Format = msg.T("preview.heic")
	return r, err
}
