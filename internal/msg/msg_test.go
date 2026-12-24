package msg

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

var verb = regexp.MustCompile(`%[-+# 0-9.]*[a-zA-Z%]`)

// Every language has the same keys, and each text takes the same arguments.
func TestLanguagesMatch(t *testing.T) {
	en := tables["en"]
	for _, l := range Langs {
		for k, s := range tables[l] {
			base, ok := en[k]
			if !ok {
				t.Errorf("%s: %s is not in en.json", l, k)
				continue
			}
			if a, b := verb.FindAllString(base, -1), verb.FindAllString(s, -1); !slices.Equal(a, b) {
				t.Errorf("%s: %s takes %v, English takes %v", l, k, b, a)
			}
			if strings.TrimSpace(s) == "" {
				t.Errorf("%s: %s is empty", l, k)
			}
		}
		for k := range en {
			if _, ok := tables[l][k]; !ok {
				t.Errorf("%s: %s is missing", l, k)
			}
		}
	}
}

// Every key the code asks for exists, every key is asked for, and no text
// is written into the code instead.
func TestCodeUsesTheKeys(t *testing.T) {
	call := regexp.MustCompile(`"((?:browse|cli|deps|info|panel|preview|termimg|ui|view)\.[a-z_]+)"`)
	han := regexp.MustCompile(`"[^"]*\p{Han}[^"]*"`)
	used := map[string]bool{}
	err := filepath.WalkDir("../..", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
			return err
		}
		src, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		for _, m := range call.FindAllStringSubmatch(string(src), -1) {
			if m[1] == "preview.jpg" {
				continue // a file name
			}
			used[m[1]] = true
			if _, ok := tables["en"][m[1]]; !ok {
				t.Errorf("%s asks for %s, which has no text", p, m[1])
			}
		}
		for _, line := range strings.Split(string(src), "\n") {
			code, _, _ := strings.Cut(line, "//")
			if s := han.FindString(code); s != "" && !strings.Contains(code, "runeSet(") {
				t.Errorf("%s: text belongs in a language file: %s", p, s)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for k := range tables["en"] {
		if !used[strings.TrimSuffix(k, ".one")] {
			t.Errorf("nothing uses %s", k)
		}
	}
}

func TestUse(t *testing.T) {
	defer Use(Default)
	if !Use("zh-TW") || T("view.title") != "預覽" {
		t.Error("Traditional Chinese not in use")
	}
	if Use("xx") || T("view.title") != "預覽" {
		t.Error("an unknown language must change nothing")
	}
	Use("en")
	if got := N("browse.summary", 1, 1, "5B"); got != "1 item, files total 5B" {
		t.Errorf("one = %q", got)
	}
}
