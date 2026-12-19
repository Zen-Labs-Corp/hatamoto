package wpimport

import (
	"slices"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/builder"
	"hatamoto.dev/core/internal/jsonx"
)

func diviTestDoc(t *testing.T, body string, env diviEnv) (*builder.Doc, diviStats) {
	t.Helper()
	root, ok, _ := parseDivi(body)
	if !ok {
		t.Fatal("parse not ok")
	}
	doc, st, reason := diviDoc(root, env)
	if reason != "" {
		t.Fatalf("reason = %q", reason)
	}
	if err := diviCheckDoc(doc); err != nil {
		t.Fatalf("diviCheckDoc: %v", err)
	}
	return doc, st
}

func diviFind(ns []*builder.Node, kind string) []*builder.Node {
	var out []*builder.Node
	for _, n := range ns {
		if n.T == kind {
			out = append(out, n)
		}
		out = append(out, diviFind(n.C, kind)...)
	}
	return out
}

const diviAboutBody = `[et_pb_section background_color="#0f172a" custom_padding="64px||64px|"][et_pb_row][et_pb_column type="1_2"][et_pb_text]
<h2>Our services</h2><p>We build websites.</p>
[/et_pb_text][/et_pb_column][et_pb_column type="1_2"][et_pb_image src="https://old.example.test/hero.jpg" alt="Hero"][/et_pb_image][/et_pb_column][/et_pb_row][et_pb_row][et_pb_column type="4_4"][et_pb_button button_text="Book a call" button_url="/contact/"][/et_pb_button][/et_pb_column][/et_pb_row][/et_pb_section]`

func TestDiviDocAbout(t *testing.T) {
	doc, st := diviTestDoc(t, diviAboutBody, diviEnv{})
	if len(doc.Nodes) != 1 {
		t.Fatalf("nodes = %d", len(doc.Nodes))
	}
	sec := doc.Nodes[0]
	if sec.T != "container" || sec.P["tag"] != "section" || sec.S["base"]["bg"] != "#0f172a" ||
		sec.S["base"]["pt"] != "space-10" || sec.S["base"]["pb"] != "space-10" {
		t.Fatalf("section = %+v %+v", sec.P, sec.S)
	}
	if len(sec.C) != 1 || sec.C[0].T != "container" || sec.C[0].S["base"]["maxw"] != "container" {
		t.Fatalf("the rows are not in a centred box: %s", mustJSON(t, sec.C))
	}
	sec = sec.C[0]
	if len(sec.C) != 2 || sec.C[0].T != "columns" || sec.C[0].P["count"] != 2 || sec.C[1].T != "button" || sec.C[1].P["text"] != "Book a call" {
		t.Fatalf("children = %s", mustJSON(t, sec.C))
	}
	cols := sec.C[0].C
	if len(cols) != 2 || cols[0].C[0].T != "heading" || cols[0].C[0].P["text"] != "Our services" || cols[0].C[0].P["level"] != 2 ||
		cols[0].C[1].T != "richtext" || cols[0].C[1].P["html"] != "<p>We build websites.</p>" ||
		cols[1].C[0].T != "image" || cols[1].C[0].P["alt"] != "Hero" {
		t.Fatalf("columns = %s", mustJSON(t, cols))
	}
	if st.Mapped != 9 || len(st.Dropped) != 0 {
		t.Errorf("stats = %+v", st)
	}
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := jsonx.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestDiviDocUnknownKeepsText(t *testing.T) {
	doc, st := diviTestDoc(t, `[et_pb_section][et_pb_row][et_pb_column type="4_4"][et_pb_team_member name="Ada Example" position="Engineer"]Ada writes the code.[/et_pb_team_member][/et_pb_column][/et_pb_row][/et_pb_section]`, diviEnv{})
	h := diviFind(doc.Nodes, "html")
	if len(h) != 1 {
		t.Fatalf("doc = %s", mustJSON(t, doc))
	}
	s, _ := h[0].P["html"].(string)
	for _, want := range []string{"Ada Example", "Engineer", "Ada writes the code."} {
		if !strings.Contains(s, want) {
			t.Errorf("html %q lacks %q", s, want)
		}
	}
	if len(st.Dropped) != 1 || st.Dropped[0] != "et_pb_team_member" {
		t.Errorf("dropped = %v", st.Dropped)
	}
}

func TestDiviDocEveryModule(t *testing.T) {
	body := `[et_pb_section fullwidth="on"][et_pb_row][et_pb_column type="1_3"][et_pb_blurb title="Fast" image="https://old.example.test/a.jpg"]Quick.[/et_pb_blurb][et_pb_cta title="Hi" button_text="Go" button_url="/go/"]Talk.[/et_pb_cta][/et_pb_column][et_pb_column type="2_3"][et_pb_testimonial author="Cy" job_title="Owner" company_name="Co"]Great.[/et_pb_testimonial][et_pb_accordion][et_pb_accordion_item title="Q1" open="on"]A1[/et_pb_accordion_item][/et_pb_accordion][et_pb_toggle title="T1" open="off"]x[/et_pb_toggle][et_pb_toggle title="T2" open="on"]y[/et_pb_toggle][et_pb_tabs][et_pb_tab title="One"]one[/et_pb_tab][/et_pb_tabs][/et_pb_column][/et_pb_row][et_pb_row][et_pb_column type="4_4"][et_pb_video src="https://www.youtube.com/watch?v=dQw4w9WgXcQ"][/et_pb_video][et_pb_gallery gallery_ids="30,31"][/et_pb_gallery][et_pb_divider][/et_pb_divider][et_pb_number_counter title="Projects" number="120" percent_sign="off"][/et_pb_number_counter][et_pb_code]<b>x</b>[/et_pb_code][et_pb_contact_form title="Contact"][et_pb_contact_field field_id="Name" field_title="Name" field_type="input"][/et_pb_contact_field][/et_pb_contact_form][/et_pb_column][/et_pb_row][/et_pb_section][et_pb_section fullwidth="on"][et_pb_fullwidth_header title="Welcome" subhead="Works" button_one_text="Contact" button_one_url="/c/" button_two_text="Work" button_two_url="/w/"]Built.[/et_pb_fullwidth_header][/et_pb_section]`
	root, _, _ := parseDivi(body)
	var formID string
	var find func(*diviNode)
	find = func(n *diviNode) {
		for _, k := range n.Kids {
			if k.Name == "et_pb_contact_form" {
				formID = diviFormID(k)
			}
			find(k)
		}
	}
	find(root)
	env := diviEnv{
		media: MediaByID([]Media{{ID: "30", URL: "https://old.example.test/g1.jpg", Alt: "One"}, {ID: "31", URL: "https://old.example.test/g2.jpg"}}),
		forms: map[string]string{formRef{Plugin: PluginDivi, ID: formID}.Key(): "contact"},
	}
	doc, st := diviTestDoc(t, body, env)
	for _, kind := range []string{"container", "columns", "heading", "richtext", "image", "button", "quote", "accordion", "accorditem",
		"tabs", "tabpanel", "video", "gallery", "divider", "stat", "html", "buttons", "form"} {
		if len(diviFind(doc.Nodes, kind)) == 0 {
			t.Errorf("no %s node", kind)
		}
	}
	if len(st.Dropped) != 0 || len(st.Forms) != 1 || st.Forms[0] != "contact" {
		t.Errorf("stats = %+v", st)
	}
	cols := diviFind(doc.Nodes, "columns")[0]
	if cols.S["base"]["gtc"] != "1fr 2fr" {
		t.Errorf("gtc = %v", cols.S)
	}
	if accs := diviFind(doc.Nodes, "accordion"); len(accs) != 2 || accs[0].P["single"] != true || accs[1].P["single"] != false {
		t.Errorf("accordions = %s", mustJSON(t, accs))
	}
	if q := diviFind(doc.Nodes, "quote")[0]; q.P["role"] != "Owner, Co" || q.P["cite"] != "Cy" {
		t.Errorf("quote = %v", q.P)
	}
	if s := diviFind(doc.Nodes, "stat")[0]; s.P["value"] != "120" || s.P["label"] != "Projects" || s.P["suffix"] != nil {
		t.Errorf("stat = %v", s.P)
	}
	if got := len(diviFind(doc.Nodes, "gallery")[0].C); got != 2 {
		t.Errorf("gallery images = %d", got)
	}
	// A form that was not imported is dropped.
	_, st2 := diviTestDoc(t, body, diviEnv{})
	if len(st2.Dropped) != 1 || st2.Dropped[0] != "et_pb_contact_form" {
		t.Errorf("dropped = %v", st2.Dropped)
	}
}

func TestDiviDocDeterministic(t *testing.T) {
	var out [2]string
	for i := range out {
		doc, _ := diviTestDoc(t, diviAboutBody, diviEnv{})
		out[i] = mustJSON(t, doc)
	}
	if out[0] != out[1] || !strings.Contains(out[0], `"id":"dv-1"`) || !strings.Contains(out[0], `"id":"dv-2"`) {
		t.Errorf("runs differ or ids missing:\n%s\n%s", out[0], out[1])
	}
}

func TestDiviDocLimits(t *testing.T) {
	root, _, _ := parseDivi(strings.Repeat(`[et_pb_divider]`, 1001))
	if _, _, reason := diviDoc(root, diviEnv{}); reason != "too many nodes" {
		t.Errorf("reason = %q", reason)
	}
	// Nesting past depth 8 becomes one html node.
	deep := "x"
	for range 10 {
		deep = `[et_pb_section]` + deep + `[/et_pb_section]`
	}
	doc, st := diviTestDoc(t, deep, diviEnv{})
	if len(diviFind(doc.Nodes, "html")) != 1 || len(st.Dropped) != 1 {
		t.Errorf("doc = %s stats = %+v", mustJSON(t, doc), st)
	}
	if h := nodeHeight(doc.Nodes[0]); h > builder.MaxDepth {
		t.Errorf("height = %d", h)
	}
	if _, _, reason := diviDoc(&diviNode{}, diviEnv{}); reason != "no content" {
		t.Errorf("empty reason = %q", reason)
	}
}

// diviDocHTML is every html and richtext prop of the doc.
func diviDocHTML(ns []*builder.Node) []string {
	var out []string
	for _, n := range ns {
		if h, ok := n.P["html"].(string); ok && (n.T == "html" || n.T == "richtext") {
			out = append(out, h)
		}
		out = append(out, diviDocHTML(n.C)...)
	}
	return out
}

// diviDocForms is the slug of each form node, in order.
func diviDocForms(ns []*builder.Node) []string {
	var out []string
	for _, n := range ns {
		if s, ok := n.P["slug"].(string); ok && n.T == "form" {
			out = append(out, s)
		}
		out = append(out, diviDocForms(n.C)...)
	}
	return out
}

// TestDiviDocShortcodesInModules: shortcodes inside a module are handled as
// in the body path, not left as literal text in the page doc.
func TestDiviDocShortcodesInModules(t *testing.T) {
	forms := map[string]string{formRef{Plugin: PluginCF7, ID: "5"}.Key(): "contact", formRef{Plugin: PluginCF7, ID: "6"}.Key(): "support"}
	env := diviFixtureEnv(nil, forms)
	body := `[et_pb_section][et_pb_row][et_pb_column type="4_4"]` +
		`[et_pb_text]<p>Write to us</p><p>[contact-form-7 id="5" title="Contact"]</p><p>[dsm_fancy a="1"]Hi[/dsm_fancy] [et_pb_divider/]</p>[/et_pb_text]` +
		`[et_pb_code]<p>[other_plugin x="1"]code[/other_plugin]</p>[/et_pb_code]` +
		`[et_pb_code]<p>Ask us</p>[contact-form-7 id="6" title="Support"]<p>[contact-form-7 id="6"]</p>[/et_pb_code]` +
		`[et_pb_pricing_table title="Plan B"][contact-form-7 id="6"][/et_pb_pricing_table]` +
		`[et_pb_pricing_table title="Plan" ]<p>[unknown_code a="1"]</p>[/et_pb_pricing_table]` +
		`[/et_pb_column][/et_pb_row][/et_pb_section]`
	doc, st := diviTestDoc(t, body, env)
	all := strings.Join(diviDocHTML(doc.Nodes), "\n")
	if !strings.Contains(all, "[form slug=&#34;contact&#34;]") {
		t.Fatalf("form shortcode missing: %s", all)
	}
	if got := diviDocForms(doc.Nodes); !slices.Equal(got, []string{"support", "support", "support"}) {
		t.Errorf("form nodes in code and unknown modules = %v, want 3 x support", got)
	}
	for _, bad := range []string{"contact-form-7", "[form slug=&#34;support", `[form slug="support`, "[dsm_fancy", "[/dsm_fancy", "[et_pb_", "[other_plugin", "[unknown_code"} {
		if strings.Contains(all, bad) {
			t.Fatalf("%q left in %s", bad, all)
		}
	}
	for _, want := range []string{"dsm_fancy", "other_plugin", "unknown_code"} {
		if !slices.Contains(st.Dropped, want) {
			t.Errorf("Dropped = %v, want %s", st.Dropped, want)
		}
	}
}

// TestDiviDocHeaderSubheadParagraphs: plain header text still gets paragraphs
// on a rendered body when a subhead sits in front of it.
func TestDiviDocHeaderSubheadParagraphs(t *testing.T) {
	body := `[et_pb_section][et_pb_fullwidth_header title="Hi" subhead="Sub"]one` + "\n\n" + `two[/et_pb_fullwidth_header][/et_pb_section]`
	doc, _ := diviTestDoc(t, body, diviFixtureEnv(nil, nil))
	if all := strings.Join(diviDocHTML(doc.Nodes), "\n"); !strings.Contains(all, "<p>one</p>") || !strings.Contains(all, "<p>two</p>") {
		t.Errorf("header text = %q", all)
	}
}
