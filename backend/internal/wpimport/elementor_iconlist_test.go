package wpimport

import (
	"strings"
	"testing"
)

// elIconListDoc is one Elementor icon list widget with the given items (JSON).
func elIconListDoc(items string) string {
	return `[{"id":"s1","elType":"section","settings":{},"elements":[{"id":"c1","elType":"column","settings":{"_column_size":100},"elements":[` +
		`{"id":"w1","elType":"widget","widgetType":"icon-list","settings":{"icon_list":[` + items + `]},"elements":[]}]}]}]`
}

// oldSiteRewrite stands in for the importer's link rewriter: an old-site
// address becomes the page's path with its entity id.
func oldSiteRewrite(h string) string {
	return strings.ReplaceAll(h, `href="https://old.example.test/visit-us/"`, `data-entity-id="0b8e6d3c-1c2a-4f3e-9a55-0d7c2b3e4f50" href="/visit-us/"`)
}

func TestElementorIconListKeepsItemLinks(t *testing.T) {
	doc := elIconListDoc(`{"_id":"a","text":"Call 02 5550 0101","selected_icon":{"value":"fas fa-phone-alt","library":"fa-solid"},"link":{"url":"tel:0255500101"}},` +
		`{"_id":"b","text":"hello@example.test","selected_icon":{"value":"fas fa-envelope","library":"fa-solid"},"link":{"url":"mailto:hello@example.test"}},` +
		`{"_id":"c","text":"Opening hours & parking","selected_icon":{"value":"fas fa-map-marker-alt","library":"fa-solid"},"link":{"url":"https://old.example.test/visit-us/"}},` +
		`{"_id":"d","text":"Ask about group bookings","selected_icon":{"value":"fas fa-arrow-right","library":"fa-solid"},"link":{"url":"https://elsewhere.example.test/","is_external":"on"}},` +
		`{"_id":"e","text":"Closed on Mondays","selected_icon":{"value":"fas fa-clock","library":"fa-solid"}}`)
	res := elTestLayout(t, doc, layoutEnv{rewrite: oldSiteRewrite})
	if res.Doc == nil {
		t.Fatalf("no doc: %q", res.Note)
	}
	if n := elTestFind(res, "list"); len(n) != 0 {
		t.Fatalf("a list node cannot hold links: %v", n[0].P)
	}
	rich := elTestFind(res, "richtext")
	if len(rich) != 1 {
		t.Fatalf("want one rich text list, got %d: %v", len(rich), elTestKinds(res))
	}
	h, _ := rich[0].P["html"].(string)
	for _, want := range []string{
		`<ul>`,
		`<li><a href="tel:0255500101">Call 02 5550 0101</a></li>`,
		`<li><a href="mailto:hello@example.test">hello@example.test</a></li>`,
		`<li><a data-entity-id="0b8e6d3c-1c2a-4f3e-9a55-0d7c2b3e4f50" href="/visit-us/">Opening hours &amp; parking</a></li>`,
		`<li><a href="https://elsewhere.example.test/" target="_blank" rel="noopener">Ask about group bookings</a></li>`,
		`<li>Closed on Mondays</li>`,
	} {
		if !strings.Contains(h, want) {
			t.Errorf("rich text lacks %s:\n%s", want, h)
		}
	}
	if !strings.Contains(res.Note, "1 icon list(s) show plain bullets") {
		t.Errorf("note %q does not say the icons are shown as bullets", res.Note)
	}
}

func TestElementorIconListKeepsItsIcon(t *testing.T) {
	cases := []struct {
		name, items, icon string
		note              bool
	}{
		{"every item a check", `{"text":"Forty minutes","selected_icon":{"value":"fas fa-check","library":"fa-solid"}},{"text":"Coffee included","selected_icon":{"value":"fas fa-check","library":"fa-solid"}}`, "check", false},
		{"arrows of two kinds that look alike", `{"text":"One","selected_icon":{"value":"fas fa-angle-right"}},{"text":"Two","selected_icon":{"value":"fas fa-chevron-right"}}`, "chevron-right", false},
		{"Elementor before 2.6", `{"text":"Old one","icon":"fa fa-envelope"},{"text":"Old two","icon":"fa fa-envelope"}`, "mail", false},
		{"no icons at all", `{"text":"Plain one"},{"text":"Plain two"}`, "", false},
		{"different icons", `{"text":"Phone","selected_icon":{"value":"fas fa-phone"}},{"text":"Mail","selected_icon":{"value":"fas fa-envelope"}}`, "", true},
		{"an icon with no match", `{"text":"Star one","selected_icon":{"value":"fas fa-star"}},{"text":"Star two","selected_icon":{"value":"fas fa-star"}}`, "", true},
		{"an uploaded svg", `{"text":"Own icon","selected_icon":{"value":{"url":"https://old.example.test/wp-content/uploads/i.svg","id":9},"library":"svg"}}`, "", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			res := elTestLayout(t, elIconListDoc(c.items), layoutEnv{})
			lists := elTestFind(res, "list")
			if len(lists) != 1 {
				t.Fatalf("want one list node: %v", elTestKinds(res))
			}
			if got, _ := lists[0].P["icon"].(string); got != c.icon {
				t.Errorf("icon = %q, want %q", got, c.icon)
			}
			if got := strings.Contains(res.Note, "plain bullets"); got != c.note {
				t.Errorf("note %q, want a bullets note: %v", res.Note, c.note)
			}
		})
	}
}

// Over the site's address the list is read from the rendered page: the links
// sit on <a> inside each item and the icon is an inline svg named by class.
func TestElementorRenderedIconListKeepsLinksAndIcon(t *testing.T) {
	svg := func(name string) string {
		return `<span class="elementor-icon-list-icon"><svg aria-hidden="true" class="e-font-icon-svg e-fas-` + name + `" viewBox="0 0 512 512"><path d="M0 0"></path></svg></span>`
	}
	linked := `<ul class="elementor-icon-list-items">` +
		`<li class="elementor-icon-list-item"><a href="tel:0255500101">` + svg("phone-alt") + `<span class="elementor-icon-list-text">Call 02 5550 0101</span></a></li>` +
		`<li class="elementor-icon-list-item"><a href="https://old.example.test/visit-us/">` + svg("map-marker-alt") + `<span class="elementor-icon-list-text">Opening hours</span></a></li>` +
		`</ul>`
	els, err := elementorFromHTML(elRESTWidget("icon-list", linked))
	if err != nil {
		t.Fatal(err)
	}
	res := elementorLayout(els, RouteHTML, "7", layoutEnv{rewrite: oldSiteRewrite})
	rich := elTestFind(res, "richtext")
	if res.Doc == nil || len(rich) != 1 {
		t.Fatalf("want one rich text list: %+v", res)
	}
	h, _ := rich[0].P["html"].(string)
	for _, want := range []string{`<a href="tel:0255500101">Call 02 5550 0101</a>`, `href="/visit-us/">Opening hours</a>`} {
		if !strings.Contains(h, want) {
			t.Errorf("rich text lacks %s:\n%s", want, h)
		}
	}

	checks := `<ul class="elementor-icon-list-items">` +
		`<li class="elementor-icon-list-item">` + svg("check") + `<span class="elementor-icon-list-text">First Saturday</span></li>` +
		`<li class="elementor-icon-list-item"><span class="elementor-icon-list-icon"><i aria-hidden="true" class="fas fa-check"></i></span><span class="elementor-icon-list-text">Free, no booking</span></li>` +
		`</ul>`
	els, err = elementorFromHTML(elRESTWidget("icon-list", checks))
	if err != nil {
		t.Fatal(err)
	}
	res = elementorLayout(els, RouteHTML, "7", layoutEnv{})
	lists := elTestFind(res, "list")
	if res.Doc == nil || len(lists) != 1 {
		t.Fatalf("want one list node: %+v", res)
	}
	if lists[0].P["icon"] != "check" || lists[0].P["items"] != "First Saturday\nFree, no booking" {
		t.Errorf("list %v", lists[0].P)
	}
}
