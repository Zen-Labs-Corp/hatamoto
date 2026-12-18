package wpimport

import (
	"net/url"
	"strings"
	"time"
)

// InferPermalink derives the WordPress permalink structure
// ("/%year%/%monthnum%/%postname%/") from the link of one post, its slug, date
// and id. It returns "" when the link does not end in the slug (plain
// "?p=123" permalinks, or a post whose slug was changed after the link).
func InferPermalink(link, slug, id string, date time.Time) string {
	return inferPermalink(link, slug, id, date, nil, "")
}

// inferPermalink is InferPermalink that also reads a run of segments equal to
// one of cats (the post's category paths, root first) as %category%, and a
// segment equal to the post's author as %author%.
func inferPermalink(link, slug, id string, date time.Time, cats [][]string, author string) string {
	u, err := url.Parse(link)
	if err != nil || slug == "" {
		return ""
	}
	segs := splitPath(u.Path)
	if len(segs) == 0 || segs[len(segs)-1] != slug {
		return ""
	}
	var out []string
	prev := ""
	for i := 0; i < len(segs); i++ {
		s := segs[i]
		tok := s // anything else (a fixed prefix like "blog") stays literal
		switch {
		case i == len(segs)-1:
			tok = "%postname%"
		case s == date.Format("2006") && len(s) == 4:
			tok = "%year%"
		case s == date.Format("01") && prev == "%year%":
			tok = "%monthnum%"
		case s == date.Format("02") && prev == "%monthnum%":
			tok = "%day%"
		case s == id && id != "":
			tok = "%post_id%"
		case author != "" && authorSegment(s, author):
			tok = "%author%"
		default:
			if k := categoryRun(segs[i:len(segs)-1], cats); k > 0 {
				tok = "%category%"
				i += k - 1
			}
		}
		out = append(out, tok)
		prev = tok
	}
	res := "/" + strings.Join(out, "/")
	if strings.HasSuffix(u.Path, "/") {
		res += "/"
	}
	return res
}

// categoryRun returns how many leading segments of segs spell one of the
// category paths (the longest wins), 0 for none.
func categoryRun(segs []string, cats [][]string) int {
	best := 0
	for _, c := range cats {
		if len(c) <= best || len(c) > len(segs) {
			continue
		}
		match := true
		for j := range c {
			if strings.ToLower(segs[j]) != c[j] {
				match = false
				break
			}
		}
		if match {
			best = len(c)
		}
	}
	return best
}

// authorSegment reports whether a permalink segment is the author's: their
// slug (REST) or their login as WordPress turns it into a slug (WXR).
func authorSegment(seg, author string) bool {
	seg, author = strings.ToLower(seg), strings.ToLower(author)
	if seg == author {
		return true
	}
	return seg == strings.Trim(cptSlugRe.ReplaceAllString(author, "-"), "-")
}

// homePathOf is the path of a site address without its trailing slash: "/wp"
// for https://example.com/wp/, "" for the root.
func homePathOf(siteURL string) string {
	p := strings.TrimRight(pathOf(siteURL), "/")
	if p == "" || !strings.HasPrefix(p, "/") {
		return ""
	}
	return p
}

// underHome strips the site address path from a path or permalink structure:
// "/wp/%postname%/" is "/%postname%/" for a WordPress that lives in /wp, and
// "/wp" itself is "/". A path outside home is returned as it is.
func underHome(p, home string) string {
	if home == "" {
		return p
	}
	if p == home || p == home+"/" {
		return "/"
	}
	if rest, ok := strings.CutPrefix(p, home+"/"); ok {
		return "/" + rest
	}
	return p
}

func splitPath(p string) []string {
	var out []string
	for _, s := range strings.Split(p, "/") {
		if s != "" {
			out = append(out, s)
		}
	}
	return out
}

// PermalinkTrailingSlash reports whether a WordPress permalink structure ends in "/".
func PermalinkTrailingSlash(structure string) bool {
	return len(structure) > 1 && strings.HasSuffix(structure, "/")
}

const (
	trailingSlashOnLine       = "Trailing slash turned on: your WordPress permalinks end in /, so URLs keep it."
	trailingSlashExistingLine = "Your WordPress permalinks end in /, but this site's trailing slash setting was not changed: turn it on in Settings > General > URLs to keep them."
)

// trailingSlashDecision says whether the import turns the trailing slash
// setting on, and which line reports the outcome ("" for none).
func trailingSlashDecision(mode SiteMode, noPermalinks bool, structure string) (turnOn bool, line string) {
	if noPermalinks || !PermalinkTrailingSlash(structure) {
		return false, ""
	}
	if mode == ModeExisting {
		return false, trailingSlashExistingLine
	}
	return true, trailingSlashOnLine
}

// PatternFromPermalink converts a WordPress structure to a Hatamoto URL
// pattern ("/{year}/{month}/{slug}"). ok is false when the structure uses
// something a pattern cannot express (post ids, categories, authors); the
// importer then keeps the schema's pattern and redirects every old URL.
func PatternFromPermalink(structure string) (pattern string, ok bool) {
	if structure == "" {
		return "", false
	}
	tokens := map[string]string{
		"%year%": "{year}", "%monthnum%": "{month}", "%day%": "{day}", "%postname%": "{slug}",
	}
	var out []string
	hasSlug := false
	for _, seg := range splitPath(structure) {
		if t, known := tokens[seg]; known {
			if t == "{slug}" {
				hasSlug = true
			}
			out = append(out, t)
			continue
		}
		if strings.Contains(seg, "%") {
			return "", false
		}
		out = append(out, seg)
	}
	if !hasSlug {
		return "", false
	}
	return "/" + strings.Join(out, "/"), true
}

// pathOf returns the URL path of a link ("" for an unparsable one), without
// query string and fragment.
func pathOf(link string) string {
	u, err := url.Parse(link)
	if err != nil {
		return ""
	}
	return u.Path
}

// normPath is the comparison form of a path: leading slash, no trailing one
// (except the root).
func normPath(p string) string {
	if p == "" {
		return "/"
	}
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	if len(p) > 1 {
		p = strings.TrimRight(p, "/")
		if p == "" {
			p = "/"
		}
	}
	return p
}
