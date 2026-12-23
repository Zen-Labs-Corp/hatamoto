package wpimport

import (
	"maps"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/builder"
)

func elTestDisplay(n *builder.Node) map[string]string {
	out := map[string]string{}
	for bp, s := range n.S {
		if v, ok := s["display"]; ok {
			out[bp] = v
		}
	}
	return out
}

func elTestFindText(nodes []*builder.Node, text string) *builder.Node {
	var found *builder.Node
	elTestWalk(nodes, func(n *builder.Node, _ int) {
		if n.P["text"] == text || strings.Contains(elString(n.P["html"]), text) {
			found = n
		}
	}, 1)
	return found
}

func elString(v any) string { s, _ := v.(string); return s }

// A page that keeps one heading for desktops and another for phones, and an
// old notice hidden everywhere, as Elementor's Responsive settings store it.
func TestElementorHiddenOnDevices(t *testing.T) {
	widget := func(id, title, hide string) string {
		return `{"id":"` + id + `","elType":"widget","widgetType":"heading","settings":{"title":"` + title + `"` + hide + `},"elements":[]}`
	}
	res := elTestLayout(t, `[{"id":"k1","elType":"container","settings":{},"elements":[`+
		widget("h1", "Wide", `,"hide_tablet":"hidden-tablet","hide_mobile":"hidden-mobile"`)+`,`+
		widget("h2", "Narrow", `,"hide_desktop":"hidden-desktop","hide_laptop":"hidden-laptop"`)+`,`+
		widget("h3", "Not on phones", `,"hide_mobile":"hidden-mobile"`)+`,`+
		widget("h4", "Old notice", `,"hide_desktop":"hidden-desktop","hide_tablet":"hidden-tablet","hide_mobile":"hidden-mobile"`)+`,`+
		widget("h5", "Always", `,"hide_mobile":""`)+`]},`+
		`{"id":"k2","elType":"container","settings":{"hide_desktop":"hidden-desktop"},"elements":[`+widget("h6", "In a phone banner", "")+`]},`+
		`{"id":"k3","elType":"container","settings":{"flex_direction":"row"},"elements":[`+
		`{"id":"k4","elType":"container","settings":{"hide_mobile":"hidden-mobile"},"elements":[`+widget("h7", "Left", "")+`]},`+
		`{"id":"k5","elType":"container","settings":{},"elements":[`+widget("h8", "Right", "")+`]}]}]`, layoutEnv{})
	for text, want := range map[string]map[string]string{
		"Wide": {"md": "none"}, "Narrow": {"base": "none", "md": "block"}, "Not on phones": {"sm": "none"}, "Always": {},
	} {
		if n := elTestFindText(res.Doc.Nodes, text); n == nil || !maps.Equal(elTestDisplay(n), want) {
			t.Errorf("%q: display %v, want %v", text, n, want)
		}
	}
	if elTestFindText(res.Doc.Nodes, "Old notice") != nil {
		t.Error("a widget hidden on every device is on the page")
	}
	// Wide, Narrow, Not on phones, the phone banner (not its heading) and the
	// left column; the dropped notice and "Always" do not count.
	if res.DeviceOnly != 5 {
		t.Errorf("DeviceOnly = %d, want 5", res.DeviceOnly)
	}
	if got := elTestDisplay(res.Doc.Nodes[1]); got["base"] != "none" || got["md"] != "flex" {
		t.Errorf("phone banner = %v", got)
	}
	cols := res.Doc.Nodes[2]
	if cols.T != "columns" {
		cols = cols.C[0]
	}
	if got := elTestDisplay(cols.C[0]); got["sm"] != "none" {
		t.Errorf("column hidden on phones = %v", got)
	}
}

// A desktop copy and a phone copy of one heading: the page keeps both, each
// hidden on the other device, and is listed under Device-only rows.
func TestElementorDeviceCopiesReported(t *testing.T) {
	page := func(body string) *Item {
		return &Item{ID: "9", Type: "page", Title: "Home", Link: "https://example.test/",
			Content: `<div class="elementor elementor-9" data-elementor-type="wp-page"><div class="elementor-element elementor-element-a1 e-con" data-element_type="container" data-id="a1">` + body + `</div></div>`}
	}
	heading := func(id, hidden, text string) string {
		return `<div class="elementor-element elementor-element-` + id + ` ` + hidden + ` elementor-widget elementor-widget-heading" data-id="` + id + `" data-element_type="widget" data-widget_type="heading.default"><h2 class="elementor-heading-title">` + text + `</h2></div>`
	}
	r := &Runner{res: &Result{}}
	it := page(heading("b1", "elementor-hidden-mobile", "Fast, local service") + heading("b2", "elementor-hidden-desktop elementor-hidden-tablet", "Fast, local service"))
	res, ok := buildLayout(it, []string{"Elementor"}, layoutEnv{})
	if !ok || res.Doc == nil || res.DeviceOnly != 2 {
		t.Fatalf("layout ok=%v doc=%v DeviceOnly=%d, want 2", ok, res.Doc != nil, res.DeviceOnly)
	}
	r.recordDeviceRows(it, Converted{DeviceRows: res.DeviceOnly})
	if d := r.res.DeviceRows; d == nil || len(d.Pages) != 1 || d.Pages[0].Path != "/" || d.Pages[0].Rows != 2 {
		t.Errorf("device rows = %+v", d)
	}

	plain, ok := buildLayout(page(heading("b3", "", "Everywhere")), []string{"Elementor"}, layoutEnv{})
	if !ok || plain.Doc == nil || plain.DeviceOnly != 0 {
		t.Errorf("plain page: ok=%v doc=%v DeviceOnly=%d", ok, plain.Doc != nil, plain.DeviceOnly)
	}
}

func TestElementorHiddenClassesInHTML(t *testing.T) {
	els, err := elementorFromHTML(`<div class="elementor elementor-9" data-elementor-type="wp-page"><div class="elementor-element elementor-element-a1 e-con" data-element_type="container" data-id="a1">` +
		`<div class="elementor-element elementor-element-b1 elementor-hidden-mobile elementor-widget elementor-widget-heading" data-id="b1" data-element_type="widget" data-widget_type="heading.default"><h2 class="elementor-heading-title">Wide</h2></div>` +
		`<div class="elementor-element elementor-element-b2 elementor-hidden-desktop elementor-hidden-tablet elementor-hidden-mobile elementor-widget elementor-widget-heading" data-id="b2" data-element_type="widget" data-widget_type="heading.default"><h2 class="elementor-heading-title">Gone</h2></div></div></div>`)
	if err != nil {
		t.Fatal(err)
	}
	res := elTestMap(t, els, layoutEnv{})
	if n := elTestFindText(res.Doc.Nodes, "Wide"); n == nil || elTestDisplay(n)["sm"] != "none" {
		t.Errorf("Wide = %+v", n)
	}
	if elTestFindText(res.Doc.Nodes, "Gone") != nil {
		t.Error("a widget hidden on every device is on the page")
	}
}

// On phones Elementor gives every container the full width and lets rows wrap.
func TestElementorRowsOnPhones(t *testing.T) {
	const box = `{"id":"%","elType":"container","settings":{},"elements":[{"id":"w%","elType":"widget","widgetType":"heading","settings":{"title":"T%"},"elements":[]}]}`
	const w = `{"id":"%","elType":"widget","widgetType":"heading","settings":{"title":"T%"},"elements":[]}`
	row := func(settings string, kids ...string) map[string]map[string]string {
		for i := range kids {
			kids[i] = strings.ReplaceAll(kids[i], "%", string(rune('a'+i)))
		}
		res := elTestLayout(t, `[{"id":"r1","elType":"container","settings":{"content_width":"full","flex_direction":"row"`+settings+`},"elements":[`+strings.Join(kids, ",")+`]}]`, layoutEnv{})
		return res.Doc.Nodes[0].S
	}
	if s := row("", box, w); s["sm"]["dir"] != "column" {
		t.Errorf("a box beside a widget = %v, want stacked on phones", s)
	}
	if s := row("", w, w); s["sm"]["wrap"] != "wrap" || s["sm"]["dir"] != "" {
		t.Errorf("widgets in a row = %v, want them to wrap on phones", s)
	}
	if s := row(`,"flex_direction_mobile":"column-reverse"`, w, w); s["sm"]["dir"] != "column-reverse" {
		t.Errorf("the owner's phone direction = %v", s)
	}
	if s := row(`,"flex_wrap_mobile":"nowrap"`, w, w); s["sm"]["wrap"] != "" {
		t.Errorf("kept on one line by the owner = %v", s)
	}
}

func TestElementorImagesInARowShrink(t *testing.T) {
	const img = `{"id":"%","elType":"widget","widgetType":"image","settings":{"image":{"url":"https://cdn.example.test/%.png"}},"elements":[]}`
	res := elTestLayout(t, `[{"id":"r1","elType":"container","settings":{"content_width":"full","flex_direction":"row","flex_wrap_mobile":"nowrap"},"elements":[`+strings.ReplaceAll(img, "%", "a")+`,`+strings.ReplaceAll(img, "%", "b")+`]}]`, layoutEnv{})
	for _, n := range res.Doc.Nodes[0].C {
		if n.T != "image" || n.S["base"]["minw"] != "0" {
			t.Errorf("image = %+v, want it to shrink with the row", n)
		}
	}
}
