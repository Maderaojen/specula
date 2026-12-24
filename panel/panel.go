// Package panel previews a file or folder in a box beside something else,
// such as a list. Unlike package view it does not own the screen: Render
// returns lines, and the caller puts them where it wants.
package panel

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/Maderaojen/specula/deps"
	"github.com/Maderaojen/specula/internal/msg"
	"github.com/Maderaojen/specula/preview"
	"github.com/Maderaojen/specula/termimg"
	"github.com/Maderaojen/specula/ui"
)

const (
	headBytes  = 64 << 10 // of a text file: more than any panel shows
	maxEntries = 20000    // of a folder: beyond this, "20000+"

	// Lower than when a file is opened: a panel previews whatever the cursor
	// passes. A photo of 48 megapixels still fits, and takes up to 400 MB.
	maxPixels = 50_000_000
	unzipped  = 8 << 20
	stamp     = "2006-01-02 15:04"
)

// Render previews the file or folder at path in at most h lines of at most
// w cells each. The lines carry their own colours, end with them reset, and
// hold no other control characters, whatever the file is called or holds.
//
//   - text and tables: the start of the content, long lines wrapped (or cut,
//     where columns line up)
//   - pictures: drawn with half blocks (▀) in the same lines
//   - folders: how much is inside, the first names, and the start of the
//     README when there is one
//   - anything else: what is known about it
//
// It reads only what fits, but decoding a picture or running an outside
// program (PDF, HEIC, video) can take a while: call it in the background
// and cancel ctx when the selection moves on. The error is only ever
// ctx's; a file that cannot be read gives lines that say why.
func Render(ctx context.Context, path string, w, h int) ([]string, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if w < 1 || h < 1 {
		return nil, nil
	}
	p := &page{ctx: ctx, w: w, h: h}
	p.draw(path)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return p.finish(), nil
}

// page collects lines until h are there.
type page struct {
	ctx   context.Context
	w, h  int
	lines []string
}

func (p *page) left() int { return p.h - len(p.lines) }

// cut adds one line, shortened to the width.
func (p *page) cut(s string) { p.lines = append(p.lines, ansi.Truncate(s, p.w, "…")) }

// wrap adds s over as many lines as it needs and there is room for.
func (p *page) wrap(s string) {
	if p.left() < 1 {
		return
	}
	if ansi.StringWidth(s) > p.w {
		s = ansi.Truncate(s, p.w*p.left(), "")
		s = ansi.Wrap(s, p.w, "")
	}
	p.lines = append(p.lines, carryColour(strings.Split(s, "\n"))...)
}

var sgr = regexp.MustCompile(`\x1b\[[0-9;:]*m`)

// carryColour repeats, on each piece of a wrapped line, the colours that
// were on where the piece before it ended.
func carryColour(pieces []string) []string {
	on := ""
	for i, s := range pieces {
		pieces[i] = on + s
		for _, c := range sgr.FindAllString(s, -1) {
			if c == "\x1b[0m" || c == "\x1b[m" {
				on = ""
			} else {
				on += c
			}
		}
	}
	return pieces
}

// finish enforces what Render promises.
func (p *page) finish() []string {
	if len(p.lines) > p.h {
		p.lines = p.lines[:p.h]
	}
	for i, l := range p.lines {
		if ansi.StringWidth(l) > p.w {
			l = ansi.Truncate(l, p.w, "") // a wide character in a one-cell panel
		}
		if strings.Contains(l, "\x1b") && !strings.HasSuffix(l, "\x1b[0m") {
			l += "\x1b[0m"
		}
		p.lines[i] = l
	}
	for len(p.lines) > 0 && p.lines[len(p.lines)-1] == "" {
		p.lines = p.lines[:len(p.lines)-1]
	}
	return p.lines
}

// clean is preview.Clean, and also takes out the invisible characters that
// join emoji: terminals disagree on how wide the result is.
func clean(s string) string { return unjoin.Replace(preview.Clean(s)) }

var unjoin = strings.NewReplacer("\u200d", "", "\ufe0e", "", "\ufe0f", "")

func (p *page) draw(path string) {
	name := filepath.Base(path)
	if abs, err := filepath.Abs(path); err == nil {
		name = filepath.Base(abs)
	}
	p.cut(ui.Heading.Render(clean(name)))
	fi, err := os.Stat(path)
	if err != nil {
		if to, lerr := os.Readlink(path); lerr == nil && errors.Is(err, fs.ErrNotExist) {
			p.wrap(ui.Warning.Render(msg.T("panel.broken_link", clean(to))))
			return
		}
		p.wrap(ui.Warning.Render(reason(err)))
		return
	}
	if fi.IsDir() {
		p.folder(path, fi)
		return
	}
	p.file(path, fi)
}

// reason says why something cannot be read, without repeating its path.
func reason(err error) string {
	switch {
	case errors.Is(err, fs.ErrPermission):
		return msg.T("panel.no_permission")
	case errors.Is(err, fs.ErrNotExist):
		return msg.T("panel.not_found")
	}
	var pe *fs.PathError
	if errors.As(err, &pe) {
		err = pe.Err
	}
	return msg.T("panel.cannot_read", clean(err.Error()))
}

// facts puts what is known on the line under the name, or on two or more in
// a narrow panel that has the height for it.
func (p *page) facts(parts ...string) {
	line := parts[0]
	for _, part := range parts[1:] {
		if next := line + " · " + part; ansi.StringWidth(next) <= p.w || p.h < 8 {
			line = next
			continue
		}
		p.cut(ui.Faint.Render(line))
		line = part
	}
	p.cut(ui.Faint.Render(line))
}

// --- files -------------------------------------------------------------------

func (p *page) open(path string, lines int) (preview.Result, error) {
	return preview.Open(p.ctx, path, preview.Limits{
		TextBytes:   headBytes,
		ImagePixels: maxPixels,
		ImageEdge:   2 * max(p.w, 2*p.h),
		Unzipped:    unzipped,
		Columns:     min(preview.DefaultLimits.Columns, p.w),
		Lines:       max(1, lines),
	})
}

func (p *page) file(path string, fi os.FileInfo) {
	res, err := p.open(path, p.left())
	if err != nil {
		p.wrap(ui.Warning.Render(reason(err)))
		return
	}
	facts := []string{clean(res.Format)}
	if res.Kind == preview.KindImage {
		for _, kv := range res.Info {
			if size, ok := strings.CutPrefix(kv, msg.T("info.dimensions")+"\t"); ok {
				facts = append(facts, size)
			}
		}
	}
	p.facts(append(facts, preview.HumanSize(fi.Size()), fi.ModTime().Format(stamp))...)
	p.lines = append(p.lines, "")
	switch res.Kind {
	case preview.KindText:
		p.text(res)
	case preview.KindImage:
		p.picture(res)
	default:
		if res.Kind == preview.KindMissing {
			if names, ok := deps.Installable(preview.Packages(res.Deps)); ok {
				p.wrap(ui.Warning.Render(msg.T("panel.installable", strings.Join(names, msg.T("view.list_separator")))))
			} else {
				var progs []string
				for _, d := range res.Deps {
					progs = append(progs, d.Program)
				}
				p.wrap(ui.Warning.Render(msg.T("panel.missing", strings.Join(progs, msg.T("view.list_separator")))))
			}
		} else if res.Note != "" {
			p.wrap(ui.Faint.Render(clean(res.Note)))
		}
		p.info(res.Info)
	}
}

func (p *page) text(res preview.Result) {
	if len(res.Lines) == 0 {
		note := res.Note
		if note == "" {
			note = msg.T("panel.empty_file")
		}
		p.wrap(ui.Faint.Render(clean(note)))
		return
	}
	lines := res.Lines
	if len(res.Styled) == len(lines) {
		lines = res.Styled
	}
	for _, l := range lines {
		if p.left() < 1 {
			return
		}
		l = unjoin.Replace(l)
		if res.Aligned {
			p.cut(l)
		} else {
			p.wrap(l)
		}
	}
}

func (p *page) picture(res preview.Result) {
	b := res.Image.Bounds()
	// Two pixels a cell; a small icon is not blown up to fill the panel.
	cols, rows := termimg.FitCells(res.Image, min(p.w, b.Dx()), min(p.left(), (b.Dy()+1)/2), termimg.Cell{W: 1, H: 2})
	p.lines = append(p.lines, termimg.BlockRows(res.Image, cols, rows)...)
}

// info lists the facts the line under the name does not have.
func (p *page) info(info []string) {
	for _, kv := range info {
		k, v, _ := strings.Cut(kv, "\t")
		if k == msg.T("info.name") || k == msg.T("info.size") || k == msg.T("info.modified") {
			continue
		}
		p.wrap(ui.Faint.Render(k) + " " + clean(v))
	}
}

// --- folders -----------------------------------------------------------------

type entry struct {
	name string
	dir  bool
	link bool
}

func (p *page) folder(path string, fi os.FileInfo) {
	entries, hidden, more, err := p.list(path)
	if err != nil && len(entries) == 0 && hidden == 0 {
		p.wrap(ui.Warning.Render(reason(err)))
		return
	}
	dirs := 0
	readme := ""
	for _, e := range entries {
		if e.dir {
			dirs++
		} else if betterReadme(e.name, readme) {
			readme = e.name
		}
	}
	files := len(entries) - dirs
	count := func(n int) string {
		if more {
			return strconv.Itoa(n) + "+"
		}
		return strconv.Itoa(n)
	}
	var facts []string
	if dirs > 0 {
		facts = append(facts, msg.N("panel.dirs", dirs, count(dirs)))
	}
	if files > 0 {
		facts = append(facts, msg.N("panel.files", files, count(files)))
	}
	if hidden > 0 {
		facts = append(facts, msg.N("panel.hidden", hidden, count(hidden)))
	}
	if len(facts) == 0 {
		facts = append(facts, msg.T("panel.empty_dir"))
	}
	p.facts(append(facts, msg.T("panel.modified", fi.ModTime().Format(stamp)))...)
	if len(entries) == 0 {
		return
	}
	p.lines = append(p.lines, "")

	// The README is worth more room than the names.
	room := p.left()
	var about preview.Result
	if readme != "" && room >= 6 {
		about, err = p.open(filepath.Join(path, readme), room)
		if err == nil && about.Kind == preview.KindText && !about.Aligned && len(about.Lines) > 0 {
			room = max(3, room/3)
		} else {
			about = preview.Result{}
		}
	}
	p.names(entries, room, more)
	if len(about.Lines) > 0 {
		p.lines = append(p.lines, "")
		p.cut(ui.Faint.Render("── " + clean(readme) + " ──"))
		p.text(about)
	}
}

// list reads the folder, folders first and then by name. more is set when
// it holds more than was read.
func (p *page) list(path string) (entries []entry, hidden int, more bool, err error) {
	fh, err := os.Open(path)
	if err != nil {
		return nil, 0, false, err
	}
	defer fh.Close()
	for {
		if err := p.ctx.Err(); err != nil {
			return nil, 0, false, err
		}
		if len(entries)+hidden >= maxEntries {
			more = true
			break
		}
		var des []os.DirEntry
		des, err = fh.ReadDir(256)
		for _, de := range des {
			if strings.HasPrefix(de.Name(), ".") {
				hidden++
				continue
			}
			e := entry{name: de.Name(), dir: de.IsDir(), link: de.Type()&os.ModeSymlink != 0}
			if e.link && p.ctx.Err() == nil {
				if fi, err := os.Stat(filepath.Join(path, e.name)); err == nil {
					e.dir = fi.IsDir()
				}
			}
			entries = append(entries, e)
		}
		if err != nil {
			break
		}
	}
	if errors.Is(err, io.EOF) {
		err = nil
	}
	slices.SortFunc(entries, func(a, b entry) int {
		if a.dir != b.dir {
			if a.dir {
				return -1
			}
			return 1
		}
		if c := strings.Compare(strings.ToLower(a.name), strings.ToLower(b.name)); c != 0 {
			return c
		}
		return strings.Compare(a.name, b.name)
	})
	return entries, hidden, more, err
}

// names lists the first entries in at most room lines, the last of which
// says how many are not shown.
func (p *page) names(entries []entry, room int, more bool) {
	show := len(entries)
	if show > room || more {
		show = min(show, max(0, room-1))
	}
	for _, e := range entries[:show] {
		name := clean(e.name)
		if e.dir {
			name = ui.Heading.Render(name + "/")
		}
		if e.link {
			name += ui.Faint.Render(" →")
		}
		p.cut(name)
	}
	if rest := len(entries) - show; rest > 0 {
		n := strconv.Itoa(rest)
		if more {
			n += "+"
		}
		p.cut(ui.Faint.Render(msg.N("panel.more", rest, n)))
	}
}

// readmeExts are the endings a README may have, best first.
var readmeExts = []string{".md", ".markdown", "", ".txt", ".rst", ".org", ".adoc"}

func readmeRank(name string) int {
	ext := strings.ToLower(filepath.Ext(name))
	if !strings.EqualFold(strings.TrimSuffix(name, filepath.Ext(name)), "readme") {
		return -1
	}
	return slices.Index(readmeExts, ext)
}

func betterReadme(name, than string) bool {
	r := readmeRank(name)
	return r >= 0 && (than == "" || r < readmeRank(than))
}
