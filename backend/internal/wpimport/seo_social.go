package wpimport

import (
	"fmt"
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

// ownSocialDescription is the social (Open Graph) description printed on a
// page when the owner set it, "" otherwise. Every SEO plugin prints the meta
// description there by default, and the page's excerpt when the page has no
// meta description (Yoast). So only a social description that differs from a
// meta description the page has is the owner's; without a meta description
// it cannot be told from the excerpt and is not kept.
func ownSocialDescription(og, meta string) string {
	og, meta = strings.TrimSpace(og), strings.TrimSpace(meta)
	if meta == "" || og == meta {
		return ""
	}
	return og
}

// apartFrom is x when the owner set it apart from the social value og, "" when
// it is empty or the same.
func apartFrom(x, og string) string {
	x = strings.TrimSpace(x)
	if x == "" || x == strings.TrimSpace(og) {
		return ""
	}
	return x
}

// maxXCardItems is how many items the X (Twitter) note names.
const maxXCardItems = 10

// xCardNote is the "Not mapped" line for the items whose X (Twitter) image,
// title or description the owner set apart from the social ones: Hatamoto has
// one set for every network, so X shows the item's share image and text. ""
// when no item had any.
func xCardNote(items []Item) string {
	var names []string
	var image, title, desc bool
	for _, it := range items {
		s := it.SEO
		if it.Status == wpTrash || it.Status == "auto-draft" || s.XImage+s.XTitle+s.XDescription == "" {
			continue
		}
		names = append(names, firstNonEmpty(it.Title, it.Slug, "#"+it.ID))
		image, title, desc = image || s.XImage != "", title || s.XTitle != "", desc || s.XDescription != ""
	}
	if len(names) == 0 {
		return ""
	}
	var parts []string
	for _, p := range []struct {
		on   bool
		name string
	}{{image, "image"}, {title, "title"}, {desc, "description"}} {
		if p.on {
			parts = append(parts, p.name)
		}
	}
	what := strings.Join(parts, " and ")
	if len(parts) == 3 {
		what = "image, title and description"
	}
	return fmt.Sprintf("X (Twitter) %s set apart on %s (%s): not carried, as X shows the share image and text of each page here (its SEO panel)",
		what, plural(len(names), "page", "pages"), listCapped(names, maxXCardItems))
}
