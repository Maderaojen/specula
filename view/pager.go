// Package view shows what package preview produces, over the whole screen:
// a pager for text (scroll, search, wrap) and a gallery for pictures. Both
// are Bubble Tea parts of a larger program and report back with CloseMsg or
// GalleryDoneMsg.
package view

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/Maderaojen/specula/deps"
	"github.com/Maderaojen/specula/internal/msg"
	"github.com/Maderaojen/specula/preview"
	"github.com/Maderaojen/specula/ui"
)

// Options describe the calling program.
type Options struct {
	// App is its command name, e.g. "instrumenta". The install prompts show
	// it, and <APP>_IMAGE=iterm2|kitty|blocks overrides how pictures are
	// drawn.
	App string
	// DryRun shows the install command instead of running it.
	DryRun bool
}

// imageVar is the variable that overrides how pictures are drawn.
func (o Options) imageVar() string {
	if o.App == "" {
		return ""
	}
	return strings.Map(func(r rune) rune {
		if r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' {
			return r
		}
		return '_'
	}, strings.ToUpper(o.App)) + "_IMAGE"
}

// installable is deps.Installable; tests replace it.
var installable = deps.Installable

// CloseMsg tells the parent the pager is done.
type CloseMsg struct{}

// PictureReadyMsg says that the program a picture needed is installed now, so
// NewGallery can show it. A parent that ignores it keeps the pager, with the
// facts about the picture.
type PictureReadyMsg struct{ Path string }

type loadedMsg struct {
	res preview.Result
	err error
}

type installedMsg struct{ err error }

// Model is the text pager.
type Model struct {
	path string
	opt  Options
	w, h int

	loading bool
	res     preview.Result
	err     error
	spin    spinner.Model
	cancel  context.CancelFunc

	rows     []row // display rows after wrapping
	rowsW    int   // width rows were built for
	top      int
	wrap     bool
	showInfo bool

	searching bool
	search    textinput.Model
	query     string
	matches   []int // line indices
	match     int

	flash string
	no    bool // the question whether to install has "not now" chosen
}

// row is one screen row: a piece of a source line.
type row struct {
	line  int  // index into Lines
	first bool // first piece of its line (shows the line number)
	plain string
	style string // with colour, or ""
}

// Open starts loading path and returns the pager and the command that
// loads it.
func Open(path string, opt Options, w, h int) (*Model, tea.Cmd) {
	ctx, cancel := context.WithCancel(context.Background())
	sp := spinner.New()
	sp.Spinner = spinner.Dot
	m := &Model{path: path, opt: opt, w: w, h: h, loading: true, wrap: true, spin: sp, cancel: cancel}
	load := func() tea.Msg {
		res, err := preview.Open(ctx, path, preview.DefaultLimits)
		return loadedMsg{res, err}
	}
	return m, tea.Batch(load, m.spin.Tick)
}

func (m *Model) Init() tea.Cmd { return nil }

func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
		return m, nil
	case spinner.TickMsg:
		if !m.loading {
			return m, nil
		}
		var cmd tea.Cmd
		m.spin, cmd = m.spin.Update(msg)
		return m, cmd
	case loadedMsg:
		m.loading = false
		m.res, m.err = msg.res, msg.err
		m.rows, m.rowsW = nil, 0
		m.showInfo = m.res.Kind == preview.KindInfo || m.res.Kind == preview.KindMissing && !m.asking()
		return m, nil
	case installedMsg:
		if msg.err != nil {
			m.flash = ui.Bad.Render(text("view.install_failed", preview.Clean(msg.err.Error())))
			return m, nil
		}
		// Load again now that the program is there.
		nm, cmd := Open(m.path, m.opt, m.w, m.h)
		nm.flash = ui.Good.Render(text("view.installed"))
		*m = *nm
		if f, err := preview.Stat(m.path); err == nil && preview.IsImage(f) && len(preview.MissingDeps(preview.Find(f).Deps())) == 0 {
			ready := PictureReadyMsg{m.path}
			return m, tea.Batch(cmd, func() tea.Msg { return ready })
		}
		return m, cmd
	case tea.MouseMsg:
		if m.asking() {
			return m, m.click(msg)
		}
		switch msg.Button {
		case tea.MouseButtonWheelUp:
			m.scroll(-3)
		case tea.MouseButtonWheelDown:
			m.scroll(3)
		}
		return m, nil
	case tea.KeyMsg:
		return m, m.key(msg)
	}
	if m.searching {
		var cmd tea.Cmd
		m.search, cmd = m.search.Update(msg)
		return m, cmd
	}
	return m, nil
}

func (m *Model) close() tea.Cmd {
	if m.cancel != nil {
		m.cancel()
	}
	return func() tea.Msg { return CloseMsg{} }
}

func (m *Model) key(k tea.KeyMsg) tea.Cmd {
	key := k.String()
	m.flash = ""
	if m.searching {
		switch key {
		case "esc":
			m.searching = false
		case "enter":
			m.searching = false
			m.runSearch(m.search.Value())
		default:
			var cmd tea.Cmd
			m.search, cmd = m.search.Update(k)
			return cmd
		}
		return nil
	}
	if m.asking() {
		switch key {
		case "left", "right", "up", "down", "tab", "shift+tab", "h", "l":
			m.no = !m.no
		case "enter":
			if m.no {
				return m.close()
			}
			return m.install()
		case "y", "i":
			return m.install()
		case "n", "q", "esc", "backspace":
			return m.close()
		}
		return nil
	}
	page := m.bodyRows()
	switch key {
	case "q", "esc", "left", "h", "backspace":
		return m.close()
	case "up", "k":
		m.scroll(-1)
	case "down", "j", "enter":
		m.scroll(1)
	case "pgup", "b", "ctrl+b":
		m.scroll(-page)
	case "pgdown", " ", "f", "ctrl+f":
		m.scroll(page)
	case "ctrl+u":
		m.scroll(-page / 2)
	case "ctrl+d":
		m.scroll(page / 2)
	case "home", "g":
		m.top = 0
	case "end", "G":
		m.top = len(m.rows)
		m.scroll(0)
	case "w":
		m.wrap = !m.wrap
		m.rows, m.rowsW = nil, 0
	case "i":
		m.showInfo = !m.showInfo
	case "/":
		m.searching = true
		m.search = textinput.New()
		m.search.Prompt = "/"
		m.search.SetValue(m.query)
		m.search.CursorEnd()
		m.search.Focus()
		return textinput.Blink
	case "n":
		m.nextMatch(1)
	case "N":
		m.nextMatch(-1)
	}
	return nil
}

// asking reports whether the screen is the question to install what is missing.
func (m *Model) asking() bool {
	if m.loading || m.err != nil || m.res.Kind != preview.KindMissing {
		return false
	}
	_, ok := installable(preview.Packages(m.res.Deps))
	return ok
}

func (m *Model) install() tea.Cmd {
	pkgs := preview.Packages(m.res.Deps)
	if m.opt.DryRun {
		m.flash = ui.Warning.Render("[dry-run] " + deps.InstallLine(pkgs))
		return nil
	}
	cmd := deps.InstallCmd(m.opt.App, pkgs)
	// The terminal itself, also when the program draws through a wrapper:
	// a password and a progress bar need it.
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	return tea.ExecProcess(cmd, func(err error) tea.Msg { return installedMsg{err} })
}

// click presses the button under the mouse; both can be on one line.
func (m *Model) click(at tea.MouseMsg) tea.Cmd {
	if at.Action != tea.MouseActionPress || at.Button != tea.MouseButtonLeft {
		return nil
	}
	lines := strings.Split(ansi.Strip(m.View()), "\n")
	if at.Y < 0 || at.Y >= len(lines) {
		return nil
	}
	names, _ := installable(preview.Packages(m.res.Deps))
	on := func(label string) bool {
		before, _, found := strings.Cut(lines[at.Y], label)
		x := ansi.StringWidth(before)
		return found && at.X >= x && at.X < x+ansi.StringWidth(label)
	}
	switch {
	case on(ansi.Strip(ui.InstallButton(names))):
		return m.install()
	case on("  " + text("view.install_no") + "  "):
		return m.close()
	}
	return nil
}

// question asks whether to install, in a box in the middle.
func (m *Model) question() string {
	names, _ := installable(preview.Packages(m.res.Deps))
	w := max(min(m.w-2, 60)-6, 8)
	yes, no := ui.InstallButton(names), ui.Faint.Render("  "+text("view.install_no")+"  ")
	if m.no {
		yes, no = ui.PlainInstallButton(names), ui.Selected.Render("  "+text("view.install_no")+"  ")
	}
	buttons := yes + "  " + no
	if ansi.StringWidth(buttons) > w {
		buttons = yes + "\n" + no
	}
	box := ui.Box.BorderForeground(ui.Accent).Padding(1, 2).Render(strings.Join([]string{
		ui.Heading.Render(ansi.Wrap(text("view.install_title", m.res.Format), w, "")),
		"",
		ansi.Wrap(text("view.install_ask", strings.Join(names, text("view.list_separator"))), w, ""),
		"",
		buttons,
	}, "\n"))
	return lipgloss.PlaceHorizontal(m.w, lipgloss.Center, box)
}

// --- layout ------------------------------------------------------------------

func (m *Model) gutter() int {
	n := len(m.res.Lines)
	w := len(fmt.Sprint(n))
	if w < 3 {
		w = 3
	}
	return w + 1
}

func (m *Model) textWidth() int {
	w := m.w - m.gutter() - 2
	if w < 10 {
		w = 10
	}
	return w
}

// headerRows counts the rows above the text.
func (m *Model) headerRows() int {
	n := 3 // title, format line, blank
	if m.res.Note != "" {
		n++
	}
	if m.showInfo {
		n += len(m.res.Info) + 1
	}
	return n
}

func (m *Model) bodyRows() int {
	n := m.h - m.headerRows() - 2 // footer and flash
	if n < 3 {
		n = 3
	}
	return n
}

// layout splits lines into screen rows for the current width.
func (m *Model) layout() {
	w := m.textWidth()
	if m.rows != nil && m.rowsW == w {
		return
	}
	m.rows, m.rowsW = m.rows[:0], w
	for i, plain := range m.res.Lines {
		styled := ""
		if i < len(m.res.Styled) {
			styled = m.res.Styled[i]
		}
		if !m.wrap || ansi.StringWidth(plain) <= w {
			if !m.wrap {
				plain = ansi.Truncate(plain, w, "…")
				if styled != "" {
					styled = ansi.Truncate(styled, w, "…")
				}
			}
			m.rows = append(m.rows, row{line: i, first: true, plain: plain, style: styled})
			continue
		}
		ps := strings.Split(ansi.Hardwrap(plain, w, true), "\n")
		var ss []string
		if styled != "" {
			ss = strings.Split(ansi.Hardwrap(styled, w, true), "\n")
			if len(ss) != len(ps) {
				ss = nil // the two wrapped differently: drop colour for this line
			}
		}
		for j, p := range ps {
			r := row{line: i, first: j == 0, plain: p}
			if ss != nil {
				r.style = ss[j]
			}
			m.rows = append(m.rows, r)
		}
	}
	m.scroll(0)
}

func (m *Model) scroll(d int) {
	m.top += d
	if max := len(m.rows) - m.bodyRows(); m.top > max {
		m.top = max
	}
	if m.top < 0 {
		m.top = 0
	}
}

// --- search ------------------------------------------------------------------

func (m *Model) runSearch(q string) {
	m.query = q
	m.matches = nil
	if q == "" {
		return
	}
	lq := strings.ToLower(q)
	for i, l := range m.res.Lines {
		if strings.Contains(strings.ToLower(l), lq) {
			m.matches = append(m.matches, i)
		}
	}
	if len(m.matches) == 0 {
		m.flash = ui.Warning.Render(text("view.not_found", preview.Clean(q)))
		return
	}
	// The first match at or after the screen's top.
	m.layout()
	cur := 0
	if m.top < len(m.rows) {
		cur = m.rows[m.top].line
	}
	m.match = 0
	for i, l := range m.matches {
		if l >= cur {
			m.match = i
			break
		}
	}
	m.showMatch()
}

func (m *Model) nextMatch(d int) {
	if len(m.matches) == 0 {
		if m.query != "" {
			m.flash = ui.Warning.Render(text("view.not_found", preview.Clean(m.query)))
		}
		return
	}
	m.match = (m.match + d + len(m.matches)) % len(m.matches)
	m.showMatch()
}

func (m *Model) showMatch() {
	line := m.matches[m.match]
	for i, r := range m.rows {
		if r.line == line {
			m.top = i - m.bodyRows()/3
			break
		}
	}
	m.scroll(0)
	m.flash = ui.Faint.Render(text("view.match", m.match+1, len(m.matches)))
}

// highlight marks the query in a plain row.
func highlight(s, q string) string {
	if q == "" {
		return s
	}
	ls, lq := strings.ToLower(s), strings.ToLower(q)
	if len(ls) != len(s) || len(lq) != len(q) {
		return s // lower-casing changed byte lengths: offsets would not line up
	}
	var b strings.Builder
	for {
		i := strings.Index(ls, lq)
		if i < 0 {
			b.WriteString(s)
			return b.String()
		}
		b.WriteString(s[:i])
		b.WriteString(lipgloss.NewStyle().Reverse(true).Render(s[i : i+len(q)]))
		s, ls = s[i+len(q):], ls[i+len(q):]
	}
}

// --- view --------------------------------------------------------------------

func (m *Model) View() string {
	var b strings.Builder
	title := ui.Title.Render(text("view.title")) + " " + ui.Heading.Render(ui.Trunc(preview.Clean(filepath.Base(m.path)), m.w-12))
	b.WriteString(title + "\n")
	if m.loading {
		b.WriteString("\n " + m.spin.View() + " " + text("view.loading") + "\n")
		return m.finish(b.String(), ui.Help("esc", text("view.help_back")))
	}
	if m.err != nil {
		b.WriteString("\n" + ui.Bad.Render(text("preview.failed", preview.Clean(m.err.Error()))) + "\n")
		return m.finish(b.String(), ui.Help("esc", text("view.help_back")))
	}
	r := &m.res
	b.WriteString(ui.Faint.Render(r.Format) + "\n")
	if r.Note != "" {
		b.WriteString(ui.Warning.Render(r.Note) + "\n")
	}
	if m.showInfo {
		b.WriteString(infoBlock(r.Info) + "\n")
	}
	b.WriteString("\n")

	if r.Kind == preview.KindMissing {
		if m.asking() {
			b.WriteString(m.question() + "\n")
			return m.finish(b.String(), ui.Help("←→", text("view.help_choose"), "enter", text("view.help_confirm"), "esc", text("view.help_back")))
		}
		var progs []string
		for _, d := range r.Deps {
			progs = append(progs, d.Program)
		}
		b.WriteString(ui.Warning.Render(text("view.missing", r.Format, strings.Join(progs, text("view.list_separator")))) + "\n")
		return m.finish(b.String(), ui.Help("esc", text("view.help_back")))
	}
	if r.Kind == preview.KindInfo || r.Kind == preview.KindImage {
		return m.finish(b.String(), ui.Help("esc", text("view.help_back")))
	}

	m.layout()
	body := m.bodyRows()
	if len(m.rows) == 0 {
		b.WriteString(ui.Faint.Render(text("view.empty")) + "\n")
	}
	gw := m.gutter()
	cur := -1
	if len(m.matches) > 0 {
		cur = m.matches[m.match]
	}
	for i := m.top; i < m.top+body && i < len(m.rows); i++ {
		rw := m.rows[i]
		num := strings.Repeat(" ", gw)
		if rw.first {
			num = fmt.Sprintf("%*d ", gw-1, rw.line+1)
		}
		g := ui.Faint.Render(num)
		if rw.line == cur {
			g = ui.Key.Render(num)
		}
		shown := rw.style
		if shown == "" || (m.query != "" && rw.line == cur) {
			shown = highlight(rw.plain, m.query)
		}
		b.WriteString(g + " " + shown + "\x1b[0m\n")
	}
	pos := ""
	if len(m.rows) > body {
		end := min(m.top+body, len(m.rows))
		pct := 100 * end / len(m.rows)
		pos = fmt.Sprintf("%d%%", pct)
	}
	help := ui.Help("↑↓", text("view.help_scroll"), text("view.help_page_keys"), text("view.help_page"),
		"/", text("view.help_search"), "n/N", text("view.help_next"), "w", text("view.help_wrap"),
		"i", text("view.help_info"), "esc", text("view.help_back"))
	if m.searching {
		help = m.search.View() + "  " + ui.Faint.Render(text("view.search_hint"))
	}
	return m.finish(b.String(), help+"  "+ui.Faint.Render(pos))
}

// finish pins the flash and footer to the bottom of the screen and
// records where the install button landed.
func (m *Model) finish(body, footer string) string {
	lines := strings.Split(strings.TrimSuffix(body, "\n"), "\n")
	max := m.h - 2
	if max < 1 {
		max = 1
	}
	if len(lines) > max {
		lines = lines[:max]
	}
	for len(lines) < max {
		lines = append(lines, "")
	}
	return strings.Join(lines, "\n") + "\n" + m.flash + "\n" + ansi.Truncate(footer, m.w, "")
}

func infoBlock(info []string) string {
	var lines []string
	labels := 10
	for _, kv := range info {
		k, _, _ := strings.Cut(kv, "\t")
		labels = max(labels, ui.Width(k))
	}
	for _, kv := range info {
		k, v, _ := strings.Cut(kv, "\t")
		lines = append(lines, "  "+ui.Faint.Render(ui.Fit(k, labels))+" "+v)
	}
	return strings.Join(lines, "\n")
}

// text is msg.T under a name that a variable called msg does not hide.
func text(key string, args ...any) string { return msg.T(key, args...) }

// Text shows text that is not in a file, e.g. a file about to be written,
// in the same pager. format is the line under the title; name picks the syntax colouring and the title.
func Text(name, format, content string, w, h int) *Model {
	lines := preview.SplitLines(content) // also removes control characters
	return &Model{path: name, w: w, h: h, wrap: true, res: preview.Result{
		Kind: preview.KindText, Format: format, Lines: lines, Styled: preview.Highlight(name, lines),
	}}
}
