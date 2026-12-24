// Package msg holds the text people read, one file per language. Package
// locale is its public face.
package msg

import (
	"embed"
	"encoding/json"
	"fmt"
	"sync/atomic"
)

//go:embed *.json
var files embed.FS

// Default is the language until another is chosen.
const Default = "en"

// Langs are the languages there is a file for.
var Langs = []string{"en", "zh-TW"}

var (
	tables  = map[string]map[string]string{}
	current atomic.Pointer[map[string]string]
)

func init() {
	for _, l := range Langs {
		b, err := files.ReadFile(l + ".json")
		if err != nil {
			panic(err)
		}
		t := map[string]string{}
		if err := json.Unmarshal(b, &t); err != nil {
			panic(l + ".json: " + err.Error())
		}
		tables[l] = t
	}
	Use(Default)
}

// Use switches the language and reports whether there is one by that name.
func Use(lang string) bool {
	t, ok := tables[lang]
	if ok {
		current.Store(&t)
	}
	return ok
}

// T is the text for key. With args it is a format string; without, it is
// used as it stands.
func T(key string, args ...any) string {
	s := format(key)
	if len(args) == 0 {
		return s
	}
	return fmt.Sprintf(s, args...)
}

// N is T for a counted thing: "key.one" when n is 1. n picks the text; it
// is not itself an argument.
func N(key string, n int, args ...any) string {
	if n == 1 {
		key += ".one"
	}
	return T(key, args...)
}

// Errorf is an error whose text is key's. The text may wrap one with %w.
func Errorf(key string, args ...any) error { return fmt.Errorf(format(key), args...) }

func format(key string) string {
	if s, ok := (*current.Load())[key]; ok {
		return s
	}
	return key
}
