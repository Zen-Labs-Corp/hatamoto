package wpimport

import (
	"testing"
)

// Over the site's address a section's background picture and colour and its
// padding live only in the page's Elementor stylesheet (post-<id>.css): a hero
// section lost its picture and its height. The page stylesheet now gives them,
// as an export file's settings do.
func TestElementorRESTKeepsSectionBackgrounds(t *testing.T) {
	html := `<div class="elementor elementor-68">` +
		`<section class="elementor-section elementor-top-section elementor-element elementor-element-c2e8ae9 elementor-section-boxed" data-id="c2e8ae9" data-element_type="section" data-settings="{&quot;background_background&quot;:&quot;classic&quot;}"><div class="elementor-container"><div class="elementor-column elementor-col-100 elementor-top-column elementor-element elementor-element-d1e2f30" data-id="d1e2f30" data-element_type="column"><div class="elementor-widget-wrap">` +
		`<div class="elementor-element elementor-element-58b7f7d elementor-widget elementor-widget-heading" data-id="58b7f7d" data-element_type="widget" data-widget_type="heading.default"><div class="elementor-widget-container"><h1 class="elementor-heading-title">Come behind the counter</h1></div></div>` +
		`</div></div></div></section>` +
		`<div class="elementor-element elementor-element-5db44fe e-con-boxed e-flex e-con e-parent" data-id="5db44fe" data-element_type="container"><div class="e-con-inner">` +
		`<div class="elementor-element elementor-element-a1b2c3d elementor-widget elementor-widget-heading" data-id="a1b2c3d" data-element_type="widget" data-widget_type="heading.default"><div class="elementor-widget-container"><h2 class="elementor-heading-title">Holiday hours</h2></div></div>` +
		`</div></div></div>`
	css := `.elementor-68 .elementor-element.elementor-element-c2e8ae9:not(.elementor-motion-effects-element-type-background), .elementor-68 .elementor-element.elementor-element-c2e8ae9 > .elementor-motion-effects-container > .elementor-motion-effects-layer{background-image:url("http://old.example.test/wp-content/uploads/2026/12/Hero-Bakery.jpg");background-position:center center;background-size:cover;}` +
		`.elementor-68 .elementor-element.elementor-element-c2e8ae9{transition:background 0.3s, border 0.3s;padding:120px 0px 120px 0px;}` +
		`.elementor-68 .elementor-element.elementor-element-5db44fe:not(.elementor-motion-effects-element-type-background), .elementor-68 .elementor-element.elementor-element-5db44fe > .elementor-motion-effects-container > .elementor-motion-effects-layer{background-color:#2F4A3A;}` +
		`.elementor-68 .elementor-element.elementor-element-5db44fe{--display:flex;padding:40px 24px;}` +
		`@media(max-width:767px){.elementor-68 .elementor-element.elementor-element-c2e8ae9{padding:40px 0px 40px 0px;}}`
	els, err := elementorFromHTML(html)
	if err != nil {
		t.Fatal(err)
	}
	applyElementorCSS(els, css)
	env := layoutEnv{media: func(raw string) string {
		if raw == "http://old.example.test/wp-content/uploads/2026/12/Hero-Bakery.jpg" {
			return "/media/abc/hero-bakery.jpg"
		}
		return ""
	}}
	res := elTestMap(t, els, env)
	if res.Doc == nil || len(res.Doc.Nodes) != 2 {
		t.Fatalf("doc %+v", res.Doc)
	}
	hero := res.Doc.Nodes[0].S["base"]
	if hero["bgimg"] != "/media/abc/hero-bakery.jpg" || hero["bgsize"] != "cover" {
		t.Errorf("hero background %v", hero)
	}
	if hero["pt"] == "" || hero["pt"] != hero["pb"] || hero["pt"] == "0" {
		t.Errorf("hero padding %v", hero)
	}
	row := res.Doc.Nodes[1].S["base"]
	if row["bg"] != "#2f4a3a" || row["pt"] == "" || row["pl"] == "" {
		t.Errorf("container background and padding %v", row)
	}
}

// A padding in another unit, a gradient or a global colour (var()) is left alone.
func TestElementorCSSBoxIgnoresWhatItCannotMap(t *testing.T) {
	set := map[string]any{}
	elCSSBox(set, ";padding:2em 1em;", ";background-image:linear-gradient(#fff,#000);background-color:var( --e-global-color-primary );")
	if set["padding"] != nil || set["background_image"] != nil {
		t.Errorf("settings %v", set)
	}
	kept := map[string]any{"padding": map[string]any{"unit": "px", "top": "10"}, "background_background": "classic", "background_color": "#ffffff"}
	elCSSBox(kept, ";padding:99px;", ";background-color:#000000;")
	if kept["background_color"] != "#ffffff" || setObj(kept, "padding")["top"] != "10" {
		t.Errorf("settings already read were replaced: %v", kept)
	}
}
