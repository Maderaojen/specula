package preview

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"io"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/Maderaojen/specula/internal/msg"
)

// officePreviewer reads the text of Office Open XML (docx, pptx, xlsx) and
// OpenDocument (odt, odp, ods) files. Both are zip archives of XML, so no
// outside program is needed. Layout, pictures and styles are not shown.
type officePreviewer struct{}

func (officePreviewer) Name() string { return msg.T("preview.office") }
func (officePreviewer) Deps() []Dep  { return nil }

func (officePreviewer) Match(f File) bool {
	return bytes.HasPrefix(f.Head, []byte("PK\x03\x04")) &&
		hasExt(f, ".docx", ".docm", ".pptx", ".pptm", ".xlsx", ".xlsm", ".odt", ".odp", ".ods")
}

func (officePreviewer) Preview(ctx context.Context, f File, lim Limits) (Result, error) {
	zr, src, err := openZip(ctx, f.Path)
	if err != nil {
		return Result{}, msg.Errorf("preview.office_invalid", err)
	}
	defer src.Close()
	o := &office{zr: zr, lim: lim, left: lim.Unzipped}
	var lines []string
	var format string
	switch f.Ext {
	case ".docx", ".docm":
		format = msg.T("preview.word")
		lines, err = o.wordText()
	case ".pptx", ".pptm":
		format = msg.T("preview.powerpoint")
		lines, err = o.slidesText()
	case ".xlsx", ".xlsm":
		format = msg.T("preview.excel")
		lines, err = o.sheetText()
	default:
		format = msg.T(map[string]string{".odt": "preview.odt", ".odp": "preview.odp", ".ods": "preview.ods"}[f.Ext])
		lines, err = o.odfText()
	}
	if err != nil {
		return Result{}, err
	}
	note := msg.T("preview.office_note")
	switch {
	case o.cut:
		note = msg.T("preview.office_cut")
	case o.wide:
		note = msg.T("preview.columns_cut", maxColumns)
	}
	return cutLines(Result{
		Kind:      KindText,
		Format:    format,
		Lines:     lines,
		Truncated: o.cut || o.wide,
		Aligned:   f.Ext == ".xlsx" || f.Ext == ".xlsm",
		Note:      note,
		Info:      []string{fact("info.lines", strconv.Itoa(len(lines)))},
	}, lim), nil
}

// cutLines keeps the lines the caller asked for.
func cutLines(r Result, lim Limits) Result {
	if lim.Lines > 0 && len(r.Lines) > lim.Lines {
		r.Lines, r.Truncated = r.Lines[:lim.Lines], true
	}
	return r
}

// office is an Office file being read, up to a limit: a few kilobytes of zip
// can unpack to gigabytes.
type office struct {
	zr   *zip.Reader
	lim  Limits
	left int64 // still to be unpacked
	cut  bool  // the limit was met: what follows is left out
	wide bool  // a sheet has more columns than are shown
}

// errTooMuch ends the reading of XML that is larger or deeper than a preview
// needs. What was read until then is shown.
var errTooMuch = errors.New("too much to preview")

const (
	maxDepth = 1000    // of elements inside one another
	maxTag   = 1 << 20 // bytes from one "<" to the next: the decoder keeps them all
)

// open unpacks one file inside the zip, taking what is read off left.
func (o *office) open(name string, left *int64) (*unpacked, error) {
	for _, zf := range o.zr.File {
		if zf.Name == name {
			return unpack(zf, left)
		}
	}
	return nil, msg.Errorf("preview.not_in_zip", name)
}

func unpack(zf *zip.File, left *int64) (*unpacked, error) {
	rc, err := zf.Open()
	if err != nil {
		return nil, err
	}
	return &unpacked{ReadCloser: rc, left: left}, nil
}

type unpacked struct {
	io.ReadCloser
	left *int64
	tag  int // bytes since the last "<"
}

func (u *unpacked) Read(p []byte) (int, error) {
	if *u.left <= 0 || u.tag > maxTag {
		return 0, errTooMuch
	}
	n, err := u.ReadCloser.Read(p[:min(int64(len(p)), *u.left)])
	*u.left -= int64(n)
	if i := bytes.LastIndexByte(p[:n], '<'); i >= 0 {
		u.tag = n - i
	} else {
		u.tag += n
	}
	return n, err
}

// xmlReader is an xml.Decoder that stops at maxDepth: the decoder remembers
// every element that is still open.
type xmlReader struct {
	*xml.Decoder
	depth int
}

func newXML(r io.Reader) *xmlReader { return &xmlReader{Decoder: xml.NewDecoder(r)} }

func (x *xmlReader) Token() (xml.Token, error) {
	tok, err := x.Decoder.Token()
	switch tok.(type) {
	case xml.StartElement:
		if x.depth++; x.depth > maxDepth {
			return nil, errTooMuch
		}
	case xml.EndElement:
		x.depth--
	}
	return tok, err
}

// xmlText walks XML and builds lines of text. Callbacks get the local
// element name: text comes from elements in textEl, a line ends after
// elements in lineEl, and other effects come from special.
type xmlWalk struct {
	textEl map[string]bool   // character data inside these is text
	lineEl map[string]bool   // a line ends after these
	cellEl string            // table cell: its content stays on one line
	rowEl  string            // table row: ends a line
	inline map[string]string // empty elements that stand for text: tab, break
	b      bytes.Buffer
	lines  []string
	inCell int
	inText int
	max    int  // stop once this many lines are built, 0 for all
	cut    bool // stopped by errTooMuch
}

func (w *xmlWalk) flush() {
	w.lines = append(w.lines, Clean(strings.TrimRight(w.b.String(), " ")))
	w.b.Reset()
}

// trim drops a trailing suffix (and spaces) from the line being built.
func (w *xmlWalk) trim(suffix string) {
	s := bytes.TrimRight(w.b.Bytes(), " ")
	s = bytes.TrimSuffix(s, []byte(strings.TrimSpace(suffix)))
	w.b.Truncate(len(bytes.TrimRight(s, " ")))
}

func (w *xmlWalk) run(data io.Reader) ([]string, error) {
	d := newXML(data)
	d.Strict = false
	// Twice max: blank lines are dropped afterwards.
	for w.max == 0 || len(w.lines) < 2*w.max {
		tok, err := d.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if errors.Is(err, errTooMuch) {
			w.cut = true
			break
		}
		if err != nil {
			return nil, msg.Errorf("preview.xml_invalid", err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			name := t.Name.Local
			if w.textEl[name] {
				w.inText++
			}
			if name == w.cellEl {
				w.inCell++
			}
			if s, ok := w.inline[name]; ok {
				if s == "\n" && w.inCell == 0 {
					w.flush()
				} else {
					w.b.WriteString(strings.ReplaceAll(s, "\n", " "))
				}
			}
		case xml.EndElement:
			name := t.Name.Local
			if w.textEl[name] {
				w.inText--
			}
			switch {
			case name == w.cellEl:
				w.inCell--
				w.trim(" ")
				w.b.WriteString(" │ ")
			case name == w.rowEl:
				w.trim(" │ ")
				w.flush()
			case w.lineEl[name]:
				if w.inCell > 0 {
					w.b.WriteString(" ")
				} else {
					w.flush()
				}
			}
		case xml.CharData:
			if w.inText > 0 {
				w.b.Write(t)
			}
		}
	}
	if w.b.Len() > 0 {
		w.flush()
	}
	return squeezeBlank(w.lines), nil
}

// squeezeBlank keeps at most one blank line in a row.
func squeezeBlank(lines []string) []string {
	out := lines[:0]
	blank := false
	for _, l := range lines {
		if strings.TrimSpace(l) == "" {
			if blank {
				continue
			}
			blank = true
			out = append(out, "")
			continue
		}
		blank = false
		out = append(out, l)
	}
	return out
}

func set(names ...string) map[string]bool {
	m := map[string]bool{}
	for _, n := range names {
		m[n] = true
	}
	return m
}

// text walks one file inside the zip.
func (o *office) text(name string, w *xmlWalk) ([]string, error) {
	data, err := o.open(name, &o.left)
	if err != nil {
		return nil, err
	}
	defer data.Close()
	lines, err := w.run(data)
	o.cut = o.cut || w.cut
	return lines, err
}

func (o *office) wordText() ([]string, error) {
	return o.text("word/document.xml", &xmlWalk{
		max:    o.lim.Lines,
		textEl: set("t"),
		lineEl: set("p"),
		cellEl: "tc",
		rowEl:  "tr",
		inline: map[string]string{"tab": "    ", "br": "\n", "cr": "\n"},
	})
}

var slideNum = regexp.MustCompile(`^ppt/slides/slide(\d+)\.xml$`)

func (o *office) slidesText() ([]string, error) {
	type slide struct {
		n  int
		zf *zip.File
	}
	var slides []slide
	for _, zf := range o.zr.File {
		if m := slideNum.FindStringSubmatch(zf.Name); m != nil {
			n, _ := strconv.Atoi(m[1])
			slides = append(slides, slide{n, zf})
		}
	}
	sort.Slice(slides, func(i, j int) bool { return slides[i].n < slides[j].n })
	var out []string
	for _, s := range slides {
		if o.cut || o.lim.Lines > 0 && len(out) >= o.lim.Lines {
			break
		}
		data, err := unpack(s.zf, &o.left)
		if err != nil {
			return nil, err
		}
		w := &xmlWalk{max: o.lim.Lines, textEl: set("t"), lineEl: set("p"), inline: map[string]string{"br": "\n", "tab": "    "}}
		lines, err := w.run(data)
		data.Close()
		if err != nil {
			return nil, err
		}
		o.cut = w.cut
		if len(out) > 0 {
			out = append(out, "")
		}
		out = append(out, msg.T("preview.slide", s.n))
		out = append(out, lines...)
	}
	return out, nil
}

// --- Excel -------------------------------------------------------------------

var sheetNum = regexp.MustCompile(`^xl/worksheets/sheet(\d+)\.xml$`)

func (o *office) sheetText() ([]string, error) {
	shared := o.sharedStrings()
	names := o.sheetNames()
	type sheet struct {
		n  int
		zf *zip.File
	}
	var sheets []sheet
	for _, zf := range o.zr.File {
		if m := sheetNum.FindStringSubmatch(zf.Name); m != nil {
			n, _ := strconv.Atoi(m[1])
			sheets = append(sheets, sheet{n, zf})
		}
	}
	sort.Slice(sheets, func(i, j int) bool { return sheets[i].n < sheets[j].n })
	var out []string
	for i, s := range sheets {
		if o.cut || o.lim.Lines > 0 && len(out) >= o.lim.Lines {
			break
		}
		data, err := unpack(s.zf, &o.left)
		if err != nil {
			return nil, err
		}
		rows, err := sheetRows(data, shared, o.lim.rows(5000))
		data.Close()
		if errors.Is(err, errTooMuch) {
			o.cut, err = true, nil
		}
		if err != nil {
			return nil, err
		}
		o.wide = o.wide || slices.ContainsFunc(rows, tooWide)
		title := msg.T("preview.sheet", s.n)
		if i < len(names) {
			title = Clean(names[i])
		}
		if len(out) > 0 {
			out = append(out, "")
		}
		out = append(out, "── "+title+" ──")
		if len(rows) == 0 {
			out = append(out, msg.T("preview.sheet_empty"))
			continue
		}
		out = append(out, RenderTable(rows, o.lim.Columns, false)...)
	}
	return out, nil
}

// sharedStrings are the texts of all sheets, which cells refer to by number.
// They have a limit of their own, so that the sheets still get theirs.
func (o *office) sharedStrings() []string {
	left := o.lim.Unzipped
	data, err := o.open("xl/sharedStrings.xml", &left)
	if err != nil {
		return nil
	}
	defer data.Close()
	var out []string
	d := newXML(data)
	var b strings.Builder
	inT := false
	for {
		tok, err := d.Token()
		if err != nil {
			break
		}
		switch t := tok.(type) {
		case xml.StartElement:
			if t.Name.Local == "si" {
				b.Reset()
			}
			inT = t.Name.Local == "t"
		case xml.EndElement:
			if t.Name.Local == "t" {
				inT = false
			}
			if t.Name.Local == "si" {
				out = append(out, cellText(b.String()))
			}
		case xml.CharData:
			if inT {
				b.Write(t)
			}
		}
	}
	return out
}

func (o *office) sheetNames() []string {
	left := o.lim.Unzipped
	data, err := o.open("xl/workbook.xml", &left)
	if err != nil {
		return nil
	}
	defer data.Close()
	var names []string
	d := newXML(data)
	for {
		tok, err := d.Token()
		if err != nil {
			break
		}
		if t, ok := tok.(xml.StartElement); ok && t.Name.Local == "sheet" {
			for _, a := range t.Attr {
				if a.Name.Local == "name" {
					names = append(names, a.Value)
				}
			}
		}
	}
	return names
}

// colIndex turns "AB12" into column 27 (zero-based). All columns that are
// not shown give a number of at least maxColumns.
func colIndex(ref string) int {
	n := 0
	for _, r := range ref {
		if r < 'A' || r > 'Z' {
			break
		}
		if n = n*26 + int(r-'A'+1); n > maxColumns {
			break
		}
	}
	return n - 1
}

// cellText is what a cell shows, without the end that no column is wide
// enough for: any number of cells can refer to the same long text.
func cellText(s string) string {
	const most = 4096
	if len(s) > most {
		s = strings.ToValidUTF8(s[:most-len("…")], "") + "…"
	}
	return Clean(s)
}

// sheetRows reads the rows of a sheet. Those read before an error come with it.
func sheetRows(data io.Reader, shared []string, maxRows int) ([][]string, error) {
	d := newXML(data)
	var rows [][]string
	var row []string
	var cellType, cellRef string
	var val strings.Builder
	inV := false
	for {
		tok, err := d.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return rows, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "row":
				row = nil
			case "c":
				cellType, cellRef = "", ""
				val.Reset()
				for _, a := range t.Attr {
					switch a.Name.Local {
					case "t":
						cellType = a.Value
					case "r":
						cellRef = a.Value
					}
				}
			case "v", "t":
				inV = true
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "v", "t":
				inV = false
			case "c":
				v := val.String()
				if cellType == "s" {
					if i, err := strconv.Atoi(v); err == nil && i >= 0 && i < len(shared) {
						v = shared[i]
					} else if v != "" {
						v = "…" // beyond the limit of sharedStrings
					}
				}
				if cellType == "b" {
					v = map[string]string{"1": "TRUE", "0": "FALSE"}[v]
				}
				col := colIndex(cellRef)
				if col < 0 {
					col = len(row)
				}
				if col >= maxColumns {
					if v == "" {
						continue
					}
					col = maxColumns // one too many: RenderTable shows that there are more
				}
				for len(row) < col {
					row = append(row, "")
				}
				row = append(row[:col], cellText(v))
			case "row":
				rows = append(rows, row)
				if len(rows) >= maxRows {
					return rows, nil
				}
			}
		case xml.CharData:
			if inV {
				val.Write(t)
			}
		}
	}
	// Drop trailing empty rows.
	for len(rows) > 0 && len(strings.Join(rows[len(rows)-1], "")) == 0 {
		rows = rows[:len(rows)-1]
	}
	return rows, nil
}

// --- OpenDocument ------------------------------------------------------------

func (o *office) odfText() ([]string, error) {
	return o.text("content.xml", &xmlWalk{
		max:    o.lim.Lines,
		textEl: set("p", "h", "span", "a"),
		lineEl: set("p", "h"),
		cellEl: "table-cell",
		rowEl:  "table-row",
		inline: map[string]string{"s": " ", "tab": "    ", "line-break": "\n"},
	})
}
