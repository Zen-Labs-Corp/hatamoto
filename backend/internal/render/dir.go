package render

import (
	"sync/atomic"

	"hatamoto.dev/core/internal/i18n"
)

// dirMemo is the last non-English language seen and its direction, so a
// site's pages resolve the direction without parsing the tag each render.
type dirMemo struct{ lang, dir string }

var lastDir atomic.Pointer[dirMemo]

// siteDir is i18n.Dir(lang) ("rtl" or "ltr"). English and an unset language
// take a fast path with no allocation; other languages are memoised.
func siteDir(lang string) string {
	if lang == "" || lang == "en" {
		return "ltr"
	}
	if m := lastDir.Load(); m != nil && m.lang == lang {
		return m.dir
	}
	d := i18n.Dir(lang)
	lastDir.Store(&dirMemo{lang: lang, dir: d})
	return d
}
