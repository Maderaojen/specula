// Package browse is a full-screen file browser: folders page by page, files
// opened in package view (pager or picture gallery). Open it on any folder;
// it tells its parent with CloseMsg that the user left.
package browse

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/Maderaojen/specula/internal/msg"
	"github.com/Maderaojen/specula/preview"
	"github.com/Maderaojen/specula/ui"
	"github.com/Maderaojen/specula/view"
)

// CloseMsg tells the parent the user left the browser.
type CloseMsg struct{}

type entry struct {
	name string
	dir  bool
	link bool
	size int64
	mod  time.Time
}

// Model is the browser.
type Model struct {
	root  string // the user cannot go above it
	dir   string
	title string // e.g. "sdc1 DATA"
	opt   view.Options
	w, h  int

	entries  []entry
	list     ui.List
	err      error
	hidden   bool
	dirBytes int64
	flash    string

	pv *view.Model // the open preview, if any
}

// New opens a browser on root. title names what is browsed.
func New(root, title string, opt view.Options, w, h int) *Model {
	root = filepath.Clean(root)
	m := &Model{root: root, dir: root, title: title, opt: opt, w: w, h: h}
	m.load()
	return m
}

// Select moves the cursor to name in the current folder.
func (m *Model) Select(name string) {
	for i, e := range m.entries {
		if e.name == name {
			m.list.Cursor = i
		}
	}
	m.list.Height = m.rows()
	m.list.Clamp()
}

// OpenSelected previews the entry under the cursor, as enter does.
func (m *Model) OpenSelected() tea.Cmd { return m.enter() }

// Open puts the cursor on the file called name, also a hidden one.
// OpenSelected then shows it.
func (m *Model) Open(name string) error {
	if _, err := os.Lstat(filepath.Join(m.dir, name)); err != nil {
		return err
	}
	if !m.has(name) {
		m.hidden = true
		m.load()
	}
	m.Select(name)
	return m.err
}

func (m *Model) has(name string) bool {
	return slices.ContainsFunc(m.entries, func(e entry) bool { return e.name == name })
}

func (m *Model) Init() tea.Cmd { return nil }

func (m *Model) load() {
	m.entries, m.err, m.dirBytes = nil, nil, 0
	des, err := os.ReadDir(m.dir)
	if err != nil {
		m.err = err
	}
	for _, de := range des {
		name := de.Name()
		if !m.hidden && strings.HasPrefix(name, ".") {
			continue
		}
		e := entry{name: name, dir: de.IsDir(), link: de.Type()&os.ModeSymlink != 0}
		if fi, err := de.Info(); err == nil {
			e.size, e.mod = fi.Size(), fi.ModTime()
			if !e.dir {
				m.dirBytes += e.size
			}
		}
		// A link to a folder opens like a folder.
		if e.link {
			if fi, err := os.Stat(filepath.Join(m.dir, name)); err == nil && fi.IsDir() {
				e.dir = true
			}
		}
		m.entries = append(m.entries, e)
	}
	sort.SliceStable(m.entries, func(i, j int) bool {
		if m.entries[i].dir != m.entries[j].dir {
			return m.entries[i].dir
		}
		return strings.ToLower(m.entries[i].name) < strings.ToLower(m.entries[j].name)
	})
	m.list = ui.List{N: len(m.entries), Height: m.rows()}
}

func (m *Model) path(e entry) string { return filepath.Join(m.dir, e.name) }

func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if ws, ok := msg.(tea.WindowSizeMsg); ok {
		m.w, m.h = ws.Width, ws.Height
	}
	// An open preview owns the screen.
	if m.pv != nil {
		if _, ok := msg.(view.CloseMsg); ok {
			m.pv = nil
			return m, nil
		}
		if ready, ok := msg.(view.PictureReadyMsg); ok {
			m.pv = nil
			return m, m.openFile(ready.Path)
		}
		_, cmd := m.pv.Update(msg)
		return m, cmd
	}
	switch msg := msg.(type) {
	case view.GalleryDoneMsg:
		// Leave the cursor on the picture the gallery ended on.
		m.Select(filepath.Base(msg.Path))
		if msg.Err != nil {
			m.flash = ui.Bad.Render(text("browse.gallery_error", preview.Clean(msg.Err.Error())))
		}
		return m, nil
	case tea.MouseMsg:
		switch msg.Button {
		case tea.MouseButtonWheelUp:
			m.list.Move("up")
		case tea.MouseButtonWheelDown:
			m.list.Move("down")
		}
		return m, nil
	case tea.KeyMsg:
		return m, m.key(msg.String())
	}
	return m, nil
}

func (m *Model) key(key string) tea.Cmd {
	m.flash = ""
	m.list.Height = m.rows()
	switch key {
	case "esc", "q":
		return func() tea.Msg { return CloseMsg{} }
	case "enter", "right", "l":
		return m.enter()
	case "left", "h", "backspace":
		if m.dir == m.root {
			return nil
		}
		prev := filepath.Base(m.dir)
		m.dir = filepath.Dir(m.dir)
		m.load()
		m.Select(prev)
	case ".":
		m.hidden = !m.hidden
		m.load()
	case "r":
		name := ""
		if len(m.entries) > 0 {
			name = m.entries[m.list.Cursor].name
		}
		m.load()
		m.Select(name)
		m.flash = ui.Good.Render(text("browse.refreshed"))
	default:
		m.list.Move(key)
	}
	return nil
}

func (m *Model) enter() tea.Cmd {
	if len(m.entries) == 0 {
		return nil
	}
	e := m.entries[m.list.Cursor]
	if e.dir {
		m.dir = m.path(e)
		m.load()
		return nil
	}
	return m.openFile(m.path(e))
}

// openFile previews a file: pictures in the full-screen gallery (the
// folder's other files reachable with ← →), everything else in the pager.
func (m *Model) openFile(path string) tea.Cmd {
	f, err := preview.Stat(path)
	if err != nil {
		m.flash = ui.Bad.Render(text("browse.open_error", preview.Clean(err.Error())))
		return nil
	}
	if preview.IsImage(f) && len(preview.MissingDeps(preview.Find(f).Deps())) == 0 {
		var paths []string
		idx := 0
		for _, e := range m.entries {
			if e.dir {
				continue
			}
			if m.path(e) == path {
				idx = len(paths)
			}
			paths = append(paths, m.path(e))
		}
		return view.NewGallery(paths, idx, m.opt).Cmd()
	}
	pv, cmd := view.Open(path, m.opt, m.w, m.h)
	m.pv = pv
	return cmd
}

func (m *Model) rows() int {
	n := m.h - 7 // title, where, info, blank, flash, footer, spare
	if n < 3 {
		n = 3
	}
	return n
}

// --- view --------------------------------------------------------------------

func (m *Model) View() string {
	if m.pv != nil {
		return m.pv.View()
	}
	m.list.Height = m.rows()
	m.list.Clamp()
	var b strings.Builder
	b.WriteString(ui.Title.Render(text("browse.title")) + " " + ui.Heading.Render(preview.Clean(m.title)) + "\n")
	where := preview.Clean(m.root)
	if rel, _ := filepath.Rel(m.root, m.dir); rel != "." {
		where += "  " + ui.Key.Render(preview.Clean(string(filepath.Separator)+rel))
	}
	b.WriteString(where + "\n")
	info := msg.N("browse.summary", len(m.entries), len(m.entries), size(m.dirBytes))
	if p := m.list.PageInfo(); p != "" {
		info += "  ·  " + p
	}
	if m.hidden {
		info += "  ·  " + text("browse.hidden_shown")
	}
	b.WriteString(ui.Faint.Render(info) + "\n\n")
	if m.err != nil {
		b.WriteString(ui.Bad.Render(text("browse.dir_error", preview.Clean(m.err.Error()))) + "\n")
	}
	if len(m.entries) == 0 && m.err == nil {
		b.WriteString(ui.Faint.Render("  "+text("browse.empty")) + "\n")
	}
	nameW := max(20, m.w-32)
	start, end := m.list.Visible()
	for i := start; i < end; i++ {
		e := m.entries[i]
		// File names come from the drive: never let one drive the terminal.
		name := preview.Clean(e.name)
		sz := size(e.size)
		if e.dir {
			name += "/"
			sz = ""
		}
		if e.link {
			name += " →"
		}
		mod := ""
		if !e.mod.IsZero() {
			mod = e.mod.Format("2006-01-02 15:04")
		}
		row := ui.Fit(name, nameW) + " " + ui.FitLeft(sz, 7) + "  " + mod
		cursor := "  "
		if i == m.list.Cursor {
			cursor = ui.Key.Render("▸ ")
			row = ui.Selected.Render(row)
		} else if e.dir {
			row = ui.Heading.Render(ui.Fit(name, nameW)) + " " + ui.FitLeft(sz, 7) + "  " + ui.Faint.Render(mod)
		}
		b.WriteString(cursor + row + "\n")
	}
	lines := strings.Split(strings.TrimSuffix(b.String(), "\n"), "\n")
	for len(lines) < m.h-2 {
		lines = append(lines, "")
	}
	if len(lines) > m.h-2 && m.h > 2 {
		lines = lines[:m.h-2]
	}
	footer := ui.Help("↑↓", text("browse.help_select"), "PgUp/PgDn", text("browse.help_page"),
		"enter", text("browse.help_open"), "←", text("browse.help_up"), ".", text("browse.help_hidden"),
		"r", text("browse.help_refresh"), "esc", text("browse.help_back"))
	return strings.Join(lines, "\n") + "\n" + m.flash + "\n" + footer
}

// text is msg.T under a name that a variable called msg does not hide.
func text(key string, args ...any) string { return msg.T(key, args...) }

func size(n int64) string {
	if n < 1024 {
		return fmt.Sprintf("%dB", n)
	}
	f, u := float64(n), "KMGTPE"
	i := -1
	for f >= 1024 && i < len(u)-1 {
		f /= 1024
		i++
	}
	if f >= 100 {
		return fmt.Sprintf("%.0f%c", f, u[i])
	}
	return fmt.Sprintf("%.1f%c", f, u[i])
}
