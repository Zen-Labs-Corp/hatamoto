package render

import (
	"strings"

	"golang.org/x/text/language"
)

// rtlScripts are the scripts in use that are written from right to left.
var rtlScripts = map[string]bool{"Arab": true, "Hebr": true, "Thaa": true, "Syrc": true, "Nkoo": true, "Adlm": true, "Rohg": true}

// textDir is the dir attribute for a language tag: "rtl" for a language
// written from right to left ("ar", "he-IL", "fa", "az-Arab"), "" otherwise.
func textDir(lang string) string {
	tag, err := language.Parse(strings.ReplaceAll(lang, "_", "-"))
	if err != nil {
		return ""
	}
	if script, _ := tag.Script(); rtlScripts[script.String()] {
		return "rtl"
	}
	return ""
}
