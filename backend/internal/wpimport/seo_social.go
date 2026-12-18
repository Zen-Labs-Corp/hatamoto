package wpimport

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// socialTitle is the social (Open Graph) title to keep for an item, or "".
// Plugins print a default when the owner set none: the SEO title (Yoast, Rank
// Math, SEOPress, All in One SEO) or the item's own title (The SEO Framework),
// so a title equal to either of those, or the SEO title cut before its site
// name, is not kept. Storing a copy would freeze it when the owner later edits
// the SEO title.
func socialTitle(s SEO, itemTitle string) string {
	t := strings.TrimSpace(s.OGTitle)
	seo := strings.TrimSpace(s.Title)
	own := strings.TrimSpace(itemTitle)
	switch {
	case t == "", t == seo, t == own:
		return ""
	case cutBeforeSeparator(seo, t):
		return "" // "About Us" of "About Us • Site name"
	}
	return t
}

// cutBeforeSeparator tells whether title is prefix followed by a space and a
// separator that is not a letter or digit ("About Us • Site", "About Us | Site").
func cutBeforeSeparator(title, prefix string) bool {
	rest, ok := strings.CutPrefix(title, prefix+" ")
	if !ok || rest == "" {
		return false
	}
	r, _ := utf8.DecodeRuneInString(rest)
	return !unicode.IsLetter(r) && !unicode.IsDigit(r)
}
