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
