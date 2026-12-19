package wpimport

import (
	"html"
	"strings"

	"hatamoto.dev/core/internal/builder"
)

// module maps the Divi modules that have no widget of the same name but whose
// parts do: their text used to come across without the figures, the images and
// the links next to it.
func (b *diviBuilder) module(n *diviNode, depth int) []*builder.Node {
	a := n.Attrs
	switch n.Name {
	case "et_pb_counters":
		return b.counters(n, depth)
	case "et_pb_circle_counter":
		return b.withKids([]*builder.Node{diviStat(a["number"], a["title"], a["percent_sign"] != "off")}, n, depth)
	case "et_pb_countdown_timer":
		// The date stays as stored: a written-out month would need the site's language.
		out := b.heading(nil, a["title"], 4)
		return b.withKids(append(out, b.richtext(diviTextHTML(a["date_time"]), false)...), n, depth)
	case "et_pb_team_member":
		return b.withKids([]*builder.Node{b.teamMember(n)}, n, depth)
	case "et_pb_slide":
		return b.withKids([]*builder.Node{b.slide(n)}, n, depth)
	case "et_pb_social_media_follow":
		return b.socialLinks(n, depth)
	case "et_pb_audio":
		out := b.heading(nil, a["title"], 4)
		text := diviTextHTML(a["artist_name"])
		if u := strings.TrimSpace(html.UnescapeString(a["audio"])); diviSafeURL(u) {
			e := html.EscapeString(u)
			text += `<p><a href="` + e + `">` + e[strings.LastIndex(e, "/")+1:] + `</a></p>`
		}
		return b.withKids(append(out, b.richtext(text, false)...), n, depth)
	}
	// A slider: its slides one under the other.
	return b.kids(n.Kids, depth)
}

func diviStat(value, label string, percent bool) *builder.Node {
	p := map[string]any{"value": divPlain(strings.TrimSuffix(strings.TrimSpace(value), "%"), maxDiviStatVal), "label": divPlain(label, maxDiviLabel)}
	if percent {
		p["suffix"] = "%"
	}
	return &builder.Node{T: "stat", P: p}
}

// counters maps bar counters to figures, side by side when they fit.
func (b *diviBuilder) counters(n *diviNode, depth int) []*builder.Node {
	var stats []*builder.Node
	var rest []*diviNode
	for _, k := range n.Kids {
		if k.Name != "et_pb_counter" {
			rest = append(rest, k)
			continue
		}
		b.st.Mapped++
		stats = append(stats, diviStat(k.Attrs["percent"], k.Inner, true))
		rest = append(rest, k.Kids...) // modules left unclosed
	}
	if len(stats) >= 2 && len(stats) <= 6 {
		stats = []*builder.Node{{T: "columns", P: map[string]any{"count": len(stats)}, C: stats}}
	}
	return append(stats, b.kids(rest, depth)...)
}

// diviLinks is links as one paragraph, "" without a usable one.
func diviLinks(links [][2]string) string {
	var out []string
	for _, l := range links {
		if u := strings.TrimSpace(html.UnescapeString(l[1])); diviSafeURL(u) && diviText(l[0]) != "" {
			out = append(out, `<a href="`+html.EscapeString(u)+`">`+diviText(l[0])+`</a>`)
		}
	}
	if len(out) == 0 {
		return ""
	}
	return "<p>" + strings.Join(out, " · ") + "</p>"
}

func (b *diviBuilder) teamMember(n *diviNode) *builder.Node {
	a := n.Attrs
	var c []*builder.Node
	if img := b.image(a["image_url"], firstNonEmpty(a["image_alt"], a["name"]), "", ""); img != nil {
		c = append(c, img)
	}
	c = b.heading(c, a["name"], 4)
	c = append(c, b.richtext(diviTextHTML(a["position"]), false)...)
	c = append(c, b.richtext(n.Inner, false)...)
	c = append(c, b.richtext(diviLinks([][2]string{
		{"Facebook", a["facebook_url"]}, {"X", a["twitter_url"]}, {"LinkedIn", a["linkedin_url"]},
	}), false)...)
	return b.box("", b.style(a), c)
}

func (b *diviBuilder) slide(n *diviNode) *builder.Node {
	a := n.Attrs
	c := b.heading(nil, a["heading"], 2)
	c = append(c, b.richtext(n.Inner, false)...)
	c = append(c, b.button(a["button_text"], a["button_link"], "")...)
	if img := b.image(a["image"], a["image_alt"], "", ""); img != nil {
		c = append(c, img)
	}
	return b.box("", b.style(a), c)
}

func (b *diviBuilder) socialLinks(n *diviNode, depth int) []*builder.Node {
	var links [][2]string
	var rest []*diviNode
	for _, k := range n.Kids {
		if k.Name != "et_pb_social_media_follow_network" {
			rest = append(rest, k)
			continue
		}
		b.st.Mapped++
		name := divPlain(firstNonEmpty(k.Inner, k.Attrs["social_network"]), maxDiviLabel)
		if r := []rune(name); len(r) > 0 {
			name = strings.ToUpper(string(r[:1])) + string(r[1:])
		}
		links = append(links, [2]string{name, k.Attrs["url"]})
		rest = append(rest, k.Kids...)
	}
	return append(b.richtext(diviLinks(links), false), b.kids(rest, depth)...)
}

// portrait puts the photo of a testimonial above its quote.
func (b *diviBuilder) portrait(a map[string]string, quote *builder.Node) []*builder.Node {
	img := b.image(a["portrait_url"], a["author"], "", "")
	if img == nil {
		return []*builder.Node{quote}
	}
	img.S = map[string]map[string]string{"base": {"w": "96px"}} // Divi shows it at 90px
	return []*builder.Node{img, quote}
}
