package wpimport

import (
	"regexp"
	"strings"
)

// aioseoFileNote is the scan's line for an export file of an All in One SEO
// site: the plugin writes only titles and descriptions to post meta, the rest
// is in a table of its own that WordPress does not export.
const aioseoFileNote = "All in One SEO keeps canonical addresses and noindex outside the export file, so they are not in this import: " +
	"a page hidden from search engines in WordPress will be open to them here. Import over the site's address instead, or set noindex on those pages after the import."

// aioseoTokenRe matches one #tag of All in One SEO; the group keeps a character
// reference (&#x2013;) from matching.
var aioseoTokenRe = regexp.MustCompile(`(^|[^&])#([a-z_]+)`)

// aioseoTokens maps the plugin's #tags to the variables expandTemplate knows.
// A tag with an empty value has no counterpart and is removed; a word that is
// not listed is a hashtag of the owner's and stays.
var aioseoTokens = map[string]string{
	"post_title": "%title%", "separator_sa": "%sep%", "site_title": "%sitename%", "tagline": "%tagline%",
	"post_excerpt": "%excerpt%", "post_excerpt_only": "%excerpt%",
	"categories": "", "taxonomy_title": "", "post_date": "", "post_day": "", "post_month": "", "post_year": "",
	"current_date": "", "current_day": "", "current_month": "", "current_year": "",
	"author_name": "", "author_first_name": "", "author_last_name": "", "permalink": "", "post_content": "", "parent_title": "",
}

func aioseoTemplate(s string) string {
	return aioseoTokenRe.ReplaceAllStringFunc(s, func(m string) string {
		lead, name, _ := strings.Cut(m, "#")
		if v, ok := aioseoTokens[name]; ok {
			return lead + v
		}
		return m
	})
}

// slimSEOTokenRe matches one {{ variable }} of Slim SEO.
var slimSEOTokenRe = regexp.MustCompile(`\{\{\s*([a-z_.]+)\s*\}\}`)

func slimSEOTemplate(s string) string {
	vals := map[string]string{"post.title": "%title%", "sep": "%sep%", "site.title": "%sitename%", "site.description": "%tagline%", "post.excerpt": "%excerpt%"}
	return slimSEOTokenRe.ReplaceAllStringFunc(s, func(m string) string {
		return vals[slimSEOTokenRe.FindStringSubmatch(m)[1]]
	})
}

// slimSEOFromMeta reads Slim SEO's post meta, one serialized array. The zero
// SEO means it holds nothing the import uses, or cannot be read.
func slimSEOFromMeta(raw string) SEO {
	v, err := phpUnserialize(raw)
	arr, ok := v.(*phpArray)
	if err != nil || !ok {
		return SEO{}
	}
	noindex := false
	switch n := arr.Vals["noindex"].(type) {
	case int64:
		noindex = n != 0
	default:
		noindex = isTrue(n)
	}
	s := SEO{Source: "slimseo", Title: strOf(arr.Vals["title"]), Description: strOf(arr.Vals["description"]),
		Canonical: strOf(arr.Vals["canonical"]), OGImage: strOf(arr.Vals["facebook_image"]), NoIndex: noindex}
	if s == (SEO{Source: "slimseo"}) {
		return SEO{}
	}
	return s
}
