package wpimport

import (
	"html"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"hatamoto.dev/core/internal/jsonx"
)

// Spectra (Ultimate Addons for Gutenberg) draws some of its blocks in PHP, so
// the block editor saves them as a comment that holds only their settings:
// <!-- wp:uagb/faq-child {"question":"..","answer":".."} /-->. Over REST the
// import reads the drawn page. From an export file the comment was all there
// was, and the conversion removed it: an FAQ lost every question and answer,
// and an image gallery its pictures, with no word in the report.
// spectraBlocks rebuilds the ones whose settings hold their content (FAQ
// items, image galleries, buttons) and names the others, which list posts or
// categories of the old site, draw a map or animation, or style a form.

var spectraBlockRe = sync.OnceValue(func() *regexp.Regexp {
	return regexp.MustCompile(`(?s)<!--\s+(/)?wp:uagb/([a-z][a-z0-9-]*)\s+(?:(\{.*?\})\s+)?(/)?-->`)
})

// spectraKept are Spectra blocks that, saved without HTML, lose nothing a
// visitor reads.
var spectraKept = map[string]bool{"icon": true, "separator": true}

// spectraNames are the report names of the Spectra blocks that cannot be
// rebuilt; others are named by their block name.
var spectraNames = map[string]string{
	"google-map": "Google map", "post-grid": "post grid", "post-carousel": "post carousel", "post-masonry": "post masonry",
	"post-timeline": "post timeline", "taxonomy-list": "category list", "table-of-content": "table of contents",
	"lottie": "Lottie animation", "cf7-styler": "Contact Form 7 form", "gf-styler": "Gravity Forms form",
}

// spectraBlocks rebuilds the Spectra blocks of a raw body saved without HTML
// from their settings, after the comment (which the conversion removes).
func spectraBlocks(s string, rebuilt, lost *[]string) string {
	return spectraBlockRe().ReplaceAllStringFunc(s, func(m string) string {
		p := spectraBlockRe().FindStringSubmatch(m)
		closer, name, attrs, void := p[1] != "", p[2], p[3], p[4] != ""
		if closer || !void {
			return m
		}
		var a map[string]any
		_ = jsonx.Unmarshal([]byte(attrs), &a, remoteOpts)
		h := ""
		switch name {
		case "faq-child":
			h = spectraFAQItem(a)
		case "image-gallery":
			h = spectraGallery(a)
		case "buttons-child":
			h = buttonHTML(attrStr(a, "label"), attrStr(a, "link"), attrStr(a, "target") == "_blank" || a["opensInNewTab"] == true, "")
		default:
			if !spectraKept[name] {
				label := "Spectra " + firstNonEmpty(spectraNames[name], name)
				if addr := attrStr(a, "address"); name == "google-map" && addr != "" {
					label += " of " + truncateRunes(addr, 80)
				}
				*lost = append(*lost, label)
			}
			return m
		}
		label := "Spectra " + map[string]string{"faq-child": "FAQ item", "image-gallery": "image gallery", "buttons-child": "button"}[name]
		if h == "" {
			*lost = append(*lost, label)
			return m
		}
		*rebuilt = append(*rebuilt, label)
		return m + h
	})
}

// attrStr is a string setting of a block, trimmed; "" when it is not a string.
func attrStr(a map[string]any, k string) string {
	s, _ := a[k].(string)
	return strings.TrimSpace(s)
}

// spectraFAQItem is one question and its answer, in the markup Spectra draws
// (its icons left out). Both may hold inline HTML; the sanitiser keeps what a
// page may show.
func spectraFAQItem(a map[string]any) string {
	q, ans := attrStr(a, "question"), attrStr(a, "answer")
	if strings.TrimSpace(stripTags(q)) == "" && strings.TrimSpace(stripTags(ans)) == "" {
		return ""
	}
	if ans != "" && !blockStart().MatchString(ans) {
		ans = "<p>" + ans + "</p>"
	}
	return `<div class="wp-block-uagb-faq-child uagb-faq-child__outer-wrap uagb-faq-item"><div class="uagb-faq-questions-button uagb-faq-questions">` +
		`<span class="uagb-question">` + q + `</span></div><div class="uagb-faq-content">` + ans + "</div></div>"
}

// spectraGallery is a Spectra image gallery as a block gallery: its pictures
// in order with their alt text and captions, linked to the file when the
// gallery opened pictures in a lightbox.
func spectraGallery(a map[string]any) string {
	pics, _ := a["mediaGallery"].([]any)
	cols := 3
	if n, ok := a["columnsDesk"].(float64); ok && n >= 1 && n <= 9 {
		cols = int(n)
	}
	link := attrStr(a, "imageClickEvent") == "lightbox" || attrStr(a, "imageClickEvent") == "image"
	var b strings.Builder
	for _, raw := range pics {
		pic, _ := raw.(map[string]any)
		src := attrStr(pic, "url")
		if src == "" {
			continue
		}
		href := ""
		if link {
			href = src
		}
		b.WriteString(imageHTML(src, attrStr(pic, "alt"), href, false, html.UnescapeString(stripTags(attrStr(pic, "caption"))), "", ""))
	}
	if b.Len() == 0 {
		return ""
	}
	return `<figure class="wp-block-gallery has-nested-images columns-` + strconv.Itoa(cols) + ` is-cropped">` + b.String() + "</figure>"
}
