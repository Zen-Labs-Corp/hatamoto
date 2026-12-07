package wpimport

import (
	"strings"
	"testing"
)

// elRESTWidget wraps inner as one rendered widget of the given type inside a section.
func elRESTWidget(typ, inner string) string {
	return `<div class="elementor-section elementor-top-section" data-id="s1"><div class="elementor-container"><div class="elementor-column elementor-col-100" data-id="c1"><div class="elementor-widget-wrap">` +
		`<div class="elementor-element elementor-widget elementor-widget-` + typ + `" data-id="w1" data-widget_type="` + typ + `.default"><div class="elementor-widget-container">` +
		inner + `</div></div></div></div></div></div>`
}

// elRESTText maps rendered HTML through the REST route and returns the doc text.
func elRESTText(t *testing.T, html string) string {
	t.Helper()
	els, err := elementorFromHTML(html)
	if err != nil {
		t.Fatal(err)
	}
	res := elementorLayout(els, RouteHTML, "7", layoutEnv{})
	if res.Doc == nil {
		t.Fatal("no doc")
	}
	return elTestText(res)
}

func TestElementorHTMLRouteKeepsUnparsedWidgets(t *testing.T) {
	cases := map[string]struct {
		typ, inner string
		want       []string
	}{
		"tabs": {"tabs", `<div class="elementor-tabs"><div class="elementor-tabs-wrapper">` +
			`<div class="elementor-tab-title elementor-tab-desktop-title">Morning class</div>` +
			`<div class="elementor-tab-title elementor-tab-desktop-title">Evening class</div></div>` +
			`<div class="elementor-tabs-content-wrapper">` +
			`<div class="elementor-tab-title elementor-tab-mobile-title">Morning class</div><div class="elementor-tab-content"><p>Sunrise sessions</p></div>` +
			`<div class="elementor-tab-title elementor-tab-mobile-title">Evening class</div><div class="elementor-tab-content"><p>Lantern sessions</p></div>` +
			`</div></div>`, []string{"Morning class", "Evening class", "Sunrise sessions", "Lantern sessions"}},
		"heading p":      {"heading", `<p class="elementor-heading-title elementor-size-default">Quiet heading</p>`, []string{"Quiet heading"}},
		"heading div":    {"heading", `<div class="elementor-heading-title">Div heading</div>`, []string{"Div heading"}},
		"heading span":   {"heading", `<span class="elementor-heading-title">Span heading</span>`, []string{"Span heading"}},
		"icon-box":       {"icon-box", `<div class="elementor-icon-box-wrapper"><div class="elementor-icon-box-content"><h3 class="elementor-icon-box-title">Bring a friend</h3><p class="elementor-icon-box-description">Second guest free</p></div></div>`, []string{"Bring a friend", "Second guest free"}},
		"image-box":      {"image-box", `<div class="elementor-image-box-wrapper"><div class="elementor-image-box-content"><h3 class="elementor-image-box-title">Gift vouchers</h3><p class="elementor-image-box-description">Handmade paper</p></div></div>`, []string{"Gift vouchers", "Handmade paper"}},
		"call-to-action": {"call-to-action", `<div class="elementor-cta"><div class="elementor-cta__content"><div class="elementor-cta__title">Studio pass</div><div class="elementor-cta__button-wrapper"><a class="elementor-cta__button" href="/join/">Join the studio</a></div></div></div>`, []string{"Studio pass", "Join the studio"}},
		"image-gallery":  {"image-gallery", `<div class="gallery"><figure class="gallery-item"><div class="gallery-icon"><a href="/a.jpg"><img src="/a.jpg" alt="Shelf one photo"></a></div></figure></div>`, []string{"Shelf one photo"}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			text := elRESTText(t, elRESTWidget(c.typ, c.inner))
			for _, w := range c.want {
				if !strings.Contains(text, w) {
					t.Errorf("%q lost: %q", w, text)
				}
			}
		})
	}
}

func TestElementorHTMLRouteTabsPairing(t *testing.T) {
	inner := `<div class="elementor-tabs"><div class="elementor-tabs-wrapper">` +
		`<div class="elementor-tab-title elementor-tab-desktop-title">One</div><div class="elementor-tab-title elementor-tab-desktop-title">Two</div></div>` +
		`<div class="elementor-tabs-content-wrapper">` +
		`<div class="elementor-tab-title elementor-tab-mobile-title">One</div><div class="elementor-tab-content"><p>Body one</p></div>` +
		`<div class="elementor-tab-title elementor-tab-mobile-title">Two</div><div class="elementor-tab-content"><p>Body two</p></div></div></div>`
	els, err := elementorFromHTML(elRESTWidget("tabs", inner))
	if err != nil {
		t.Fatal(err)
	}
	res := elementorLayout(els, RouteHTML, "7", layoutEnv{})
	if len(res.Dropped) != 0 || len(elTestFind(res, "tabpanel")) != 2 {
		t.Fatalf("dropped %v, panels %d", res.Dropped, len(elTestFind(res, "tabpanel")))
	}
}

func TestElementorNestedWidgetKeepsChildContent(t *testing.T) {
	data := `[{"id":"a1","elType":"container","settings":{},"elements":[{"id":"n1","elType":"widget","widgetType":"nested-tabs","settings":{"tabs":[{"_id":"t1","tab_title":"First tab"},{"_id":"t2","tab_title":"Second tab"}]},"elements":[` +
		`{"id":"p1","elType":"container","settings":{},"elements":[{"id":"h1","elType":"widget","widgetType":"heading","settings":{"title":"Panel one heading","header_size":"h3"},"elements":[]},{"id":"b1","elType":"widget","widgetType":"button","settings":{"text":"Panel one button"},"elements":[]}]},` +
		`{"id":"p2","elType":"container","settings":{},"elements":[{"id":"x1","elType":"widget","widgetType":"text-editor","settings":{"editor":"<p>Panel two prose</p>"},"elements":[]}]}]}]}]`
	res := elTestLayout(t, data, layoutEnv{})
	text := elTestText(res)
	for _, w := range []string{"First tab", "Second tab", "Panel one heading", "Panel one button", "Panel two prose"} {
		if !strings.Contains(text, w) {
			t.Errorf("%q lost: %q", w, text)
		}
	}
}

func TestElementorDataNeedsBuilderEditMode(t *testing.T) {
	data := `[{"id":"a1","elType":"container","settings":{},"elements":[{"id":"h1","elType":"widget","widgetType":"heading","settings":{"title":"Old layout"},"elements":[]}]}]`
	it := &Item{ID: "7", Type: "page", Content: "<p>Rewritten in the block editor</p>", Meta: map[string]string{elementorDataKey: data}}
	if _, ok := buildLayout(it, nil, layoutEnv{}); ok {
		t.Error("stale _elementor_data used without _elementor_edit_mode")
	}
	it.Meta[elementorEditModeKey] = "builder"
	if res, ok := buildLayout(it, nil, layoutEnv{}); !ok || res.Route != RouteJSON {
		t.Errorf("builder page not read: ok=%v route=%q", ok, res.Route)
	}
	if got := len(elementorForms([]Item{*it})); got != 0 {
		t.Fatalf("forms %d", got)
	}
	form := `[{"id":"a1","elType":"widget","widgetType":"form","settings":{"form_name":"Enquiry","form_fields":[{"field_type":"text","field_label":"Name","custom_id":"name"}]},"elements":[]}]`
	stale := Item{ID: "8", Title: "Old", Meta: map[string]string{elementorDataKey: form}}
	built := Item{ID: "9", Title: "New", Meta: map[string]string{elementorDataKey: form, elementorEditModeKey: "builder"}}
	if forms := elementorForms([]Item{stale, built}); len(forms) != 1 || forms[0].ID != "9-a1" {
		t.Errorf("forms %+v", forms)
	}
}

func TestElementorUnknownHarvestSkipsSettingsEnums(t *testing.T) {
	data := `[{"id":"a1","elType":"container","settings":{},"elements":[` +
		`{"id":"p1","elType":"widget","widgetType":"posts","settings":{"classic_meta_data":["author","date"],"posts_orderby":"date","posts_order":"desc","classic_masonry":"yes","classic_thumbnail":"top","pagination_prev_label":"Previous page","pagination_next_label":"Next page","nav_menu":"main-menu","classic_read_more_text":"Read the story"},"elements":[]},` +
		`{"id":"s1","elType":"widget","widgetType":"slides","settings":{"autoplay":"yes","infinite":"yes","navigation":"both","transition":"slide","slides":[{"_id":"x","heading":"Spring open studio","description":"Walk in any Saturday morning","button_text":"See dates","background_position":"center","content_animation":"fadeInUp"}]},"elements":[]},` +
		`{"id":"f1","elType":"widget","widgetType":"flip-box","settings":{"title_text_a":"Beginners","description_text_a":"Six-week course, no experience needed","title_text_b":"Advanced","description_text_b":"Bring your own wheel","button_text":"Learn more"},"elements":[]},` +
		`{"id":"t1","elType":"widget","widgetType":"tabs","settings":{"tab_title":"overview","button_text":"enroll","heading":"menu"},"elements":[]},` +
		`{"id":"f2","elType":"widget","widgetType":"author-box","settings":{"author_bio":"Potter since 1999","footer_additional_info":"Cancel any time","address":"12 Kiln Road"},"elements":[]}]}]`
	text := elTestText(elTestLayout(t, data, layoutEnv{}))
	for _, bad := range []string{">yes<", ">desc<", ">date<", ">top<", ">author<", ">both<", ">main-menu<", ">slide<"} {
		if strings.Contains(text, bad) {
			t.Errorf("setting value leaked %q: %q", bad, text)
		}
	}
	for _, want := range []string{"Previous page", "Next page", "Read the story", "Spring open studio", "Walk in any Saturday morning", "See dates",
		"Beginners", "Six-week course, no experience needed", "Advanced", "Bring your own wheel", "Learn more", "Potter since 1999", "Cancel any time", "12 Kiln Road"} {
		if !strings.Contains(text, want) {
			t.Errorf("text %q lost: %q", want, text)
		}
	}
}

func TestElementorMediaOnlyForWPContent(t *testing.T) {
	var asked []string
	env := layoutEnv{media: func(raw string) string {
		asked = append(asked, raw)
		return "/media/abc/pic.jpg"
	}}
	data := `[{"id":"a1","elType":"container","settings":{"background_background":"classic","background_image":{"url":"https://cdn.example.test/bg/hero.jpg"}},"elements":[` +
		`{"id":"i1","elType":"widget","widgetType":"image","settings":{"image":{"url":"https://cdn.example.test/img/hero.jpg"}},"elements":[]},` +
		`{"id":"i2","elType":"widget","widgetType":"image","settings":{"image":{"url":"https://old.example.test/wp-content/uploads/2025/01/pic.jpg"}},"elements":[]}]}]`
	res := elTestLayout(t, data, env)
	if len(asked) != 1 || !strings.Contains(asked[0], "/wp-content/") {
		t.Errorf("media asked for %v", asked)
	}
	var srcs []string
	for _, n := range elTestFind(res, "image") {
		srcs = append(srcs, n.P["src"].(string))
	}
	if strings.Join(srcs, " ") != "https://cdn.example.test/img/hero.jpg /media/abc/pic.jpg" {
		t.Errorf("srcs %v", srcs)
	}
}

func TestElementorUnresolvedMediaIsLeftOut(t *testing.T) {
	data := `[{"id":"a1","elType":"container","settings":{},"elements":[` +
		`{"id":"i1","elType":"widget","widgetType":"image","settings":{"image":{"url":"https://old.example.test/wp-content/uploads/2025/01/gone.jpg"}},"elements":[]},` +
		`{"id":"h1","elType":"widget","widgetType":"heading","settings":{"title":"Still here"},"elements":[]}]}]`
	res := elTestLayout(t, data, layoutEnv{media: func(string) string { return "" }})
	if n := len(elTestFind(res, "image")); n != 0 {
		t.Errorf("%d image node(s) kept", n)
	}
	if strings.Contains(elTestText(res), "old.example.test") {
		t.Errorf("old URL kept: %q", elTestText(res))
	}
	if !strings.Contains(res.Note, "1 image(s) not imported") {
		t.Errorf("note %q", res.Note)
	}
}

func TestElementorUnresolvedBackgroundIsCounted(t *testing.T) {
	data := `[{"id":"a1","elType":"container","settings":{"background_background":"classic","background_image":{"url":"https://old.example.test/wp-content/uploads/2025/01/bg.jpg"}},"elements":[` +
		`{"id":"h1","elType":"widget","widgetType":"heading","settings":{"title":"Still here"},"elements":[]}]}]`
	res := elTestLayout(t, data, layoutEnv{media: func(string) string { return "" }})
	if !strings.Contains(res.Note, "1 image(s) not imported") {
		t.Errorf("note %q", res.Note)
	}
}

func TestDetectElementorContainerMarker(t *testing.T) {
	for in, want := range map[string]bool{
		`<p>Book an e-consultation or sign the e-contract</p>`:  false,
		`<p>we love e-con tent</p>`:                             false,
		`<p>Support for single-parent families, e-con-full</p>`: false,
		`<div class="e-parent">x</div>`:                         true,
		`<div class="x e-con-full">x</div>`:                     true,
		`<div class="e-con e-parent" data-id="1">x</div>`:       true,
		`<div class="foo e-con">x</div>`:                        true,
		`<div class='e-con'>x</div>`:                            true,
		`<div class="e-con-boxed">x</div>`:                      true,
	} {
		got := false
		for _, b := range DetectBuilders(in) {
			got = got || b == "Elementor"
		}
		if got != want {
			t.Errorf("%q: Elementor=%v, want %v", in, got, want)
		}
	}
}

func TestElementorCardDescriptionKeepsMarkup(t *testing.T) {
	data := `[{"id":"a1","elType":"container","settings":{},"elements":[` +
		`{"id":"b1","elType":"widget","widgetType":"icon-box","settings":{"title_text":"Visit","description_text":"Open <strong>daily</strong><br>Tea & cake"},"elements":[]},` +
		`{"id":"b2","elType":"widget","widgetType":"image-box","settings":{"title_text":"Plain","description_text":"Fish & chips"},"elements":[]}]}]`
	text := elTestText(elTestLayout(t, data, layoutEnv{}))
	if !strings.Contains(text, "Open <strong>daily</strong><br>Tea") || strings.Contains(text, "&lt;") {
		t.Errorf("markup escaped: %q", text)
	}
	if !strings.Contains(text, "<p>Fish &amp; chips</p>") {
		t.Errorf("plain description: %q", text)
	}
}
