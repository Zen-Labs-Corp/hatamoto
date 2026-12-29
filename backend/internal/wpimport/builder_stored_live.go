package wpimport

import (
	"html"
	"regexp"
	"strings"
	"sync"

	"hatamoto.dev/core/internal/jsonx"
)

// WordPress draws many blocks anew on every visit (latest posts, a search box,
// most plugin blocks). An export file holds only their settings, in a comment
// with no HTML: <!-- wp:latest-posts {"postsToShow":3} /-->. liveBlocks rebuilds
// social links and footnotes, whose content is in the export, and names the
// rest, so the report says what a page lost instead of leaving a bare heading.

var (
	// A block comment escapes < and > in its attributes, so they never hold one.
	liveBlockRe = sync.OnceValue(func() *regexp.Regexp {
		return regexp.MustCompile(`<!--\s+wp:([a-z][a-z0-9-]*(?:/[a-z][a-z0-9-]*)?)\s+(?:(\{[^<>]*\})\s+)?/-->`)
	})
	queryBlockRe = sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(`<!--\s+wp:query\s[^<>]*[^/<>]-->`) })
	// shortcodeBlockRe is a Shortcode block; what it holds is never prose.
	shortcodeBlockRe = sync.OnceValue(func() *regexp.Regexp {
		return regexp.MustCompile(`(?s)<!--\s+wp:shortcode\s+-->(.*?)<!--\s+/wp:shortcode\s+-->`)
	})
	// nggPlaceholderRe is what NextGEN Gallery leaves in a REST answer where its
	// gallery goes on the public page.
	nggPlaceholderRe = sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(`\bngg_shortcode_\d+_placeholder\b`) })
)

// footnotesKey is the post meta in which the block editor keeps footnotes.
const footnotesKey = "footnotes"

// liveBlockNames are the report names of the core blocks; a plugin's block is
// named by its block name.
var liveBlockNames = map[string]string{
	"latest-posts": "latest posts", "latest-comments": "latest comments", "search": "search box", "categories": "category list",
	"archives": "archive list", "tag-cloud": "tag cloud", "page-list": "page list", "calendar": "calendar", "rss": "RSS feed",
	"loginout": "login link", "navigation": "navigation menu", "footnotes": "footnotes",
}

// liveBlockHandled reports a block that loses nothing a visitor reads here, or
// that another pass names: theme parts and the fields of a query loop, patterns,
// decoration, and the blocks of Kadence, Spectra and the form plugins.
func liveBlockHandled(name string) bool {
	switch name {
	case "block", "pattern", "template-part", "spacer", "separator", "more", "nextpage", "read-more", "avatar", "home-link", "icon", "legacy-widget", "widget-group":
		return true
	}
	for _, p := range []string{"kadence/", "uagb/", "gravityforms/", "wpforms/", "ninja-forms/", "formidable/", "fluentfom/", "everest-forms/",
		"contact-form-7/", "yoast", "rank-math/", "post-", "query-", "site-", "comment", "term-"} {
		if strings.HasPrefix(name, p) {
			return true
		}
	}
	return false
}

func liveBlocks(s string, o *convertOpts, rebuilt, lost *[]string) string {
	if !strings.Contains(s, "wp:") {
		return s
	}
	for range queryBlockRe().FindAllString(s, -1) {
		*lost = append(*lost, "post list")
	}
	return liveBlockRe().ReplaceAllStringFunc(s, func(m string) string {
		p := liveBlockRe().FindStringSubmatch(m)
		name, attrs := p[1], p[2]
		switch {
		case name == "social-link":
			h := socialLinkHTML(attrs)
			if h != "" {
				*rebuilt = append(*rebuilt, "social link")
			}
			return h
		case name == "footnotes":
			if o.footnotes != "" {
				return o.footnotes
			}
		case liveBlockHandled(name):
			return m
		}
		label := liveBlockNames[name]
		if label == "" {
			label = name + " block"
		}
		*lost = append(*lost, label)
		return m
	})
}

// socialLinkHTML is one entry of the Social Icons list, "" without an address,
// which WordPress does not show either.
func socialLinkHTML(attrs string) string {
	var a struct {
		URL     string `json:"url"`
		Service string `json:"service"`
		Label   string `json:"label"`
	}
	if jsonx.Unmarshal([]byte(attrs), &a, remoteOpts) != nil || strings.TrimSpace(a.URL) == "" {
		return ""
	}
	label := firstNonEmpty(strings.TrimSpace(a.Label), socialNames[a.Service], a.Service, a.URL)
	url := a.URL
	if a.Service == "mail" && strings.Contains(url, "@") && !strings.Contains(url, ":") {
		url = "mailto:" + url
	}
	return `<li class="wp-social-link"><a href="` + html.EscapeString(url) + `">` + html.EscapeString(label) + `</a></li>`
}

var socialNames = map[string]string{
	"facebook": "Facebook", "instagram": "Instagram", "x": "X", "twitter": "Twitter", "linkedin": "LinkedIn", "youtube": "YouTube",
	"tiktok": "TikTok", "pinterest": "Pinterest", "whatsapp": "WhatsApp", "github": "GitHub", "threads": "Threads", "bluesky": "Bluesky",
	"mastodon": "Mastodon", "telegram": "Telegram", "vimeo": "Vimeo", "spotify": "Spotify", "mail": "Email", "feed": "RSS", "chain": "Link",
}

// WithFootnotes gives Convert the item's footnotes meta, the texts of the block
// editor's footnotes: [{"id":"...","content":"..."}].
func WithFootnotes(meta string) ConvertOption {
	return func(o *convertOpts) {
		var notes []struct {
			ID      string `json:"id"`
			Content string `json:"content"`
		}
		if meta == "" || jsonx.Unmarshal([]byte(meta), &notes, remoteOpts) != nil || len(notes) == 0 {
			return
		}
		var b strings.Builder
		b.WriteString(`<ol class="wp-block-footnotes">`)
		for _, n := range notes {
			id := html.EscapeString(n.ID)
			b.WriteString(`<li id="` + id + `">` + n.Content + ` <a href="#` + id + `-link">&#8617;</a></li>`)
		}
		b.WriteString(`</ol>`)
		o.footnotes = b.String()
	}
}

// shortcodeBlocks notes the names of the shortcodes in Shortcode blocks.
func shortcodeBlocks(s string, o *convertOpts) {
	if !strings.Contains(s, "wp:shortcode") {
		return
	}
	for _, b := range shortcodeBlockRe().FindAllStringSubmatch(s, -1) {
		for _, m := range shortcodeRe().FindAllStringSubmatch(b[1], -1) {
			if o.bare == nil {
				o.bare = map[string]bool{}
			}
			o.bare[m[2]] = true
		}
	}
}
