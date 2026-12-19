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
	switch t := divi5Text(a, "module.advanced.type.desktop.value"); {
	case name == "section" && t == "fullwidth":
		out = append(out, divi5Attr{"fullwidth", "on"})
	case strings.HasPrefix(name, "column"):
		out = append(out, divi5Attr{"type", t})
	}
	return out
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

// divi5Module is a block with content of its own as a Divi 4 module: its
// shortcode, attributes and text.
func divi5Module(name, code string, a map[string]any) (string, []divi5Attr, string) {
	attrs := divi5Box(name, a)
	add := func(key, val string) { attrs = append(attrs, divi5Attr{key, val}) }
	content := divi5Inner(a, "content", "text")
	level := strings.ToLower(divi5Text(a, "title.decoration.font.font.desktop.value.headingLevel"))
	if len(level) != 2 || level[0] != 'h' || level[1] < '1' || level[1] > '6' {
		level = ""
	}
	switch name {
	case "text", "code", "fullwidth-code":
		return code, attrs, content
	case "heading":
		h := firstNonEmpty(level, "h2")
		return "et_pb_text", attrs, "<" + h + ">" + divi5Inner(a, "title", "text") + "</" + h + ">"
	case "link":
		text, href := html.EscapeString(stripTags(content)), divi5Text(a, "content.innerContent.desktop.value.linkUrl")
		if diviSafeURL(href) {
			text = `<a href="` + html.EscapeString(href) + `">` + text + `</a>`
		}
		return "et_pb_text", attrs, "<p>" + text + "</p>"
	case "image":
		const at = "image.innerContent.desktop.value."
		add("src", divi5Text(a, at+"src"))
		add("alt", divi5Text(a, at+"alt"))
		add("url", divi5Text(a, at+"linkUrl"))
		add("url_new_window", divi5NewWindow(divi5Text(a, at+"linkTarget")))
		return code, attrs, ""
	case "gallery":
		add("gallery_ids", divi5Text(a, "image.advanced.galleryIds.desktop.value"))
		return code, attrs, ""
	case "video":
		add("src", divi5Inner(a, "video", "src"))
		return code, attrs, ""
	case "divider":
		return code, attrs, ""
	case "accordion-item", "toggle":
		add("open", divi5Text(a, "module.advanced.open.desktop.value"))
	case "blurb":
		add("image", divi5Text(a, "imageIcon.innerContent.desktop.value.src"))
		add("header_level", level)
	case "slide":
		add("heading", divi5Inner(a, "title", "text"))
		add("image", divi5Text(a, "image.innerContent.desktop.value.src"))
		add("button_link", divi5Text(a, "button.innerContent.desktop.value.linkUrl"))
	}
	if name != "slide" {
		add("title", divi5Inner(a, "title", "text"))
	}
	add("button_text", divi5Text(a, "button.innerContent.desktop.value.text"))
	add("button_url", divi5Text(a, "button.innerContent.desktop.value.linkUrl"))
	add("url_new_window", divi5NewWindow(divi5Text(a, "button.innerContent.desktop.value.linkTarget")))
	return code, attrs, content + divi5Rest(a)
}

// divi5Rest is the text of the elements divi5Module does not know by name, as
// paragraphs in a stable order, so that no module loses its words.
func divi5Rest(a map[string]any) string {
	known := []string{"module", "title", "content", "button", "image", "imageIcon", "video", "thumbnail", "icon"}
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
