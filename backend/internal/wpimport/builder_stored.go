package wpimport

import (
	"fmt"
	"html"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"unicode"

	"hatamoto.dev/core/internal/jsonx"
)

// Some builders keep parts of a page only as settings, which the body of an
// export file carries but no HTML shows:
//   - Kadence Blocks renders its buttons (and a few other blocks) in PHP, so
//     the block editor saves them as a comment with attributes and no HTML
//     (save: () => null): <!-- wp:kadence/singlebtn {"text":..,"link":..} /-->.
//   - SiteOrigin Page Builder copies its layout into the body as a fallback,
//     with every widget that is not plain text as a shortcode holding the
//     widget's settings as JSON: [siteorigin_widget class="..."]<input
//     type="hidden" value="{...}" />[/siteorigin_widget].
//   - Spectra draws its FAQ items, image galleries and post lists in PHP too
//     (builder_stored_spectra.go).
//
// Over REST the import reads the rendered page, where these are HTML already.
// From an export file, storedWidgets rebuilds the ones whose settings say
// enough (buttons, images, headings, calls to action, videos, custom HTML)
// and names the others, so the report can say exactly what is missing.

var (
	kadenceBlockRe = sync.OnceValue(func() *regexp.Regexp {
		return regexp.MustCompile(`(?s)<!--\s+(/)?wp:kadence/([a-z][a-z0-9-]*)\s+(?:(\{.*?\})\s+)?(/)?-->`)
	})
	// soWidgetRe is a widget shortcode, with the data-index of the panel it
	// sits in when it follows the panel's opening tag.
	soWidgetRe = sync.OnceValue(func() *regexp.Regexp {
		return regexp.MustCompile(`(?s)(data-index="(\d+)"\s*>\s*)?\[siteorigin_widget\s+class="([^"\]]*)"\]\s*<input\s+type="hidden"\s+value="([^"]*)"\s*/?>\s*\[/siteorigin_widget\]`)
	})
	soPostLinkRe = sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(`^post:\s*(\d+)$`) })
)

// siteOriginPanelsKey is the post meta that holds a SiteOrigin layout.
const siteOriginPanelsKey = "panels_data"

// kadenceKept are Kadence blocks that, saved without HTML, lose nothing a
// visitor reads: layout wrappers and decoration.
var kadenceKept = map[string]bool{
	"rowlayout": true, "column": true, "advancedbtn": true, "iconlist": true, "listitem": true,
	"spacer": true, "icon": true, "single-icon": true,
}

// kadenceNames are the report names of Kadence blocks that are lost when
// saved without HTML; others are named by their block name.
var kadenceNames = map[string]string{
	"countdown": "countdown", "countup": "counter", "posts": "post list", "googlemaps": "Google map",
	"tableofcontents": "table of contents", "videopopup": "video popup", "lottie": "Lottie animation",
	"form": "form", "advanced-form": "form", "progress-bar": "progress bar",
}

// storedWidgets rebuilds Kadence buttons, Spectra blocks and SiteOrigin widgets of a raw body
// from their settings. rebuilt and lost name what was rebuilt and what was
// not ("Kadence button", "SiteOrigin google map widget"), one entry each time.
func storedWidgets(s string, o *convertOpts) (out string, rebuilt, lost []string) {
	if strings.Contains(s, "wp:kadence/") {
		s = kadenceBlockRe().ReplaceAllStringFunc(s, func(m string) string {
			p := kadenceBlockRe().FindStringSubmatch(m)
			closer, name, attrs, void := p[1] != "", p[2], p[3], p[4] != ""
			switch {
			case name == "advancedbtn" && !void:
				if closer {
					return m + "</div>"
				}
				var a struct {
					HAlign string `json:"hAlign"` // the row's alignment on wide screens
				}
				_ = jsonx.Unmarshal([]byte(attrs), &a, remoteOpts)
				return m + `<div class="` + strings.TrimSpace("wp-block-buttons "+justification(a.HAlign)) + `">`
			case name == "singlebtn" && void:
				var a struct {
					Text      string `json:"text"`
					Link      string `json:"link"`
					Target    string `json:"target"`
					NoFollow  bool   `json:"noFollow"`
					Sponsored bool   `json:"sponsored"`
					Style     string `json:"inheritStyles"` // "fill" or "outline"
				}
				_ = jsonx.Unmarshal([]byte(attrs), &a, remoteOpts)
				if strings.TrimSpace(stripTags(a.Text)) == "" {
					return m
				}
				rebuilt = append(rebuilt, "Kadence button")
				b := buttonHTML(a.Text, a.Link, a.Target == "_blank", relOf(a.NoFollow, a.Sponsored))
				if a.Style == "outline" {
					b = strings.Replace(b, `<div class="wp-block-button">`, `<div class="wp-block-button is-style-outline">`, 1)
				}
				return m + b
			case void && !closer && !kadenceKept[name]:
				lost = append(lost, "Kadence "+firstNonEmpty(kadenceNames[name], name))
			}
			return m
		})
	}
	if strings.Contains(s, "wp:uagb/") {
		s = spectraBlocks(s, &rebuilt, &lost)
	}
	s = liveBlocks(s, o, &rebuilt, &lost)
	if strings.Contains(s, "[siteorigin_widget") {
		s = soWidgetRe().ReplaceAllStringFunc(s, func(m string) string {
			p := soWidgetRe().FindStringSubmatch(m)
			lead, class := p[1], strings.ReplaceAll(html.UnescapeString(p[3]), `\\`, `\`)
			// The layout in the page's panels_data meta is the widget's own copy;
			// the shortcode's JSON is the fallback.
			in, ok := map[string]any(nil), false
			if i, err := strconv.Atoi(p[2]); err == nil && o.panels[i] != nil {
				in, ok = o.panels[i], true
			} else {
				in, ok = soInstance(html.UnescapeString(p[4]))
			}
			h := ""
			if ok {
				h = soWidgetHTML(class, in, o.media)
			}
			if h == "" {
				lost = append(lost, "SiteOrigin "+soWidgetName(class))
				return lead
			}
			rebuilt = append(rebuilt, "SiteOrigin "+soWidgetName(class))
			return lead + h
		})
	}
	return s, rebuilt, lost
}

// soInstance reads the "instance" object of a SiteOrigin widget shortcode.
// SiteOrigin writes the body copy through wp_update_post without slashing it,
// so WordPress strips the backslashes of the JSON: a quote inside a value
// (an HTML attribute) arrives unescaped. repairJSONQuotes puts them back.
func soInstance(raw string) (map[string]any, bool) {
	var env struct {
		Instance map[string]any `json:"instance"`
	}
	for _, s := range []string{raw, repairJSONQuotes(raw)} {
		if jsonx.Unmarshal([]byte(s), &env, remoteOpts) == nil && env.Instance != nil {
			return env.Instance, true
		}
	}
	// The args object (before_widget HTML) is the usual casualty: read the
	// instance alone.
	if i := strings.LastIndex(raw, `,"args":{`); i > 0 && strings.HasPrefix(raw, `{"instance":`) {
		var in map[string]any
		for _, s := range []string{raw[len(`{"instance":`):i], repairJSONQuotes(raw[len(`{"instance":`):i])} {
			if jsonx.Unmarshal([]byte(s), &in, remoteOpts) == nil && in != nil {
				return in, true
			}
		}
	}
	return nil, false
}

// repairJSONQuotes escapes the quotes inside JSON string values that lost
// their backslash. A quote closes a string only where JSON allows it: before
// a colon, a closing bracket, or a comma that a new value follows.
func repairJSONQuotes(s string) string {
	var b strings.Builder
	in := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case !in:
			in = c == '"'
		case c == '\\' && i+1 < len(s):
			b.WriteByte(c)
			i++
			c = s[i]
		case c == '"' && !closesJSONString(s[i+1:]):
			b.WriteString(`\"`)
			continue
		case c == '"':
			in = false
		}
		b.WriteByte(c)
	}
	return b.String()
}

func closesJSONString(rest string) bool {
	rest = strings.TrimLeft(rest, " \t\r\n")
	if rest == "" {
		return true
	}
	switch rest[0] {
	case ':', '}', ']':
		return true
	case ',':
		next := strings.TrimLeft(rest[1:], " \t\r\n")
		return next != "" && strings.IndexByte(`"{[-0123456789tfn`, next[0]) >= 0
	}
	return false
}

// soWidgetHTML is the HTML of one SiteOrigin widget, "" when its settings do
// not say enough to rebuild it.
func soWidgetHTML(class string, in map[string]any, media map[string]Media) string {
	str := func(m map[string]any, k string) string {
		switch v := m[k].(type) {
		case string:
			return strings.TrimSpace(v)
		case float64, int64:
			return fmt.Sprint(v)
		}
		return ""
	}
	obj := func(m map[string]any, k string) map[string]any {
		o, _ := m[k].(map[string]any)
		return o
	}
	yes := func(m map[string]any, k string) bool {
		switch v := m[k].(type) {
		case bool:
			return v
		case string:
			return v == "1" || v == "on" || v == "true"
		case float64:
			return v != 0
		case int64:
			return v != 0
		}
		return false
	}
	title := func(t string) string {
		if t == "" {
			return ""
		}
		return `<h3 class="widget-title">` + html.EscapeString(t) + "</h3>"
	}
	mediaURL := func(id string) string {
		if m, ok := media[id]; ok {
			return m.URL
		}
		return ""
	}
	switch class {
	case "SiteOrigin_Widget_Button_Widget":
		return buttonsHTML(buttonHTML(str(in, "text"), soLink(str(in, "url")), yes(in, "new_window"), ""), str(obj(in, "design"), "align"))
	case "SiteOrigin_Widget_Cta_Widget":
		btn := obj(in, "button")
		parts := title(str(in, "title"))
		if t := str(in, "sub_title"); t != "" {
			parts += "<p>" + html.EscapeString(t) + "</p>"
		}
		if btn != nil {
			parts += buttonsHTML(buttonHTML(str(btn, "text"), soLink(str(btn, "url")), yes(btn, "new_window"), ""), str(obj(btn, "design"), "align"))
		}
		return parts
	case "SiteOrigin_Widget_Headline_Widget":
		out := ""
		for _, k := range []string{"headline", "sub_headline"} {
			h := obj(in, k)
			if h == nil || str(h, "text") == "" {
				continue
			}
			tag := str(h, "tag")
			if !headlineTag(tag) {
				tag = map[string]string{"headline": "h2", "sub_headline": "h3"}[k]
			}
			text := html.EscapeString(str(h, "text"))
			if u := soLink(str(h, "destination_url")); u != "" {
				text = `<a href="` + html.EscapeString(u) + `">` + text + "</a>"
			}
			out += "<" + tag + textAlign(str(h, "align")) + ">" + text + "</" + tag + ">"
		}
		return out
	case "SiteOrigin_Widget_Image_Widget":
		src := firstNonEmpty(mediaURL(str(in, "image")), str(in, "image_fallback"))
		if src == "" {
			return ""
		}
		t, pos := str(in, "title"), str(in, "title_position")
		img := imageHTML(src, str(in, "alt"), soLink(str(in, "url")), yes(in, "new_window"), "", "", "")
		switch {
		case t == "" || pos == "hidden":
			return img
		case pos == "below":
			return img + title(t)
		}
		return title(t) + img
	case "WP_Widget_Media_Image":
		src := firstNonEmpty(str(in, "url"), mediaURL(str(in, "attachment_id")))
		if src == "" {
			return ""
		}
		link := ""
		switch str(in, "link_type") {
		case "custom":
			link = str(in, "link_url")
		case "file":
			link = src
		}
		return title(str(in, "title")) + imageHTML(src, str(in, "alt"), link, str(in, "link_target") == "_blank", str(in, "caption"), str(in, "width"), str(in, "height"))
	case "SiteOrigin_Widget_Video_Widget", "WP_Widget_Media_Video":
		u := str(in, "url")
		if v := obj(in, "video"); v != nil && str(in, "host_type") != "self" {
			u = str(v, "external_video")
		}
		if !youtubeRe().MatchString(u) && !vimeoRe().MatchString(u) {
			return "" // a self-hosted file: the export holds no copy of the player
		}
		return title(str(in, "title")) + "<p>" + html.EscapeString(u) + "</p>"
	case "WP_Widget_Custom_HTML":
		if str(in, "content") == "" {
			return ""
		}
		return title(str(in, "title")) + str(in, "content")
	}
	return ""
}

// soLink turns a SiteOrigin link into a URL: "post: 12" is SiteOrigin's link
// to a post by id, which the link rewrite resolves to the imported entry.
func soLink(u string) string {
	if m := soPostLinkRe().FindStringSubmatch(u); m != nil {
		return "/?p=" + m[1]
	}
	return u
}

func headlineTag(t string) bool {
	switch t {
	case "h1", "h2", "h3", "h4", "h5", "h6", "p":
		return true
	}
	return false
}

func textAlign(a string) string {
	switch a {
	case "center", "right", "left":
		return ` class="has-text-align-` + a + `"`
	}
	return ""
}

func relOf(noFollow, sponsored bool) string {
	var rel []string
	if noFollow {
		rel = append(rel, "nofollow")
	}
	if sponsored {
		rel = append(rel, "sponsored")
	}
	return strings.Join(rel, " ")
}

// buttonHTML is a WordPress button, which the theme styles like a core
// Buttons block; text may hold inline formatting and is kept as text only.
func buttonHTML(text, link string, newTab bool, rel string) string {
	text = html.EscapeString(stripTags(text))
	if text == "" {
		return ""
	}
	if link == "" {
		return `<div class="wp-block-button"><span class="wp-block-button__link wp-element-button">` + text + "</span></div>"
	}
	a := `<a class="wp-block-button__link wp-element-button" href="` + html.EscapeString(link) + `"`
	if newTab {
		a += ` target="_blank"`
		rel = strings.TrimSpace("noopener " + rel)
	}
	if rel != "" {
		a += ` rel="` + rel + `"`
	}
	return `<div class="wp-block-button">` + a + ">" + text + "</a></div>"
}

// buttonsHTML wraps a button in a Buttons row, placed as align says (left,
// center, right; anything else stays on the left).
func buttonsHTML(button, align string) string {
	if button == "" {
		return ""
	}
	return `<div class="` + strings.TrimSpace("wp-block-buttons "+justification(align)) + `">` + button + "</div>"
}

func imageHTML(src, alt, link string, newTab bool, caption, width, height string) string {
	img := `<img src="` + html.EscapeString(src) + `" alt="` + html.EscapeString(alt) + `"`
	if width != "" && height != "" && width != "0" && height != "0" {
		img += ` width="` + html.EscapeString(width) + `" height="` + html.EscapeString(height) + `"`
	}
	img += " />"
	if link != "" {
		a := `<a href="` + html.EscapeString(link) + `"`
		if newTab {
			a += ` target="_blank" rel="noopener"`
		}
		img = a + ">" + img + "</a>"
	}
	if caption != "" {
		img += `<figcaption class="wp-element-caption">` + html.EscapeString(stripTags(caption)) + "</figcaption>"
	}
	return `<figure class="wp-block-image">` + img + "</figure>"
}

// soWidgetName is the report name of a SiteOrigin widget class:
// SiteOrigin_Widget_GoogleMap_Widget is "google map widget".
func soWidgetName(class string) string {
	name := class
	if i := strings.LastIndexByte(name, '\\'); i >= 0 {
		name = name[i+1:]
	}
	for _, p := range []string{"SiteOrigin_Widgets_", "SiteOrigin_Widget_", "WP_Widget_"} {
		name = strings.TrimPrefix(name, p)
	}
	name = strings.TrimSuffix(name, "_Widget")
	if n, ok := map[string]string{"Cta": "call to action", "ContactForm": "contact form", "GoogleMap": "Google map"}[name]; ok {
		return n + " widget"
	}
	var b strings.Builder
	prev := rune(0)
	for _, r := range name {
		switch {
		case r == '_':
			r = ' '
		case unicode.IsUpper(r) && prev != 0 && unicode.IsLower(prev):
			b.WriteByte(' ')
		}
		b.WriteRune(unicode.ToLower(r))
		prev = r
	}
	return strings.Join(strings.Fields(b.String()), " ") + " widget"
}

// countedList joins names with a count for repeats, sorted:
// "Kadence button x2, SiteOrigin image widget".
func countedList(names []string) string {
	n := map[string]int{}
	for _, s := range names {
		n[s]++
	}
	keys := make([]string, 0, len(n))
	for k := range n {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for i, k := range keys {
		if n[k] > 1 {
			keys[i] = fmt.Sprintf("%s x%d", k, n[k])
		}
	}
	return strings.Join(keys, ", ")
}

// WithPanels gives Convert the SiteOrigin layout of the item (its
// panels_data meta, PHP-serialised), whose widgets rebuild the widget
// shortcodes of the body copy more reliably than the copy's own JSON.
func WithPanels(meta string) ConvertOption {
	return func(o *convertOpts) {
		if !strings.HasPrefix(meta, "a:") {
			return
		}
		v, err := phpUnserialize(meta)
		if err != nil {
			return
		}
		ws, ok := phpGet(v, "widgets").(*phpArray)
		if !ok {
			return
		}
		o.panels = map[int]map[string]any{}
		for n, k := range ws.Keys {
			w, _ := phpToAny(ws.Vals[k]).(map[string]any)
			if w == nil {
				continue
			}
			// The panel's data-index is the widget's panels_info id, its
			// place in the list unless a plugin renumbered it.
			id := n
			if info, ok := w["panels_info"].(map[string]any); ok {
				if v, ok := info["id"].(int64); ok {
					id = int(v)
				}
			}
			o.panels[id] = w
		}
	}
}
