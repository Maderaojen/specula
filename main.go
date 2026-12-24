// Command specula looks at files in a terminal: a folder to browse, or one
// file to read.
package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"golang.org/x/term"

	"github.com/Maderaojen/specula/browse"
	"github.com/Maderaojen/specula/internal/msg"
	"github.com/Maderaojen/specula/locale"
	"github.com/Maderaojen/specula/preview"
	"github.com/Maderaojen/specula/view"
)

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }

func run(args []string, out, errs io.Writer) int {
	locale.Use(locale.System())
	path, names := ".", false
	for _, a := range args {
		switch {
		case names || a == "-" || !strings.HasPrefix(a, "-"):
			if path != "." {
				fmt.Fprintln(errs, "specula: "+msg.T("cli.one_path"))
				return 2
			}
			path = a
		case a == "--":
			names = true
		case a == "-h" || a == "--help":
			fmt.Fprintln(out, msg.T("cli.help"))
			return 0
		case a == "-V" || a == "--version":
			fmt.Fprintln(out, "specula "+version())
			return 0
		default:
			fmt.Fprintln(errs, "specula: "+msg.T("cli.unknown", preview.Clean(a)))
			return 2
		}
	}
	s, err := open(path)
	if err != nil {
		fmt.Fprintln(errs, "specula: "+msg.T("browse.open_error", preview.Clean(err.Error())))
		return 1
	}
	if !term.IsTerminal(int(os.Stdin.Fd())) || !term.IsTerminal(int(os.Stdout.Fd())) {
		fmt.Fprintln(errs, "specula: "+msg.T("cli.terminal"))
		return 2
	}
	if _, err := tea.NewProgram(s, tea.WithAltScreen(), tea.WithMouseCellMotion()).Run(); err != nil {
		fmt.Fprintln(errs, "specula:", err)
		return 1
	}
	return 0
}

func version() string {
	if b, ok := debug.ReadBuildInfo(); ok && b.Main.Version != "" {
		return strings.TrimPrefix(b.Main.Version, "v")
	}
	return "(devel)"
}

// screen is the browser as a program of its own. Given a file it shows only
// that file: closing it leaves the program.
type screen struct {
	*browse.Model
	file  bool
	sized bool
}

func open(path string) (*screen, error) {
	full, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	fi, err := os.Stat(full)
	if err != nil {
		return nil, err
	}
	opt := view.Options{App: "specula"}
	if fi.IsDir() {
		return &screen{Model: browse.New(full, full, opt, 80, 24)}, nil
	}
	m := browse.New(filepath.Dir(full), filepath.Dir(full), opt, 80, 24)
	return &screen{Model: m, file: true}, m.Open(filepath.Base(full))
}

func (s *screen) Update(m tea.Msg) (tea.Model, tea.Cmd) {
	switch m := m.(type) {
	case browse.CloseMsg:
		return s, tea.Quit
	case view.CloseMsg:
		if s.file {
			return s, tea.Quit
		}
	case view.GalleryDoneMsg:
		if s.file && m.Err == nil {
			return s, tea.Quit
		}
	case tea.KeyMsg:
		if m.String() == "ctrl+c" {
			return s, tea.Quit
		}
	case tea.WindowSizeMsg:
		_, cmd := s.Model.Update(m)
		if s.file && !s.sized { // the size is known now: show the file
			s.sized = true
			cmd = tea.Batch(cmd, s.OpenSelected())
		}
		return s, cmd
	}
	_, cmd := s.Model.Update(m)
	return s, cmd
}
