package browse

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"

	"github.com/Maderaojen/specula/view"
)

func press(m *Model, keys ...tea.KeyType) tea.Msg {
	var out tea.Msg
	for _, k := range keys {
		_, cmd := m.Update(tea.KeyMsg{Type: k})
		out = nil
		if cmd != nil {
			out = cmd()
		}
	}
	return out
}

func TestBrowse(t *testing.T) {
	lipgloss.SetColorProfile(termenv.TrueColor)
	defer lipgloss.SetColorProfile(termenv.Ascii)
	d := t.TempDir()
	if err := os.MkdirAll(filepath.Join(d, "sub", "deep"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"b.txt", "a.txt", ".hidden"} {
		if err := os.WriteFile(filepath.Join(d, n), []byte("hi"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	m := New(d, "demo", view.Options{App: "demo"}, 100, 20)
	v := ansi.Strip(m.View())
	if !strings.Contains(v, "3 items, files total 4B") || strings.Contains(v, ".hidden") {
		t.Errorf("view:\n%s", v)
	}
	if strings.Index(v, "sub/") > strings.Index(v, "a.txt") || strings.Index(v, "a.txt") > strings.Index(v, "b.txt") {
		t.Errorf("not folders first, then by name:\n%s", v)
	}
	press(m, tea.KeyEnter)
	// The colour of the subfolder must survive cleaning the path.
	if v := m.View(); strings.Contains(v, "�") || !strings.Contains(ansi.Strip(v), d+"  "+string(filepath.Separator)+"sub\n") {
		t.Errorf("the path line is garbled:\n%q", strings.Split(v, "\n")[1])
	}
	press(m, tea.KeyLeft, tea.KeyLeft) // the second stays: d is the top
	if !strings.Contains(ansi.Strip(m.View()), "3 items") {
		t.Error("not back in the top folder")
	}
	if _, ok := press(m, tea.KeyEsc).(CloseMsg); !ok {
		t.Error("esc does not leave the browser")
	}
}
