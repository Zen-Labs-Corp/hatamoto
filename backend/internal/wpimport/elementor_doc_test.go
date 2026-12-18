package wpimport

import (
	"encoding/json/jsontext"
	"fmt"
	"strconv"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/builder"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/jsonx"
)

const elTestClassic = `[{"id":"a1b2c3d","elType":"section","settings":{"background_background":"classic","background_color":"#0f172a","padding":{"unit":"px","top":"40","right":"40","bottom":"40","left":"40","isLinked":true}},"elements":[{"id":"c0001","elType":"column","settings":{"_column_size":50,"_inline_size":null},"elements":[{"id":"w0001","elType":"widget","widgetType":"heading","settings":{"title":"Our services","header_size":"h2"},"elements":[]},{"id":"w0002","elType":"widget","widgetType":"text-editor","settings":{"editor":"<p>We build quietly reliable websites for local workshops and studios.<\/p>"},"elements":[]}],"isInner":false},{"id":"c0002","elType":"column","settings":{"_column_size":50,"_inline_size":null},"elements":[{"id":"w0003","elType":"widget","widgetType":"image","settings":{"image":{"url":"https:\/\/old.example.test\/wp-content\/uploads\/2025\/01\/workshop.jpg","id":55}},"elements":[]},{"id":"w0004","elType":"widget","widgetType":"button","settings":{"text":"Book a call","link":{"url":"https:\/\/old.example.test\/contact\/"}},"elements":[]}],"isInner":false}],"isInner":false},{"id":"e4f5a6b","elType":"section","settings":[],"elements":[{"id":"c0003","elType":"column","settings":{"_column_size":100,"_inline_size":null},"elements":[{"id":"w0010","elType":"widget","widgetType":"accordion","settings":{"tabs":[{"_id":"t1","tab_title":"Pottery basics","tab_content":"<p>Clay selection and wheel throwing lessons.<\/p>"},{"_id":"t2","tab_title":"Glazing days","tab_content":"<p>Kiln firing schedules explained slowly.<\/p>"}]},"elements":[]},{"id":"w0011","elType":"widget","widgetType":"tabs","settings":{"tabs":[{"_id":"u1","tab_title":"Morning class","tab_content":"<p>Sunrise sessions with herbal tea.<\/p>"},{"_id":"u2","tab_title":"Evening class","tab_content":"<p>Lantern lit sessions after supper.<\/p>"}]},"elements":[]},{"id":"w0012","elType":"widget","widgetType":"icon-list","settings":{"icon_list":[{"_id":"l1","text":"Free parking nearby","selected_icon":{"value":"fas fa-check","library":"fa-solid"}},{"_id":"l2","text":"Wheelchair friendly entrance"}]},"elements":[]},{"id":"w0013","elType":"widget","widgetType":"counter","settings":{"starting_number":0,"ending_number":250,"suffix":"+","title":"Happy potters"},"elements":[]},{"id":"w0014","elType":"widget","widgetType":"testimonial","settings":{"testimonial_content":"The teapot class changed my weekends.","testimonial_name":"Sam Sample","testimonial_job":"Hobbyist"},"elements":[]},{"id":"w0015","elType":"widget","widgetType":"posts","settings":{"posts_per_page":3,"_title":"Latest journal entries"},"elements":[]},{"id":"w0016","elType":"widget","widgetType":"slides","settings":{"slides":[{"_id":"s1","heading":"Spring open studio","description":"Walk in any Saturday morning","button_text":"See dates"}]},"elements":[]},{"id":"w0017","elType":"widget","widgetType":"form","settings":{"form_name":"Studio enquiry","form_fields":[{"_id":"f1","field_type":"text","field_label":"Full name","custom_id":"name","required":"true"},{"_id":"f2","field_type":"email","field_label":"Email address","custom_id":"email","required":"true"},{"_id":"f3","field_type":"textarea","field_label":"Your message","custom_id":"message"}],"button_text":"Send enquiry","email_to":"hello@example.test"},"elements":[]}],"isInner":false}],"isInner":false}]`

const elTestContainers = `[{"id":"k0001","elType":"container","settings":{"flex_direction":"row","background_color":"#ffffff"},"elements":[{"id":"k0002","elType":"container","settings":{"flex_direction":"column"},"elements":[{"id":"x0001","elType":"widget","widgetType":"heading","settings":{"title":"Starter plan","header_size":"h3"},"elements":[]},{"id":"x0002","elType":"widget","widgetType":"text-editor","settings":{"editor":"<p>One monthly workshop slot for beginners.<\/p>"},"elements":[]},{"id":"x0003","elType":"widget","widgetType":"button","settings":{"text":"Choose starter","link":{"url":"#"}},"elements":[]}],"isInner":false},{"id":"k0003","elType":"container","settings":{"flex_direction":"column"},"elements":[{"id":"x0004","elType":"widget","widgetType":"call-to-action","settings":{"title":"Studio pass","description":"Unlimited evenings all season","button":"Join the studio"},"elements":[]},{"id":"x0005","elType":"widget","widgetType":"icon-box","settings":{"title_text":"Bring a friend","description_text":"Second guest pays nothing on Fridays"},"elements":[]},{"id":"x0006","elType":"widget","widgetType":"image-box","settings":{"title_text":"Gift vouchers","description_text":"Wrapped in handmade paper","image":{"url":"https:\/\/old.example.test\/wp-content\/uploads\/2025\/01\/voucher.jpg","id":56}},"elements":[]}],"isInner":false}],"isInner":false},{"id":"k0004","elType":"container","settings":{"flex_direction":"column"},"elements":[{"id":"x0007","elType":"widget","widgetType":"divider","settings":{},"elements":[]},{"id":"x0008","elType":"widget","widgetType":"spacer","settings":{"space":{"unit":"px","size":48}},"elements":[]},{"id":"x0009","elType":"widget","widgetType":"video","settings":{"video_type":"youtube","youtube_url":"https:\/\/www.youtube.com\/watch?v=dQw4w9WgXcQ"},"elements":[]},{"id":"x0010","elType":"widget","widgetType":"image-gallery","settings":{"gallery":[{"id":57,"url":"https:\/\/old.example.test\/wp-content\/uploads\/2025\/01\/shelf-one.jpg"},{"id":58,"url":"https:\/\/old.example.test\/wp-content\/uploads\/2025\/01\/shelf-two.jpg"}]},"elements":[]}],"isInner":false}]`

func elTestLayout(t *testing.T, data string, env layoutEnv) layoutResult {
	t.Helper()
	els, err := parseElementorData(data)
	if err != nil {
		t.Fatal(err)
	}
	return elTestMap(t, els, env)
}

// elTestMap maps els and checks the doc (when any) passes builder.Parse.
func elTestMap(t *testing.T, els []elElement, env layoutEnv) layoutResult {
	t.Helper()
	res := elementorLayout(els, RouteJSON, "101", env)
	if res.Doc != nil {
		raw, err := jsonx.Marshal(res.Doc)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := builder.Parse(raw); err != nil {
			t.Fatalf("builder.Parse: %v", err)
		}
	}
	return res
}

func elTestWalk(nodes []*builder.Node, fn func(n *builder.Node, depth int), depth int) {
	for _, n := range nodes {
		fn(n, depth)
		elTestWalk(n.C, fn, depth+1)
	}
}

func elTestKinds(res layoutResult) []string {
	var out []string
	elTestWalk(res.Doc.Nodes, func(n *builder.Node, _ int) { out = append(out, n.T) }, 1)
	return out
}

func elTestFind(res layoutResult, kind string) []*builder.Node {
	var out []*builder.Node
	elTestWalk(res.Doc.Nodes, func(n *builder.Node, _ int) {
		if n.T == kind {
			out = append(out, n)
		}
	}, 1)
	return out
}

// elTestText is every string prop of the doc, joined.
func elTestText(res layoutResult) string {
	var b strings.Builder
	elTestWalk(res.Doc.Nodes, func(n *builder.Node, _ int) {
		for _, v := range n.P {
			if s, ok := v.(string); ok {
				b.WriteString(s + "\n")
			}
		}
	}, 1)
	return b.String()
}

func TestElementorClassicSection(t *testing.T) {
	res := elTestLayout(t, elTestClassic, layoutEnv{})
	if res.Doc == nil {
		t.Fatalf("no doc: %q", res.Note)
	}
	top := res.Doc.Nodes[0]
	if top.T != "container" || top.P["tag"] != "section" {
		t.Fatalf("first node %s %v", top.T, top.P)
	}
	if top.S["base"]["bg"] != "#0f172a" || top.S["base"]["pt"] != snapSpace(40) {
		t.Errorf("section style %v", top.S)
	}
	// A boxed section with a background keeps it across the window and boxes
	// its content at the site width.
	box := top.C[0]
	if len(top.C) != 1 || box.T != "container" || box.S["base"]["maxw"] != "container" || box.S["base"]["ml"] != "auto" {
		t.Fatalf("section content box %+v", box)
	}
	cols := box.C[0]
	if cols.T != "columns" || fmt.Sprint(cols.P["count"]) != "2" || len(cols.C) != 2 || cols.S["base"]["gtc"] != "1fr 1fr" {
		t.Fatalf("columns %+v", cols)
	}
	for _, c := range cols.C {
		if c.T != "container" {
			t.Errorf("column cell is %s", c.T)
		}
	}
	first := elTestKinds(layoutResult{Doc: &builder.Doc{Nodes: cols.C}})
	want := "container heading richtext container image button"
	if got := strings.Join(first, " "); got != want {
		t.Errorf("cell kinds %q, want %q", got, want)
	}
	for _, k := range []string{"accordion", "tabs", "list", "stat", "quote"} {
		if len(elTestFind(res, k)) != 1 {
			t.Errorf("want one %s node", k)
		}
	}
	if res.Route != RouteJSON || res.Builder != "Elementor" {
		t.Errorf("route/builder %q %q", res.Route, res.Builder)
	}
}

func TestElementorContainers(t *testing.T) {
	res := elTestLayout(t, elTestContainers, layoutEnv{})
	if res.Doc == nil {
		t.Fatalf("no doc: %q", res.Note)
	}
	if first := res.Doc.Nodes[0]; first.T != "columns" || fmt.Sprint(first.P["count"]) != "2" || first.S["base"]["bg"] != "#ffffff" {
		t.Fatalf("row container: %s %v %v", first.T, first.P, first.S)
	}
	kinds := strings.Join(elTestKinds(res), " ")
	for _, k := range []string{"video", "gallery", "divider", "spacer"} {
		if !strings.Contains(kinds, k) {
			t.Errorf("no %s in %s", k, kinds)
		}
	}
	if v := elTestFind(res, "video")[0]; v.P["url"] != "https://www.youtube.com/watch?v=dQw4w9WgXcQ" {
		t.Errorf("video %v", v.P)
	}
	if sp := elTestFind(res, "spacer")[0]; sp.S["base"]["h"] != "48px" {
		t.Errorf("spacer %v", sp.S)
	}
	if len(elTestFind(res, "image")) != 3 { // image-box + two gallery images
		t.Errorf("images: %d", len(elTestFind(res, "image")))
	}
	text := elTestText(res)
	for _, s := range []string{"Studio pass", "Unlimited evenings all season", "Join the studio", "Bring a friend", "Gift vouchers", "Wrapped in handmade paper"} {
		if !strings.Contains(text, s) {
			t.Errorf("text %q lost", s)
		}
	}
	if len(res.Dropped) != 0 {
		t.Errorf("dropped %v", res.Dropped)
	}
	// 3 + 3 widgets in the row, 4 in the last container
	if res.Mapped != 10 {
		t.Errorf("mapped %d", res.Mapped)
	}
}

func TestElementorCounterAndVideoFallback(t *testing.T) {
	els, _ := parseElementorData(`[{"id":"a","elType":"container","settings":[],"elements":[
	 {"id":"b","elType":"widget","widgetType":"counter","settings":{"ending_number":250,"suffix":"+","title":"Happy potters"}},
	 {"id":"c","elType":"widget","widgetType":"video","settings":{"video_type":"hosted","external_url":"https://media.example.test/clip.mp4"}}]}]`)
	res := elTestMap(t, els, layoutEnv{})
	st := elTestFind(res, "stat")
	if len(st) != 1 || st[0].P["value"] != "250" || st[0].P["suffix"] != "+" || st[0].P["label"] != "Happy potters" {
		t.Fatalf("stat %+v", st)
	}
	if len(res.Dropped) != 1 || res.Dropped[0] != "video" || res.Mapped != 1 {
		t.Errorf("dropped %v mapped %d", res.Dropped, res.Mapped)
	}
	if !strings.Contains(elTestText(res), "https://media.example.test/clip.mp4") {
		t.Error("video link lost")
	}
}

func TestElementorStylesAndMedia(t *testing.T) {
	els, _ := parseElementorData(`[{"id":"a","elType":"section","settings":{"background_background":"classic","background_color":"rgba(15, 23, 42, 0.5)",
	 "background_image":{"url":"https://old.example.test/wp-content/uploads/a.jpg"},"padding":{"unit":"px","top":"64","bottom":"13","left":"","right":"0"},"padding_tablet":{"unit":"px","top":"32"},"padding_mobile":{"unit":"px","top":"16"}},
	 "elements":[{"id":"c","elType":"column","settings":[],"elements":[{"id":"w","elType":"widget","widgetType":"heading","settings":{"title":"Hi"}}]}]},
	 {"id":"b","elType":"section","settings":{"background_color":"navy","__globals__":{"background_color":"globals/colors?id=primary"},"background_image":{"url":"https://old.example.test/wp-content/uploads/b.jpg"}},
	 "elements":[{"id":"d","elType":"column","settings":[],"elements":[{"id":"x","elType":"widget","widgetType":"heading","settings":{"title":"Yo"}}]}]}]`)
	env := layoutEnv{media: func(u string) string {
		if strings.HasSuffix(u, "a.jpg") {
			return "/media/a.jpg"
		}
		return "/media/not a path"
	}}
	res := elTestMap(t, els, env)
	a, b := res.Doc.Nodes[0].S, res.Doc.Nodes[1].S
	if a["base"]["bg"] != "#0f172a80" || a["base"]["bgimg"] != "/media/a.jpg" || a["base"]["pt"] != "space-10" || a["base"]["pb"] != "space-3" || a["base"]["pr"] != "space-0" {
		t.Errorf("base style %v", a["base"])
	}
	if _, ok := a["base"]["pl"]; ok {
		t.Errorf("empty padding kept: %v", a["base"])
	}
	if a["md"]["pt"] != "space-7" || a["sm"]["pt"] != "space-4" {
		t.Errorf("responsive padding %v %v", a["md"], a["sm"])
	}
	if b["base"]["bg"] != "primary" || b["base"]["bgimg"] != "" {
		t.Errorf("global colour / bad media: %v", b["base"])
	}
}

func TestElementorUnknownKeepsText(t *testing.T) {
	res := elTestLayout(t, elTestClassic, layoutEnv{})
	if strings.Join(res.Dropped, ",") != "posts loop,slider,form" {
		t.Fatalf("dropped %v", res.Dropped)
	}
	text := elTestText(res)
	for _, s := range []string{"Spring open studio", "Walk in any Saturday morning", "See dates"} {
		if !strings.Contains(text, s) {
			t.Errorf("text %q lost", s)
		}
	}
	for _, n := range elTestFind(res, "richtext") {
		if strings.Contains(n.P["html"].(string), "classic") {
			t.Errorf("style value harvested: %v", n.P["html"])
		}
	}
	if len(elTestFind(res, "form")) != 0 {
		t.Error("form node without a slug")
	}
}

func TestElementorFormSlug(t *testing.T) {
	var asked string
	ok := layoutEnv{formSlug: func(key string) (string, bool) { asked = key; return "studio-enquiry", true }}
	res := elTestLayout(t, elTestClassic, ok)
	forms := elTestFind(res, "form")
	if len(forms) != 1 || forms[0].P["slug"] != "studio-enquiry" || asked != "elementor:101-w0017" {
		t.Fatalf("forms %+v key %q", forms, asked)
	}
	for _, d := range res.Dropped {
		if d == "form" {
			t.Error("imported form listed as dropped")
		}
	}
	res = elTestLayout(t, elTestClassic, layoutEnv{formSlug: func(string) (string, bool) { return "", false }})
	text := elTestText(res)
	for _, s := range []string{"Full name", "Email address", "Your message", "Send enquiry"} {
		if !strings.Contains(text, s) {
			t.Errorf("label %q lost", s)
		}
	}
	found := false
	for _, d := range res.Dropped {
		found = found || d == "form"
	}
	if !found {
		t.Errorf("dropped %v lacks form", res.Dropped)
	}
	// the HTML route keeps the rendered form markup verbatim
	els := []elElement{{ID: "f", ElType: "widget", WidgetType: "form", Settings: map[string]any{"_html": "<p>Rendered form text</p>"}}}
	if r := elTestMap(t, els, layoutEnv{}); !strings.Contains(elTestText(r), "Rendered form text") {
		t.Error("_html form text lost")
	}
}

func TestElementorHTMLRouteText(t *testing.T) {
	els := []elElement{{ID: "p", ElType: "widget", WidgetType: "posts", Settings: map[string]any{"_html": "<div><p>Rendered loop</p></div>", "editor": "ignored"}}}
	env := layoutEnv{rewrite: func(h string) string { return strings.ReplaceAll(h, "Rendered", "Rewritten") }}
	res := elTestMap(t, els, env)
	if text := elTestText(res); !strings.Contains(text, "<div><p>Rewritten loop</p></div>") || strings.Contains(text, "ignored") {
		t.Errorf("text %q", text)
	}
}

func TestElementorBounds(t *testing.T) {
	// 2000 widgets in one section
	widgets := make([]elElement, 2000)
	for i := range widgets {
		widgets[i] = elElement{ID: "w" + strconv.Itoa(i), ElType: "widget", WidgetType: "heading", Settings: map[string]any{"title": "Heading number " + strconv.Itoa(i)}}
	}
	section := elElement{ID: "s", ElType: "section", Elements: []elElement{{ID: "c", ElType: "column", Elements: widgets}}}
	res := elTestMap(t, []elElement{section}, layoutEnv{})
	if res.Doc == nil {
		t.Fatalf("no doc: %q", res.Note)
	}
	if n := res.Doc.Count(); n > builder.MaxNodes {
		t.Errorf("%d nodes", n)
	}
	text := elTestText(res)
	for _, i := range []int{0, 999, 1999} {
		if !strings.Contains(text, "Heading number "+strconv.Itoa(i)+"<") && !strings.Contains(text, "Heading number "+strconv.Itoa(i)+"\n") {
			t.Errorf("text of widget %d lost", i)
		}
	}

	// 20 nested inner sections
	inner := elElement{ID: "deep", ElType: "widget", WidgetType: "text-editor", Settings: map[string]any{"editor": "<p>Deepest words</p>"}}
	for i := 0; i < 20; i++ {
		inner = elElement{ID: "n" + strconv.Itoa(i), ElType: "section", IsInner: true,
			Elements: []elElement{{ID: "k" + strconv.Itoa(i), ElType: "column", Elements: []elElement{inner}}}}
	}
	res = elTestMap(t, []elElement{inner}, layoutEnv{})
	if res.Doc == nil {
		t.Fatalf("no doc: %q", res.Note)
	}
	maxDepth := 0
	elTestWalk(res.Doc.Nodes, func(_ *builder.Node, d int) { maxDepth = max(maxDepth, d) }, 1)
	if maxDepth > builder.MaxDepth || !strings.Contains(elTestText(res), "Deepest words") {
		t.Errorf("depth %d, text kept %v", maxDepth, strings.Contains(elTestText(res), "Deepest words"))
	}

	// columns near the depth limit are stacked, text kept
	inner = elElement{ID: "cc", ElType: "section", Elements: []elElement{
		{ID: "c1", ElType: "column", Elements: []elElement{{ID: "t1", ElType: "widget", WidgetType: "tabs", Settings: map[string]any{"tabs": []any{map[string]any{"tab_title": "One", "tab_content": "<p>First tab text</p>"}}}}}},
		{ID: "c2", ElType: "column", Elements: []elElement{{ID: "t2", ElType: "widget", WidgetType: "heading", Settings: map[string]any{"title": "Second"}}}}}}
	for i := 0; i < 6; i++ {
		inner = elElement{ID: "m" + strconv.Itoa(i), ElType: "container", Elements: []elElement{inner}}
	}
	res = elTestMap(t, []elElement{inner}, layoutEnv{})
	maxDepth = 0
	elTestWalk(res.Doc.Nodes, func(_ *builder.Node, d int) { maxDepth = max(maxDepth, d) }, 1)
	if maxDepth > builder.MaxDepth || !strings.Contains(elTestText(res), "First tab text") || !strings.Contains(elTestText(res), "Second") {
		t.Errorf("near-limit: depth %d text %q", maxDepth, elTestText(res))
	}
}

func TestElementorLongRichTextSplits(t *testing.T) {
	para := "<p>" + strings.Repeat("word ", 1000) + "</p>"
	html := strings.Repeat(para, 60) // ~300 KB
	els := []elElement{{ID: "t", ElType: "widget", WidgetType: "text-editor", Settings: map[string]any{"editor": html}}}
	res := elTestMap(t, els, layoutEnv{})
	if res.Doc == nil {
		t.Fatalf("no doc: %q", res.Note)
	}
	var joined strings.Builder
	for _, n := range elTestFind(res, "richtext") {
		h := n.P["html"].(string)
		if len(h) > layoutMaxRichText || !strings.HasSuffix(h, "</p>") {
			t.Errorf("chunk of %d bytes ends %q", len(h), h[max(0, len(h)-10):])
		}
		joined.WriteString(h)
	}
	if joined.String() != html {
		t.Error("split chunks do not add up to the original")
	}
}

func TestElementorLayoutEmpty(t *testing.T) {
	res := elementorLayout(nil, RouteJSON, "1", layoutEnv{})
	if res.Doc != nil || res.Mapped != 0 {
		t.Errorf("empty tree: %+v", res)
	}
	res = elTestMap(t, []elElement{{ID: "s", ElType: "section", Elements: []elElement{{ID: "c", ElType: "column"}}}}, layoutEnv{})
	if res.Doc != nil {
		t.Error("an empty section made a doc")
	}
}

func TestColumnsGTC(t *testing.T) {
	size := func(v float64) elElement { return elElement{Settings: map[string]any{"_column_size": v}} }
	for _, tc := range []struct {
		cols []elElement
		want string
	}{
		{[]elElement{size(50), size(50)}, "1fr 1fr"},
		{[]elElement{size(33.33), size(33.33), size(33.33)}, "1fr 1fr 1fr"},
		{[]elElement{size(25), size(75)}, "1fr 3fr"},
		{[]elElement{{}, {}}, "1fr 1fr"},
	} {
		if got := columnsGTC(tc.cols); got != tc.want {
			t.Errorf("columnsGTC = %q, want %q", got, tc.want)
		}
	}
}

func TestElMediaRe(t *testing.T) {
	if !elMediaRe().MatchString("/media/a/b.jpg") || elMediaRe().MatchString("https://x.test/a.jpg") || elMediaRe().MatchString("/media/../a.jpg") {
		t.Error("media path pattern")
	}
}

// TestElementorFixtureSectionStyleSurvivesNormalize maps the section of page 101
// in the WXR fixture and checks its background and padding reach the stored doc.
func TestElementorFixtureSectionStyleSurvivesNormalize(t *testing.T) {
	wxr := readElementorFixture(t, "elementor.wxr.xml")
	_, rest, ok := strings.Cut(wxr, "<wp:meta_key><![CDATA[_elementor_data]]></wp:meta_key><wp:meta_value><![CDATA[")
	if !ok {
		t.Fatal("no _elementor_data in fixture")
	}
	data, _, ok := strings.Cut(rest, "]]></wp:meta_value>")
	if !ok {
		t.Fatal("unterminated _elementor_data")
	}
	res := elTestLayout(t, data, layoutEnv{})
	if res.Doc == nil {
		t.Fatalf("no doc: %q", res.Note)
	}
	check := func(stage string, s map[string]map[string]string) {
		t.Helper()
		base := s["base"]
		if base["bg"] != "#0f172a" {
			t.Errorf("%s: bg = %q, S = %v", stage, base["bg"], s)
		}
		for _, k := range []string{"pt", "pr", "pb", "pl"} {
			if base[k] != snapSpace(40) || !strings.HasPrefix(base[k], "space-") {
				t.Errorf("%s: %s = %q, S = %v", stage, k, base[k], s)
			}
		}
	}
	check("mapped", res.Doc.Nodes[0].S)

	raw, err := jsonx.Marshal(map[string]any{"page_doc": res.Doc})
	if err != nil {
		t.Fatal(err)
	}
	out, err := entity.NormalizeAttributes(nil, raw)
	if err != nil {
		t.Fatalf("NormalizeAttributes: %v", err)
	}
	var stored struct {
		PageDoc jsontext.Value `json:"page_doc"`
	}
	if err := jsonx.Unmarshal(out, &stored); err != nil {
		t.Fatal(err)
	}
	doc, err := builder.Parse(stored.PageDoc)
	if err != nil {
		t.Fatalf("builder.Parse(stored): %v", err)
	}
	check("normalized", doc.Nodes[0].S)
	b, _ := jsonx.Marshal(doc.Nodes[0].S)
	t.Logf("section S = %s", b)
}
