package render

import (
	"strings"
	"time"

	"hatamoto.dev/core/internal/seo"
)

// socialHead fills the Open Graph and X tags of h. The core tags keep the order
// they always had; the optional ones from the Social settings follow. The title
// follows the final <title> (site name and Titles & meta template included)
// unless a social title is set, and the site logo is the last image fallback.
func socialHead(h *headView, v *PageView, rawTitle string) {
	var so seo.Social
	if v.SEO != nil {
		so = v.SEO.Social
	}
	social := !so.IsZero()

	title := h.Title // the final <title>; rawTitle only feeds the social template
	if v.Page.OGTitle != "" {
		title = v.Page.OGTitle
	} else if social {
		if t := seo.SocialTitle(v.SEO, seoInput(v, rawTitle)); t != "" {
			title = t
		}
	}
	description := firstNonEmpty(v.Page.OGDescription, h.Description)

	// og:image and twitter:image must be absolute: a site path stored on the
	// entry (a media library upload) is resolved like the defaults below.
	image := absURL(v.BaseURL, v.Page.OGImage)
	if image == "" && social {
		in := seoInput(v, rawTitle)
		image = absURL(v.BaseURL, firstNonEmpty(seo.SocialImage(v.SEO, in), so.Image))
	}

	logoImage := false
	if image == "" {
		image = ShareLogo(v.BaseURL, v.Site.LogoURL)
		logoImage = image != ""
		h.logoImage = logoImage
	}

	image = encodeURIRef(image)

	article := social && so.Articles && isArticle(v)
	ogType := v.Page.OGType
	if ogType == "" {
		ogType = "website"
		if article {
			ogType = "article"
		}
	}

	h.OG = appendMeta(h.OG, "og:title", title)
	h.OG = appendMeta(h.OG, "og:description", description)
	h.OG = appendMeta(h.OG, "og:image", image)
	h.OG = appendMeta(h.OG, "og:type", ogType)
	h.OG = appendMeta(h.OG, "og:url", h.Canonical)

	card := "summary"
	if image != "" && !logoImage && so.Card != "summary" {
		card = "summary_large_image"
	}
	h.Twitter = appendMeta(h.Twitter, "twitter:card", card)
	h.Twitter = appendMeta(h.Twitter, "twitter:title", title)
	h.Twitter = appendMeta(h.Twitter, "twitter:description", description)
	h.Twitter = appendMeta(h.Twitter, "twitter:image", image)

	if !social {
		return
	}
	if so.SiteTags {
		h.OG = appendMeta(h.OG, "og:site_name", v.Site.Name)
		h.OG = appendMeta(h.OG, "og:locale", ogLocale(firstNonEmpty(v.Locale, v.Site.Language)))
	}
	if article {
		pub, mod := articleTimes(v)
		h.OG = appendMeta(h.OG, "article:published_time", formatTime(pub))
		h.OG = appendMeta(h.OG, "article:modified_time", formatTime(mod))
		h.OG = appendMeta(h.OG, "article:publisher", so.FBPage)
	}
	h.OG = appendMeta(h.OG, "fb:app_id", so.FBAppID)
	h.Twitter = appendMeta(h.Twitter, "twitter:site", so.TwitterSite)
}

// ogLocale turns a BCP 47 tag into the og:locale form: en-US becomes en_US.
func ogLocale(tag string) string {
	return strings.ReplaceAll(tag, "-", "_")
}

// isArticle reports whether v is the single view of a post. The post family
// mirrors entity.postFamilySlugs; render does not import entity.
func isArticle(v *PageView) bool {
	single := v.Kind == KindSingle || (v.Kind == "" && v.EntityID != "")
	if !single || v.EntityID == "" {
		return false
	}
	switch v.SchemaSlug {
	case "post", "blog", "article", "blog_post":
		return true
	}
	return false
}

// articleTimes returns the publish and update times of the entry, zero when
// unknown.
func articleTimes(v *PageView) (pub, mod time.Time) {
	pub, mod = v.PublishedAt, v.UpdatedAt
	if e := v.Entity; e != nil {
		if !e.PublishedAt.IsZero() {
			pub = e.PublishedAt
		}
		if !e.UpdatedAt.IsZero() {
			mod = e.UpdatedAt
		}
	}
	return pub, mod
}

func formatTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

// encodeURIRef percent-encodes the bytes of a URL reference that are not valid
// in one, like JavaScript's encodeURI: reserved characters and well-formed %XX
// escapes are kept, so an already encoded URL is not encoded twice.
func encodeURIRef(s string) string {
	const hex = "0123456789ABCDEF"
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9',
			strings.IndexByte("-_.!~*'();/?:@&=+$,#", c) >= 0:
			b.WriteByte(c)
		case c == '%' && i+2 < len(s) && isHex(s[i+1]) && isHex(s[i+2]):
			b.WriteByte(c)
		default:
			b.WriteByte('%')
			b.WriteByte(hex[c>>4])
			b.WriteByte(hex[c&15])
		}
	}
	return b.String()
}

// ShareLogo returns the site logo as an absolute share image, or "" when there
// is none, it is an SVG (share scrapers reject it), or it is not a site path or
// an http(s) address.
func ShareLogo(base, logo string) string {
	logo = strings.TrimSpace(logo)
	p := strings.ToLower(logo)
	if i := strings.IndexAny(p, "?#"); i >= 0 {
		p = p[:i]
	}
	switch {
	case logo == "", strings.HasSuffix(p, ".svg"):
		return ""
	case strings.HasPrefix(logo, "/") && !strings.HasPrefix(logo, "//"),
		strings.HasPrefix(p, "https://"), strings.HasPrefix(p, "http://"):
		return absURL(base, logo)
	}
	return ""
}
