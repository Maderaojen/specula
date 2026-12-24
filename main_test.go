package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

// A file, hidden or not, is shown at once, and closing it leaves.
func TestFile(t *testing.T) {
	for _, name := range []string{"b.txt", ".hidden"} {
		p := filepath.Join(t.TempDir(), name)
		if err := os.WriteFile(p, []byte("what is inside\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		s, err := open(p)
		if err != nil {
			t.Fatal(err)
		}
		drive(s, tea.WindowSizeMsg{Width: 80, Height: 20})
		if v := ansi.Strip(s.View()); !strings.Contains(v, "what is inside") {
			t.Errorf("%s is not shown:\n%s", name, v)
		}
		if !drive(s, tea.KeyMsg{Type: tea.KeyEsc}) {
			t.Error("closing the file does not leave")
		}
	}
}

func TestFolder(t *testing.T) {
	d := t.TempDir()
	if err := os.WriteFile(filepath.Join(d, "a.txt"), []byte("what is inside\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	s, err := open(d)
	if err != nil {
		t.Fatal(err)
	}
	drive(s, tea.WindowSizeMsg{Width: 80, Height: 20})
	drive(s, tea.KeyMsg{Type: tea.KeyEnter})
	if v := ansi.Strip(s.View()); !strings.Contains(v, "what is inside") {
		t.Errorf("enter does not open the file:\n%s", v)
	}
	if drive(s, tea.KeyMsg{Type: tea.KeyEsc}) || !strings.Contains(ansi.Strip(s.View()), "a.txt") {
		t.Error("closing the file does not lead back to the folder")
	}
	if !drive(s, tea.KeyMsg{Type: tea.KeyEsc}) {
		t.Error("esc does not leave the folder")
	}
}

func TestArguments(t *testing.T) {
	for _, c := range []struct {
		args string
		code int
	}{{"--version", 0}, {"--help", 0}, {"--nonsense", 2}, {"a b", 2}, {"no-such-file", 1}} {
		var out, errs bytes.Buffer
		if got := run(strings.Fields(c.args), &out, &errs); got != c.code {
			t.Errorf("%s = %d, want %d", c.args, got, c.code)
		}
		if (out.Len() > 0) != (c.code == 0) || (errs.Len() > 0) != (c.code != 0) {
			t.Errorf("%s: out %q, errors %q", c.args, &out, &errs)
		}
	}
}

// drive delivers m and what follows from it, and reports whether the program
// ends. Animation is left out.
func drive(s *screen, m tea.Msg) bool {
	queue := []tea.Msg{m}
	for n := 0; len(queue) > 0 && n < 50; n++ {
		m, queue = queue[0], queue[1:]
		switch m := m.(type) {
		case nil:
			continue
		case tea.QuitMsg:
			return true
		case tea.BatchMsg:
			for _, c := range m {
				if c != nil {
					queue = append(queue, c())
				}
			}
			continue
		}
		if _, cmd := s.Update(m); cmd != nil {
			queue = append(queue, cmd())
		}
	}
	return false
}
