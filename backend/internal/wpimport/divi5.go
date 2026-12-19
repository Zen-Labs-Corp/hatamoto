package wpimport

import (
	"html"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"

	"hatamoto.dev/core/internal/jsonx"
)

// Divi 5 stores a layout as blocks. Every text, image and link sits in the
// JSON of a block comment, so a body read as HTML is empty. divi5Shortcodes
// writes such a body in the shortcodes of Divi 4, and the one converter
// handles both versions.

var divi5BlockRe = sync.OnceValue(func() *regexp.Regexp {
	// "--" is escaped inside block JSON, so the first "-->" ends the comment.
	return regexp.MustCompile(`(?s)<!--\s+(/)?wp:divi/([a-z0-9-]+)\s+(?:(\{.*?\})\s+)?(/)?-->`)
})

// divi5VarRe matches a reference to a Divi global variable. Its value is an
// option of the old site, which neither source has.
var divi5VarRe = sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(`(?s)\$variable\(.*?\)\$`) })

func hasDivi5(s string) bool { return strings.Contains(s, "<!-- wp:divi/") }

// divi5Boxes are the blocks that hold other blocks and have nothing to say
// themselves.
var divi5Boxes = map[string]bool{
	"section": true, "row": true, "row-inner": true, "column": true, "column-inner": true, "group": true, "group-carousel": true,
	"accordion": true, "tabs": true, "slider": true, "fullwidth-slider": true, "counters": true, "pricing-tables": true,
	"social-media-follow": true,
}

// divi5Shortcodes rewrites the Divi 5 blocks of s as Divi 4 shortcodes.
// Anything else in the body, core blocks included, stays where it is.
func divi5Shortcodes(s string) string {
	var sb strings.Builder
	var dark []bool // per open box: does its text stand on a dark background
	last := 0
	for _, m := range divi5BlockRe().FindAllStringSubmatchIndex(s, -1) {
		sb.WriteString(s[last:m[0]])
		last = m[1]
		name := s[m[4]:m[5]]
		var a map[string]any
		if m[6] >= 0 {
			_ = jsonx.Unmarshal([]byte(s[m[6]:m[7]]), &a, remoteOpts) // a block that does not parse keeps its place, empty
		}
		if name == "global-layout" {
			// A global module: the page holds its name and the values it was saved with.
			local, _ := a["localAttrs"].(map[string]any)
			if n, ok := strings.CutPrefix(divi5Text(a, "blockName"), "divi/"); ok && n != "global-layout" {
				name, a = n, local
			}
		}
		code := "et_pb_" + strings.ReplaceAll(name, "-", "_")
		switch {
		case name == "placeholder", name == "icon": // Divi's wrapper, and a symbol of an icon font
		case m[2] >= 0:
			sb.WriteString("[/" + code + "]")
			if divi5Boxes[name] && len(dark) > 0 {
				dark = dark[:len(dark)-1]
			}
		case divi5Boxes[name]:
			attrs := divi5Box(name, a)
			was := len(dark) > 0 && dark[len(dark)-1]
			is, known := divi5Dark(attrs[0].val)
			if !known {
				is = was
			} else if is != was {
				attrs = append(attrs, divi5Attr{"text_color", map[bool]string{true: "#ffffff", false: "#111827"}[is]})
			}
			sb.WriteString(divi5Open(code, attrs))
			if m[8] >= 0 {
				sb.WriteString("[/" + code + "]")
			} else {
				dark = append(dark, is)
			}
		default:
			code, attrs, inner := divi5Module(name, code, a)
			sb.WriteString(divi5Open(code, attrs) + inner)
			if m[8] >= 0 || code != "et_pb_"+strings.ReplaceAll(name, "-", "_") {
				sb.WriteString("[/" + code + "]")
			}
		}
	}
	sb.WriteString(s[last:])
	return sb.String()
}

type divi5Attr struct{ key, val string }

var divi5Escape = strings.NewReplacer(`"`, "%22", "[", "%91", "]", "%93")

func divi5Open(code string, attrs []divi5Attr) string {
	var sb strings.Builder
	sb.WriteString("[" + code)
	for _, a := range attrs {
		if a.val != "" {
			sb.WriteString(" " + a.key + `="` + divi5Escape.Replace(a.val) + `"`)
		}
	}
	sb.WriteString("]")
	return sb.String()
}

// divi5At is the value at a dotted path of block attributes, nil when absent.
func divi5At(a map[string]any, path string) any {
	var v any = a
	for k := range strings.SplitSeq(path, ".") {
		m, ok := v.(map[string]any)
		if !ok {
			return nil
		}
		v = m[k]
	}
	return v
}

// divi5Text is the text at path, without references to global variables.
func divi5Text(a map[string]any, path string) string {
	switch v := divi5At(a, path).(type) {
	case string:
		return strings.TrimSpace(divi5VarRe().ReplaceAllString(v, ""))
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	}
	return ""
}

// divi5Inner is the content of element el on desktop: a text, or the field
// key of it when the element holds several.
func divi5Inner(a map[string]any, el, key string) string {
	const at = ".innerContent.desktop.value"
	if v := divi5Text(a, el+at); v != "" {
		return v
	}
	return divi5Text(a, el+at+"."+key)
}

// divi5Box is the style a block shares with its Divi 4 module.
func divi5Box(name string, a map[string]any) []divi5Attr {
	const bg = "module.decoration.background.desktop.value."
	out := []divi5Attr{
		{"background_color", divi5Text(a, bg+"color")},
		{"text_orientation", divi5Text(a, "module.advanced.text.text.desktop.value.orientation")},
		{"background_layout", divi5Text(a, "module.advanced.text.text.desktop.value.color")},
	}
	if divi5Text(a, bg+"image.enabled") != "off" {
		out = append(out, divi5Attr{"background_image", divi5Text(a, bg+"image.url")})
	}
	for _, d := range []struct{ device, key string }{{"desktop", "custom_padding"}, {"tablet", "custom_padding_tablet"}, {"phone", "custom_padding_phone"}} {
		var p [4]string
		for i, side := range []string{"top", "right", "bottom", "left"} {
			p[i] = divi5Text(a, "module.decoration.spacing."+d.device+".value.padding."+side)
		}
		if v := strings.Join(p[:], "|"); v != "|||" {
			out = append(out, divi5Attr{d.key, v})
		}
	}
	out = append(out, divi5Hidden(a)...)
	switch t := divi5Text(a, "module.advanced.type.desktop.value"); {
	case name == "section" && t == "fullwidth":
		out = append(out, divi5Attr{"fullwidth", "on"})
	case strings.HasPrefix(name, "column"):
		out = append(out, divi5Attr{"type", t})
	}
	return out
}

// divi5Hidden is the devices a block is hidden on, as Divi 4 wrote them. Only
// an "on" of its own hides it on a device; nothing is taken from a wider one.
// Hidden on all of them, the block is switched off.
func divi5Hidden(a map[string]any) []divi5Attr {
	var on [3]string
	for i, device := range []string{"phone", "tablet", "desktop"} {
		on[i] = "off"
		if divi5Text(a, "module.decoration.disabledOn."+device+".value") == "on" {
			on[i] = "on"
		}
	}
	switch v := strings.Join(on[:], "|"); v {
	case "off|off|off":
		return nil
	case "on|on|on":
		return []divi5Attr{{"disabled", "on"}}
	default:
		return []divi5Attr{{"disabled_on", v}}
	}
}

// divi5Dark reports whether a background colour is dark; known is false for
// none, or one that is not a plain colour. Divi 5 sets text colours per
// element, mostly as global variables this import cannot read, so the text on
// a dark background is made light here to stay readable.
func divi5Dark(color string) (dark, known bool) {
	c, ok := diviColor(color, nil)
	if !ok || len(c) != 7 {
		return false, false
	}
	v, err := strconv.ParseUint(c[1:], 16, 32)
	if err != nil {
		return false, false
	}
	return 299*(v>>16)+587*(v>>8&255)+114*(v&255) < 128*1000, true
}

func divi5NewWindow(v string) string {
	if v == "on" || v == "_blank" {
		return "on"
	}
	return ""
}

// divi5Fields names, per block, where Divi 5 keeps the attributes the
// converter reads: attribute -> path, with "*" for the desktop value. The
// names are those of the conversion outlines Divi 5 ships with its modules.
var divi5Fields = map[string][]divi5Attr{
	"text":            {},
	"code":            {},
	"divider":         {},
	"button":          {{"button_text", "button.innerContent.*.text"}, {"button_url", "button.innerContent.*.linkUrl"}, {"url_new_window", "button.innerContent.*.linkTarget"}},
	"image":           {{"src", "image.innerContent.*.src"}, {"alt", "image.innerContent.*.alt"}, {"url", "image.innerContent.*.linkUrl"}, {"url_new_window", "image.innerContent.*.linkTarget"}},
	"gallery":         {{"gallery_ids", "image.advanced.galleryIds.*"}},
	"video":           {{"src", "video.innerContent.*.src"}},
	"blurb":           {{"title", "title.innerContent.*.text"}, {"image", "imageIcon.innerContent.*.src"}, {"header_level", "title.decoration.font.font.*.headingLevel"}},
	"tab":             {{"title", "title.innerContent.*"}},
	"toggle":          {{"title", "title.innerContent.*"}, {"open", "module.advanced.open.*"}},
	"cta":             {{"title", "title.innerContent.*"}, {"button_text", "button.innerContent.*.text"}, {"button_url", "button.innerContent.*.linkUrl"}, {"url_new_window", "button.innerContent.*.linkTarget"}},
	"slide":           {{"heading", "title.innerContent.*"}, {"button_text", "button.innerContent.*.text"}, {"button_link", "button.innerContent.*.linkUrl"}, {"image", "image.innerContent.*.src"}, {"image_alt", "image.innerContent.*.alt"}},
	"audio":           {{"title", "title.innerContent.*"}, {"artist_name", "artistName.innerContent.*"}, {"audio", "audio.innerContent.*"}},
	"map":             {{"address", "map.innerContent.*.address"}},
	"map-pin":         {{"title", "title.innerContent.*"}, {"pin_address", "pin.innerContent.*.address"}},
	"signup":          {{"title", "title.innerContent.*"}, {"button_text", "button.innerContent.*.text"}},
	"menu":            {{"logo", "logo.innerContent.*.src"}, {"logo_alt", "logo.innerContent.*.alt"}, {"logo_url", "logo.innerContent.*.linkUrl"}},
	"blog":            {{"posts_number", "post.advanced.number.*"}, {"include_categories", "post.advanced.categories.*"}, {"post_type", "post.advanced.type.*"}, {"show_pagination", "pagination.advanced.enable.*"}},
	"counter":         {{"percent", "barProgress.innerContent.*"}},
	"countdown-timer": {{"title", "title.innerContent.*"}, {"date_time", "content.advanced.dateTime.*"}},
	"number-counter":  {{"title", "title.innerContent.*"}, {"number", "number.innerContent.*"}, {"percent_sign", "number.advanced.enablePercentSign.*"}},
	"circle-counter":  {{"title", "title.innerContent.*"}, {"number", "number.innerContent.*"}, {"percent_sign", "number.advanced.percentSign.*"}},
	"testimonial":     {{"author", "author.innerContent.*"}, {"job_title", "jobTitle.innerContent.*"}, {"company_name", "company.innerContent.*.text"}, {"portrait_url", "portrait.innerContent.*.url"}},
	"team-member": {{"name", "name.innerContent.*"}, {"position", "position.innerContent.*"}, {"image_url", "image.innerContent.*.url"}, {"facebook_url", "social.innerContent.*.facebookUrl"},
		{"twitter_url", "social.innerContent.*.twitterUrl"}, {"linkedin_url", "social.innerContent.*.linkedinUrl"}},
	"pricing-table": {{"title", "title.innerContent.*"}, {"subtitle", "subtitle.innerContent.*"}, {"currency", "currencyFrequency.innerContent.*.currency"}, {"per", "currencyFrequency.innerContent.*.per"},
		{"sum", "price.innerContent.*"}, {"button_text", "button.innerContent.*.text"}, {"button_url", "button.innerContent.*.linkUrl"}, {"url_new_window", "button.innerContent.*.linkTarget"}},
	"fullwidth-header": {{"title", "title.innerContent.*"}, {"subhead", "subhead.innerContent.*"}, {"button_one_text", "buttonOne.innerContent.*.text"}, {"button_one_url", "buttonOne.innerContent.*.linkUrl"},
		{"button_two_text", "buttonTwo.innerContent.*.text"}, {"button_two_url", "buttonTwo.innerContent.*.linkUrl"}, {"header_image_url", "image.innerContent.*.src"}, {"image_alt_text", "image.innerContent.*.alt"}},
	"social-media-follow-network": {{"social_network", "socialNetwork.innerContent.*.title"}, {"url", "socialNetwork.innerContent.*.link"}},
	"contact-form":                {{"title", "title.innerContent.*"}, {"success_message", "module.advanced.successMessage.*"}, {"submit_button_text", "button.innerContent.*.text"}},
	"contact-field": {{"field_id", "fieldItem.advanced.id.*"}, {"field_title", "fieldItem.innerContent.*"}, {"field_type", "fieldItem.advanced.type.*"}, {"required_mark", "fieldItem.advanced.required.*"},
		{"select_options", "fieldItem.advanced.selectOptions.*"}, {"radio_options", "fieldItem.advanced.radioOptions.*"}, {"checkbox_options", "fieldItem.advanced.checkboxOptions.*"}},
}

// divi5Same are blocks that read like another one.
var divi5Same = map[string]string{"accordion-item": "toggle", "fullwidth-code": "code", "fullwidth-image": "image", "fullwidth-map": "map", "fullwidth-menu": "menu"}

// divi5Value is the value at a path of divi5Fields as an attribute: a list of
// ids joined with commas, a list of options as the JSON Divi 4 stored.
func divi5Value(a map[string]any, path string) string {
	path = strings.Replace(path, "*", "desktop.value", 1)
	list, ok := divi5At(a, path).([]any)
	if !ok {
		return divi5Text(a, path)
	}
	ids := make([]string, 0, len(list))
	for _, v := range list {
		id, ok := v.(string)
		if !ok {
			raw, err := jsonx.Marshal(list)
			if err != nil {
				return ""
			}
			return string(raw)
		}
		ids = append(ids, id)
	}
	return strings.Join(ids, ",")
}

// divi5Module is a block with content of its own as a Divi 4 module: its
// shortcode, attributes and text.
func divi5Module(name, code string, a map[string]any) (string, []divi5Attr, string) {
	attrs := divi5Box(name, a)
	content := firstNonEmpty(divi5Inner(a, "content", "text"), divi5Text(a, "content.desktop.value"))
	switch name {
	case "heading":
		h := strings.ToLower(divi5Text(a, "title.decoration.font.font.desktop.value.headingLevel"))
		if len(h) != 2 || h[0] != 'h' || h[1] < '1' || h[1] > '6' {
			h = "h2"
		}
		return "et_pb_text", attrs, "<" + h + ">" + divi5Inner(a, "title", "text") + "</" + h + ">"
	case "link":
		text, href := html.EscapeString(stripTags(content)), divi5Text(a, "content.innerContent.desktop.value.linkUrl")
		if diviSafeURL(href) {
			text = `<a href="` + html.EscapeString(href) + `">` + text + `</a>`
		}
		return "et_pb_text", attrs, "<p>" + text + "</p>"
	case "counter", "social-media-follow-network":
		content = firstNonEmpty(divi5Text(a, "title.innerContent.desktop.value"), divi5Text(a, "socialNetwork.innerContent.desktop.value.label"))
	case "contact-form", "contact-field":
		content = ""
	case "fullwidth-image":
		code = "et_pb_image"
	}
	fields, known := divi5Fields[firstNonEmpty(divi5Same[name], name)]
	if !known {
		attrs = append(attrs, divi5Attr{"title", divi5Inner(a, "title", "text")}, divi5Attr{"button_text", divi5Text(a, "button.innerContent.desktop.value.text")},
			divi5Attr{"button_url", divi5Text(a, "button.innerContent.desktop.value.linkUrl")})
		return code, attrs, content + divi5Rest(a)
	}
	for _, f := range fields {
		v := divi5Value(a, f.val)
		if f.key == "url_new_window" {
			v = divi5NewWindow(v)
		}
		attrs = append(attrs, divi5Attr{f.key, v})
	}
	return code, attrs, content
}

// divi5Rest is the text of the elements of a block that divi5Fields does not
// know, as paragraphs in a stable order, so that no module loses its words.
func divi5Rest(a map[string]any) string {
	known := []string{"module", "title", "content", "button", "image", "imageIcon", "video", "thumbnail", "icon", "email", "redirect", "captcha"}
	els := make([]string, 0, len(a))
	for el := range a {
		if !slices.Contains(known, el) {
			els = append(els, el)
		}
	}
	slices.Sort(els)
	var sb strings.Builder
	for _, el := range els {
		if v := diviText(stripTags(divi5Inner(a, el, "text"))); v != "" {
			sb.WriteString("<p>" + v + "</p>")
		}
	}
	return sb.String()
}
