package preview

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/Maderaojen/specula/internal/msg"
)

// archivePreviewer lists what is inside zip and tar archives.
type archivePreviewer struct{}

func (archivePreviewer) Name() string { return msg.T("preview.archive") }
func (archivePreviewer) Deps() []Dep  { return nil }

func (archivePreviewer) Match(f File) bool {
	zipHead := bytes.HasPrefix(f.Head, []byte("PK\x03\x04")) || bytes.HasPrefix(f.Head, []byte("PK\x05\x06"))
	gz := bytes.HasPrefix(f.Head, []byte{0x1f, 0x8b})
	tarHead := len(f.Head) > 262 && string(f.Head[257:262]) == "ustar"
	return zipHead || tarHead || (gz && (strings.HasSuffix(strings.ToLower(f.Name), ".tar.gz") || f.Ext == ".tgz"))
}

const maxEntries = 5000

func (archivePreviewer) Preview(ctx context.Context, f File, lim Limits) (Result, error) {
	most := lim.rows(maxEntries)
	type entry struct {
		name string
		size int64
		dir  bool
	}
	var entries []entry
	var format string
	if bytes.HasPrefix(f.Head, []byte("PK")) {
		format = msg.T("preview.zip")
		zr, src, err := openZip(ctx, f.Path)
		if err != nil {
			return Result{}, err
		}
		defer src.Close()
		for _, zf := range zr.File {
			// Names in old zips from Windows may not be UTF-8 (often Big5).
			name := zf.Name
			if zf.NonUTF8 {
				name, _ = Decode([]byte(name))
			}
			entries = append(entries, entry{name, int64(zf.UncompressedSize64), zf.FileInfo().IsDir()})
			if len(entries) >= most {
				break
			}
		}
	} else {
		format = msg.T("preview.tar")
		fh, err := openSource(ctx, f.Path)
		if err != nil {
			return Result{}, err
		}
		defer fh.Close()
		var r io.Reader = fh
		if bytes.HasPrefix(f.Head, []byte{0x1f, 0x8b}) {
			format = msg.T("preview.targz")
			gz, err := gzip.NewReader(fh)
			if err != nil {
				return Result{}, err
			}
			defer gz.Close()
			r = gz
		}
		tr := tar.NewReader(r)
		for len(entries) < most {
			h, err := tr.Next()
			if err != nil {
				break
			}
			entries = append(entries, entry{h.Name, h.Size, h.Typeflag == tar.TypeDir})
		}
	}
	var total int64
	lines := make([]string, 0, len(entries))
	for _, e := range entries {
		total += e.size
		if e.dir {
			lines = append(lines, fmt.Sprintf("%10s  %s", "", Clean(e.name)))
		} else {
			lines = append(lines, fmt.Sprintf("%10s  %s", HumanSize(e.size), Clean(e.name)))
		}
	}
	r := Result{Kind: KindText, Format: format, Lines: lines, Aligned: true,
		Info: []string{fact("info.items", strconv.Itoa(len(entries))), fact("info.unpacked", HumanSize(total))}}
	if len(entries) >= most {
		r.Truncated, r.Note = true, msg.T("preview.archive_cut", most)
	}
	return r, nil
}

// binaryPreviewer is the fallback: what the file is, and its first bytes.
type binaryPreviewer struct{}

func (binaryPreviewer) Name() string      { return msg.T("preview.file") }
func (binaryPreviewer) Deps() []Dep       { return nil }
func (binaryPreviewer) Match(f File) bool { return true }

func (binaryPreviewer) Preview(_ context.Context, f File, _ Limits) (Result, error) {
	kind := http.DetectContentType(f.Head)
	head := f.Head
	if len(head) > 512 {
		head = head[:512]
	}
	return Result{
		Kind:    KindText,
		Format:  msg.T("preview.binary"),
		Lines:   SplitLines(hex.Dump(head)),
		Aligned: true,
		Info:    []string{fact("info.type", kind)},
		Note:    msg.T("preview.binary_note", len(head)),
	}, nil
}
