package wpimport

import (
	"html"
	"strconv"
	"strings"

	"hatamoto.dev/core/internal/builder"
)

const (
	maxDiviMapQuery = 300
	maxDiviLoop     = 48
)

// mapPins maps a map to the map widget, which shows one place, and the text
// of its pins under it. Without an address of its own the first pin gives it.
func (b *diviBuilder) mapPins(n *diviNode, depth int) []*builder.Node {
	query := divPlain(n.Attrs["address"], maxDiviMapQuery)
	var text []*builder.Node
	var rest []*diviNode
	for _, k := range n.Kids {
		if k.Name != "et_pb_map_pin" {
			rest = append(rest, k)
			continue
		}
		b.st.Mapped++
		if query == "" {
			query = divPlain(k.Attrs["pin_address"], maxDiviMapQuery)
		}
		text = b.heading(text, k.Attrs["title"], 4)
		text = append(text, b.richtext(k.Inner, false)...)
		rest = append(rest, k.Kids...) // modules left unclosed
	}
	var out []*builder.Node
	if query != "" {
		out = append(out, &builder.Node{T: "map", P: map[string]any{"query": query}})
	}
	return append(append(out, text...), b.kids(rest, depth)...)
}

// diviBlogLoop is a blog module as a list of the latest posts: title, excerpt
// and link, as many as the module shows. nil when it shows other content or
// chosen categories only: those are ids of the old site, and a list of every
// post would be wrong.
func diviBlogLoop(a map[string]string) *builder.Node {
	if t := a["post_type"]; t != "" && t != "post" {
		return nil
	}
	if c := strings.TrimSpace(a["include_categories"]); c != "" && c != "all" {
		return nil
	}
	limit := 10 // Divi's default
	if v, err := strconv.Atoi(strings.TrimSpace(a["posts_number"])); err == nil && v > 0 {
		limit = min(v, maxDiviLoop)
	}
	p := map[string]any{"from": "query", "schema": "post", "order": "newest", "limit": limit, "paging": "pages"}
	if a["show_pagination"] == "off" {
		p["paging"] = "none"
	}
	more := strings.TrimSpace(html.UnescapeString(a["read_more_text"]))
	if more == "" {
		more = "Read more"
	}
	return &builder.Node{T: "loop", P: p, C: []*builder.Node{{T: "container", P: map[string]any{"tag": "article"}, C: []*builder.Node{
		{T: "heading", P: map[string]any{"level": 2}, B: map[string]string{"text": "loop.item.title"}},
		{T: "text", B: map[string]string{"text": "loop.item.excerpt"}},
		{T: "button", P: map[string]any{"text": divPlain(more, maxDiviLabel)}, B: map[string]string{"href": "loop.item.url"}},
	}}}}
}
