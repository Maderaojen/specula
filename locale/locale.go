// Package locale chooses the language of the text specula shows.
//
// A terminal program speaks one language at a time, so this is one setting
// for the whole process. Call Use before anything is drawn; text already
// produced (a preview.Result, a drawn screen) keeps its language. English is
// used until then.
package locale

import "github.com/Maderaojen/specula/internal/msg"

// Lang is a language, named by its BCP 47 tag.
type Lang string

const (
	English            Lang = "en"
	TraditionalChinese Lang = "zh-TW"
)

// Use switches the language. It reports false, and changes nothing, for a
// language specula has no text in.
func Use(l Lang) bool { return msg.Use(string(l)) }
