package wpimport

import (
	"regexp"
	"strings"

	"hatamoto.dev/core/internal/seo"
)

// Plugin variable -> Hatamoto variable (without percent signs). Variables
// that are absent are not mapped and get dropped from the template.
var (
	yoastVars = map[string]string{
		"title": "title", "post_title": "title", "page_title": "title",
		"sitename": "sitename", "sitedesc": "tagline", "sep": "sep",
		"page": "page", "pagenumber": "page", "pagetotal": "pagetotal",
		"currentyear": "currentyear",
		"excerpt":     "excerpt", "excerpt_only": "excerpt",
		"name": "author", "author_name": "author",
		"date": "date", "modified": "date",
		"term_title": "term", "category_title": "term", "category": "term", "tag": "term",
		"searchphrase":  "searchphrase",
		"archive_title": "archive", "pt_plural": "archive",
	}
	rankMathVars = map[string]string{
		"title": "title", "seo_title": "title", "post_title": "title",
		"sitename": "sitename", "site_title": "sitename", "sitedesc": "tagline", "sep": "sep",
		"page": "page", "pagenumber": "page", "pagetotal": "pagetotal",
		"currentyear": "currentyear", "year": "currentyear",
		"excerpt": "excerpt", "excerpt_only": "excerpt",
		"name": "author", "author": "author",
		"date": "date", "modified": "date",
		"term": "term", "category": "term", "categories": "term", "tag": "term",
		"search_query": "searchphrase", "searchphrase": "searchphrase",
		"archive_title": "archive", "pt_plural": "archive",
	}
	tsfVars = map[string]string{
		"title": "title", "blogname": "sitename", "site_title": "sitename",
		"description": "tagline", "site_description": "tagline", "tagline": "tagline",
		"separator": "sep", "sep": "sep",
		"page": "page", "year": "currentyear",
		"excerpt": "excerpt",
		"author":  "author", "author_name": "author",
		"date": "date",
		"term": "term", "category": "term",
		"search_term": "searchphrase", "query": "searchphrase",
		"archive_title": "archive",
	}
	// SEOPress writes %%x%% like Yoast, with its own names.
	seopressVars = map[string]string{
		"post_title": "title", "sitetitle": "sitename", "tagline": "tagline", "sep": "sep",
		"post_excerpt": "excerpt", "post_content": "excerpt",
		"_category_title": "term", "tag_title": "term", "term_title": "term",
		"post_author": "author", "author_first_name": "author",
		"archive_date": "date", "post_date": "date", "post_modified_date": "date",
		"currentyear": "currentyear", "search_keywords": "searchphrase",
		"current_pagination": "page", "page": "page",
		"cpt_plural": "archive", "archive_title": "archive",
	}
	// All in One SEO writes #tag (smart tags). Only its own tag names are
	// tags: any other #word stays text, as on the old site.
	aioseoVars = map[string]string{
		"post_title": "title", "site_title": "sitename", "blog_title": "sitename", "separator_sa": "sep",
		"tagline": "tagline", "post_excerpt": "excerpt", "post_excerpt_only": "excerpt", "post_content": "excerpt",
		"taxonomy_title": "term", "category": "term", "categories": "term",
		"author_name": "author", "author_first_name": "author",
		"archive_date": "date", "post_date": "date", "post_modified_date": "date",
		"current_year": "currentyear", "search_term": "searchphrase",
		"page_number": "page", "archive_title": "archive",
	}
	// aioseoTags is every smart tag All in One SEO 5 replaces; tags outside
	// aioseoVars are dropped and listed.
	aioseoTags = map[string]bool{
		"alt_tag": true, "archive_date": true, "archive_title": true, "attachment_caption": true, "attachment_description": true,
		"author_bio": true, "author_first_name": true, "author_last_name": true, "author_link": true, "author_link_alt": true,
		"author_name": true, "author_url": true, "blog_link": true, "blog_title": true, "categories": true, "category": true,
		"category_link": true, "category_link_alt": true, "current_date": true, "current_day": true, "current_month": true,
		"current_year": true, "custom_field": true, "description": true, "featured_image": true, "featured_image_url": true,
		"page_number": true, "parent_title": true, "permalink": true, "post_content": true, "post_date": true,
		"post_date_w3c": true, "post_day": true, "post_excerpt": true, "post_excerpt_only": true, "post_link": true,
		"post_link_alt": true, "post_modified_date": true, "post_modified_date_w3c": true, "post_month": true, "post_title": true,
		"post_year": true, "search_term": true, "separator_sa": true, "site_description": true, "site_link": true,
		"site_link_alt": true, "site_title": true, "tagline": true, "tax_name": true, "tax_parent_name": true,
		"taxonomy_description": true, "taxonomy_title": true,
	}
)

// lossyVars map to a Hatamoto variable that renders something different.
var lossyVars = map[string]map[string]bool{
	"yoast": {"modified": true, "page": true, "category": true, "tag": true, "pt_plural": true, "pagenumber": true},
	"rankmath": {"modified": true, "category": true, "categories": true, "tag": true,
		"pt_plural": true, "page": true},
	"tsf": {"description": true, "category": true},
	"seopress": {"post_content": true, "post_modified_date": true, "current_pagination": true, "page": true,
		"cpt_plural": true, "author_first_name": true},
	"aioseo": {"post_content": true, "post_modified_date": true, "page_number": true, "category": true,
		"categories": true, "author_first_name": true},
}

var (
	yoastTokenRE    = regexp.MustCompile(`%%([A-Za-z0-9_]+)%%`)
	rankMathTokenRE = regexp.MustCompile(`%([A-Za-z_]+)(\([^)]*\))?%`)
	tsfTokenRE      = regexp.MustCompile(`\{\{\s*([A-Za-z0-9_]+)\s*\}\}`)
	// aioseoTokenRE matches a #word, with the "-name" of #custom_field-name
	// and #tax_name-name; for other tags the dash part is plain text.
	aioseoTokenRE = regexp.MustCompile(`#([A-Za-z0-9_]+)(-[A-Za-z0-9_-]+)?`)
)

// TranslateTemplate converts a plugin title/description template to Hatamoto's.
// plugin is "yoast" or "seopress" (%%x%%), "rankmath" (%x% and %x(arg)%),
// "tsf" ({{x}}) or "aioseo" (#x).
// notMapped lists the tokens that were dropped; lossy lists the tokens that
// were mapped to a variable that renders slightly differently. Both hold the
// tokens as written, once each. An empty out means nothing is left.
func TranslateTemplate(plugin, tpl string) (out string, notMapped []string, lossy []string) {
	var re *regexp.Regexp
	var table map[string]string
	switch plugin {
	case "yoast":
		re, table = yoastTokenRE, yoastVars
	case "rankmath":
		re, table = rankMathTokenRE, rankMathVars
	case "tsf":
		re, table = tsfTokenRE, tsfVars
	case "seopress":
		re, table = yoastTokenRE, seopressVars
	case "aioseo":
		tpl = markAIOSEOTags(tpl)
		re, table = aioseoMarkRE, aioseoVars
	default:
		return "", nil, nil
	}
	seenNM, seenLossy := map[string]bool{}, map[string]bool{}
	out = re.ReplaceAllStringFunc(tpl, func(tok string) string {
		m := re.FindStringSubmatch(tok)
		name := strings.ToLower(m[1])
		if plugin == "aioseo" {
			tok = "#" + strings.Trim(tok, "\x00") // as the owner wrote it
		}
		target, ok := table[name]
		// Rank Math arguments (%customfield(x)%) have no equivalent.
		if ok && len(m) > 2 && m[2] != "" {
			ok = false
		}
		// Defence in depth: never emit a variable Hatamoto would reject.
		if ok && len((seo.Settings{}).UnknownVars("%"+target+"%")) > 0 {
			ok = false
		}
		if !ok {
			if !seenNM[tok] {
				seenNM[tok] = true
				notMapped = append(notMapped, tok)
			}
			return ""
		}
		if lossyVars[plugin][name] && !seenLossy[tok] {
			seenLossy[tok] = true
			lossy = append(lossy, tok)
		}
		return "%" + target + "%"
	})
	out = strings.Join(strings.Fields(out), " ")
	return out, notMapped, lossy
}

// aioseoMarkRE matches the tags markAIOSEOTags marked.
var aioseoMarkRE = regexp.MustCompile("\x00([a-z0-9_]+)(-[A-Za-z0-9_-]+)?\x00")

// markAIOSEOTags rewrites the All in One SEO smart tags of tpl as NUL-quoted
// names so the common translation can treat them as tokens. A #word that is
// not one of its tags (a hashtag, "#1", an HTML character reference) is left
// as text, as the plugin leaves it. The match is case-insensitive like the
// plugin's.
func markAIOSEOTags(tpl string) string {
	tpl = strings.ReplaceAll(tpl, "\x00", "")
	return aioseoTokenRE.ReplaceAllStringFunc(tpl, func(tok string) string {
		m := aioseoTokenRE.FindStringSubmatch(tok)
		name, rest := strings.ToLower(m[1]), m[2]
		if !aioseoTags[name] {
			return tok
		}
		if name == "custom_field" || name == "tax_name" {
			if rest == "" {
				return tok
			}
			return "\x00" + name + rest + "\x00"
		}
		return "\x00" + name + "\x00" + rest
	})
}
