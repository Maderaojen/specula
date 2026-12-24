package view

import (
	"os"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/Maderaojen/specula/locale"
	"github.com/Maderaojen/specula/preview"
)

func TestKeyName(t *testing.T) {
	cases := map[string]string{
		"\x1b[C": "next", "\x1b[D": "prev", " ": "next", "q": "quit", "\x1b": "quit",
		"\x03": "quit", "i": "info", "g": "first", "G": "last", "x": "",
	}
	for in, want := range cases {
		if got := keyName([]byte(in)); got != want {
			t.Errorf("%q = %q, want %q", in, got, want)
		}
	}
}

func loaded(lines []string, w, h int) *Model {
	m := &Model{w: w, h: h, wrap: true}
	m.Update(loadedMsg{res: preview.Result{Kind: preview.KindText, Format: "文字", Lines: lines}})
	return m
}

func TestWrapCJK(t *testing.T) {
	long := strings.Repeat("裝潢", 40) // 160 cells
	m := loaded([]string{long, "短"}, 50, 20)
	m.layout()
	if len(m.rows) < 4 {
		t.Fatalf("rows = %d", len(m.rows))
	}
	for _, r := range m.rows {
		if w := ansi.StringWidth(r.plain); w > m.textWidth() {
			t.Errorf("row %d cells wider than %d", w, m.textWidth())
		}
	}
	if !m.rows[0].first || m.rows[1].first || m.rows[len(m.rows)-1].line != 1 {
		t.Error("line numbers belong on the first piece only")
	}
	m.key(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("w")})
	m.layout()
	if len(m.rows) != 2 {
		t.Errorf("no-wrap rows = %d", len(m.rows))
	}
}

func TestSearch(t *testing.T) {
	var lines []string
	for i := 0; i < 200; i++ {
		lines = append(lines, "line")
	}
	lines[150] = "找到 Needle 了"
	m := loaded(lines, 80, 20)
	m.layout()
	m.runSearch("needle")
	if len(m.matches) != 1 || m.matches[0] != 150 {
		t.Fatalf("matches = %v", m.matches)
	}
	if m.top > 150 || m.top+m.bodyRows() <= 150 {
		t.Errorf("match not on screen: top %d", m.top)
	}
	if !strings.Contains(m.View(), "Needle") {
		t.Error("view does not show the match")
	}
}

func TestMain(m *testing.M) {
	locale.Use(locale.TraditionalChinese)
	os.Exit(m.Run())
}

// Without apt-get there is nothing to press: the screen only names what is
// missing, and "i" shows the file's facts.
func TestMissingWithoutPackageManager(t *testing.T) {
	setCanInstall(t, false)
	m := &Model{w: 80, h: 20}
	m.Update(loadedMsg{res: preview.Result{Kind: preview.KindMissing, Format: "PDF",
		Deps: []preview.Dep{{Program: "pdftotext", Package: "poppler-utils"}, {Program: "pdfinfo", Package: "poppler-utils"}}}})
	v := m.View()
	if !strings.Contains(v, "預覽PDF需要 pdftotext、pdfinfo，這台還沒裝。") {
		t.Errorf("the missing programs are not named:\n%s", v)
	}
	if strings.Contains(v, "安裝") || strings.Contains(v, "poppler-utils") || m.btnY != 0 {
		t.Errorf("an install button is offered:\n%s", v)
	}
	if cmd := m.key(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("i")}); cmd != nil || m.showInfo {
		t.Error("i should toggle the facts, not install")
	}
}

func setCanInstall(t *testing.T, can bool) {
	old := canInstall
	canInstall = func() bool { return can }
	t.Cleanup(func() { canInstall = old })
}

func TestImageVar(t *testing.T) {
	for app, want := range map[string]string{"instrumenta": "INSTRUMENTA_IMAGE", "my-tool": "MY_TOOL_IMAGE", "": ""} {
		if got := (Options{App: app}).imageVar(); got != want {
			t.Errorf("%q = %q, want %q", app, got, want)
		}
	}
}

func TestMissingShowsButton(t *testing.T) {
	setCanInstall(t, true)
	m := &Model{w: 80, h: 20}
	m.Update(loadedMsg{res: preview.Result{Kind: preview.KindMissing, Format: "PDF",
		Deps: []preview.Dep{{Program: "pdftotext", Package: "poppler-utils"}}}})
	v := m.View()
	if !strings.Contains(v, "安裝 poppler-utils") || m.btnY == 0 {
		t.Errorf("no install button (row %d):\n%s", m.btnY, v)
	}
}

func TestText(t *testing.T) {
	m := Text("autounattend.xml", "將寫入隨身碟的檔案", "<a>\n  <b>x</b>\n</a>\n", 80, 20)
	v := m.View()
	if !strings.Contains(v, "autounattend.xml") || !strings.Contains(v, "將寫入隨身碟的檔案") || !strings.Contains(ansi.Strip(v), "<b>x</b>") {
		t.Errorf("view:\n%s", v)
	}
}
