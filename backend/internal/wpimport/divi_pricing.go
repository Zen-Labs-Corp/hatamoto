package wpimport

import (
	"regexp"
	"slices"
	"strings"
	"sync"

	"hatamoto.dev/core/internal/builder"
)

// pricingTables sets two to six tables side by side, as Divi does; anything
// else in the module is stacked.
func (b *diviBuilder) pricingTables(n *diviNode, depth int) []*builder.Node {
	if len(n.Kids) < 2 || len(n.Kids) > 6 || slices.ContainsFunc(n.Kids, func(k *diviNode) bool {
		return k.Name != "et_pb_pricing_table" || len(k.Kids) > 0
	}) {
		return b.kids(n.Kids, depth)
	}
	cols := &builder.Node{T: "columns", P: map[string]any{"count": len(n.Kids)}}
	for _, k := range n.Kids {
		b.st.Mapped++
		cols.C = append(cols.C, b.pricingTable(k))
	}
	return []*builder.Node{cols}
}

func (b *diviBuilder) pricingTable(n *diviNode) *builder.Node {
	a := n.Attrs
	c := b.heading(nil, a["title"], 2)
	text := diviTextHTML(a["subtitle"]) + diviPriceHTML(a)
	if strings.Contains(n.Inner, "[") {
		// A shortcode may become a node of its own, such as a form.
		c = append(c, b.richtext(text, false)...)
		if inner := b.body(n.Inner); inner != "" {
			c = append(c, b.htmlNodes(inner)...)
		}
	} else {
		c = append(c, b.richtext(text+diviPricingItems(n.Inner), false)...)
	}
	c = append(c, b.button(a["button_text"], a["button_url"], a["url_new_window"])...)
	return b.box("", b.style(a), c)
}

// diviPriceHTML is the price line of a pricing table: "$49 / visit".
func diviPriceHTML(a map[string]string) string {
	sum := diviText(a["sum"])
	if sum == "" {
		return ""
	}
	price := "<p><strong>" + diviText(a["currency"]) + sum + "</strong>"
	if per := diviText(a["per"]); per != "" {
		price += " / " + per
	}
	return price + "</p>"
}

var diviLineRe = sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(`(?i)\s*(?:<br\s*/?>|</?p>|\r?\n)\s*`) })

// diviPricingItems turns the lines of a pricing table into a list. Divi marks
// a line "+" when the plan includes it and "-" when it does not; the latter is
// struck through. Content with blocks of its own is left as it is.
func diviPricingItems(inner string) string {
	if strings.ContainsAny(inner, "[]") || strings.Contains(inner, "<ul") || strings.Contains(inner, "<ol") || strings.Contains(inner, "<div") {
		return inner
	}
	var sb strings.Builder
	for _, l := range diviLineRe().Split(inner, -1) {
		l = strings.TrimSpace(l)
		off := strings.HasPrefix(l, "-")
		l = strings.TrimSpace(strings.TrimLeft(l, "+-"))
		switch {
		case l == "":
		case off:
			sb.WriteString("<li><s>" + l + "</s></li>")
		default:
			sb.WriteString("<li>" + l + "</li>")
		}
	}
	if sb.Len() == 0 {
		return ""
	}
	return "<ul>" + sb.String() + "</ul>"
}
