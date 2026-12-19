package wpimport

import (
	"html"
	"regexp"
	"strings"
	"sync"

	"hatamoto.dev/core/internal/builder"
)

// Elementor 4 has a new family of elements ("e-heading", "e-flexbox", ...).
// Each setting is wrapped as {"$$type": ..., "value": ...}, and the layout of
// a box sits in its style classes. Elementor's own nested accordion and tabs
// keep the titles in the settings and the contents in child containers.

// elAddressRe matches a setting that is an address and nothing else: a file
// or link of an add-on widget, not words for a visitor.
var elAddressRe = sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(`^(?:https?:)?//\S+$`) })

const maxElUnwrap = 24 // nesting of wrapped values that is followed

func elAtomicType(t string) bool { return strings.HasPrefix(t, "e-") }

// elUnwrap replaces every {"$$type","value"} in v by its value. A rich text
// value holds its string under "content".
func elUnwrap(v any, depth int) any {
	if depth > maxElUnwrap {
		return nil
	}
	switch t := v.(type) {
	case map[string]any:
		if kind, ok := t["$$type"].(string); ok {
			inner := elUnwrap(t["value"], depth+1)
			if m, ok := inner.(map[string]any); ok && strings.HasPrefix(kind, "html") {
				return m["content"]
			}
			return inner
		}
		out := make(map[string]any, len(t))
		for k, x := range t {
			out[k] = elUnwrap(x, depth+1)
		}
		return out
	case []any:
		out := make([]any, len(t))
		for i, x := range t {
			out[i] = elUnwrap(x, depth+1)
		}
		return out
	}
	return v
}

// elAtomicBox is the settings of an Elementor 4 box in those of a container:
// a flexbox is a row unless a style says column, a div block is stacked.
func elAtomicBox(elType string, styles any) map[string]any {
	set := map[string]any{"content_width": "full", "flex_direction": "column"}
	if elType == "e-flexbox" {
		set["flex_direction"] = "row"
	}
	classes, _ := elUnwrap(styles, 0).(map[string]any)
	for _, c := range classes {
		class, _ := c.(map[string]any)
		for _, v := range setList(class, "variants") {
			key, ok := map[string]string{"desktop": "flex_direction", "tablet": "flex_direction_tablet", "mobile": "flex_direction_mobile"}[setStr(setObj(v, "meta"), "breakpoint")]
			if d := setStr(setObj(v, "props"), "flex-direction"); ok && d != "" && setStr(setObj(v, "meta"), "state") == "" {
				set[key] = d
			}
		}
	}
	return set
}

// atomic maps the Elementor 4 widgets that have a native node.
func (m *elMapper) atomic(id string, e elElement) []*builder.Node {
	s := e.Settings
	tag := strings.ToLower(setStr(s, "tag"))
	switch e.WidgetType {
	case "e-heading":
		title := html.UnescapeString(setStr(s, "title"))
		if title == "" {
			return nil
		}
		return m.heading(id, map[string]any{"title": title, "header_size": tag})
	case "e-paragraph":
		if p := setStr(s, "paragraph"); p != "" {
			return m.rich("<p>"+p+"</p>", id)
		}
	case "e-button":
		link := setObj(s, "link")
		to := map[string]any{"url": setStr(link, "destination")} // a popup is no address
		if v, _ := link["isTargetBlank"].(bool); v {
			to["is_external"] = "on"
		}
		return m.button(id, html.UnescapeString(setStr(s, "text")), to)
	case "e-image":
		return m.imageNode(id, map[string]any{"url": setStr(setObj(setObj(s, "image"), "src"), "url")}, setStr(setObj(s, "link"), "destination"))
	}
	return nil
}

// elOverrides is the words a page puts into a component. The component itself
// is an entry of its own that neither source lists.
func elOverrides(s map[string]any) string {
	var b strings.Builder
	for _, o := range setList(setObj(s, "component_instance"), "overrides") {
		t := strings.TrimSpace(setStr(o, "override_value"))
		if t == "" || slugLike(t) || elAddressRe().MatchString(t) {
			continue
		}
		b.WriteString("<p>" + t + "</p>")
	}
	return b.String()
}

// nested maps a nested accordion or tabs: item i of the settings names child i.
func (m *elMapper) nested(id string, e elElement, depth int, list, key, root, item, prop string, maxTitle int) ([]*builder.Node, bool) {
	items := setList(e.Settings, list)
	if !fits(depth, 3) || len(items) == 0 || len(items) != len(e.Elements) {
		return nil, false
	}
	var kids []*builder.Node
	for i, it := range items {
		title := plainText(setStr(it, key))
		iid := m.ids.take("el-", e.Elements[i].ID)
		var content []*builder.Node
		if over(title, maxTitle) {
			content = m.rich("<p>"+html.EscapeString(title)+"</p>", m.sub(iid, "t"))
			title = string([]rune(title)[:maxTitle])
		}
		content = append(content, m.elements(e.Elements[i].Elements, depth+2)...)
		kids = append(kids, m.mk(iid, item, map[string]any{prop: title}, nil, content...))
	}
	return []*builder.Node{m.mk(id, root, nil, nil, kids...)}, true
}
