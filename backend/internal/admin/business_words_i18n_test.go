package admin

import (
	"net/url"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/admin/schemaform"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/i18n/i18ntest"
)

// wordsCards returns the default (en) card and the nl card of the Business tab
// of a site whose default card has an opening hours row, so the row preview
// falls back to "Item 1".
func wordsCards(t *testing.T, pseudo bool) (en, nl string) {
	t.Helper()
	g, site := businessRig(t, pseudo)
	site.cfg.BusinessProfile = []byte(`{"hours_note":"Mon to Fri","office":true,"sameas":["https://example.test/profile"],"opening_hours":[{"opens":"09:00","closes":"17:00"}]}`)
	rec := g.do("GET", "/admin/settings/locales/business", "owner-token", nil, nil)
	if rec.Code != 200 {
		t.Fatalf("status %d", rec.Code)
	}
	_, rest, _ := strings.Cut(rec.Body.String(), `id="locale-en"`)
	en, rest, _ = strings.Cut(rest, `id="locale-nl"`)
	nl, _, _ = strings.Cut(rest, `id="locale-fr"`)
	return en, nl
}

func TestBusinessWordsFollowUserLanguage(t *testing.T) {
	t.Parallel()
	P := i18ntest.Pseudo
	const path = "/admin/settings/locales/business"

	en, nl := wordsCards(t, true)
	w := func(card string, parts ...string) { t.Helper(); wantRaw(t, card, parts...) }
	choice := i18n.A("choice", P("Not stated"))
	w(en, `<h3 class="hm-sf-group">`, escaped("Organisation"), `</h3>`)
	w(en, `<h3 class="hm-sf-group">`, escaped("Expertise & amenities"), `</h3>`)
	w(en, escaped("Add {name}", i18n.A("name", P("contact point"))), `</button>`)
	w(en, `<option value="yes">`, escaped("Yes"), `</option><option value="no">`, escaped("No"), `</option>`)
	w(en, `<option value="ratings">`, escaped("Ratings"), `</option><option value="reviews">`, escaped("Reviews"), `</option>`)
	w(en, `id="sf-loc_en-accepts_reservations" name="loc_en.accepts_reservations" aria-describedby="sf-loc_en-accepts_reservations-help"><option value="">`, escaped("Not stated"), `</option>`)
	w(en, `id="sf-loc_en-tax_id-help">`, escaped("The tax or company number printed on invoices."), `</p>`)
	w(en, `id="sf-loc_en-geo_region-help">`, escaped("Printed as a geo.region tag on this locale's pages."), `</p>`)
	w(en, `id="sf-loc_en-catalog_name-help">`, escaped(`Empty prints "Services".`), `</p>`)
	w(en, `id="sf-loc_en-office-help">`, escaped("Prints a LocalBusiness of the business type on this locale's pages when it has a street or city, on a one-language site too."), `</p>`)
	w(en, `id="sf-loc_en-accepts_reservations-help">`, escaped("Choose {choice} to say nothing.", choice), `</p>`)
	w(en, `<summary class="hm-repeater__summary">`, escaped("Item {n}", i18n.A("n", "1")), `</summary>`)
	w(en, `placeholder="`, escaped("One item per line"), `"`)
	w(nl, `id="sf-loc_nl-accepts_reservations-help">`, escaped("{choice} uses the default locale's value.", choice), `</p>`)
	w(nl, `<span>`, escaped("{field}: use the default locale's value", i18n.A("field", P("Hours note"))), `</span>`)
	w(nl, `<span>`, escaped("{field}: use the default locale's value", i18n.A("field", P("Amenity presets")+" "+P("Wifi"))), `</span>`)

	g, _ := businessRig(t, true)
	rec := g.do("POST", path+"/nl", "owner-token", url.Values{"loc_nl.rating.count": {"ten"}}, nil)
	if rec.Code != 422 {
		t.Fatalf("nl: status %d", rec.Code)
	}
	w(rec.Body.String(), `">`, escaped("Rating")+" "+escaped("Count"), `: `)
	rec = g.do("POST", path+"/en", "owner-token", url.Values{"loc_en.employees_min": {"abc"}}, nil)
	if rec.Code != 422 {
		t.Fatalf("en: status %d", rec.Code)
	}
	w(rec.Body.String(), `">`, escaped("Employees from"), `: `)
}

func TestBusinessWordsEnglish(t *testing.T) {
	t.Parallel()

	en, nl := wordsCards(t, false)
	for _, want := range []string{
		`<h3 class="hm-sf-group">Expertise &amp; amenities</h3>`, `Add contact point</button>`,
		`<option value="yes">Yes</option><option value="no">No</option>`,
		`<option value="ratings">Ratings</option><option value="reviews">Reviews</option>`,
		`aria-describedby="sf-loc_en-accepts_reservations-help"><option value="">Not stated</option>`,
		`id="sf-loc_en-accepts_reservations-help">Choose Not stated to say nothing.</p>`,
		`id="sf-loc_en-catalog_name-help">Empty prints &#34;Services&#34;.</p>`,
		`<summary class="hm-repeater__summary">Item 1</summary>`, `placeholder="One item per line"`,
	} {
		if !strings.Contains(en, want) {
			t.Errorf("en card: missing %q", want)
		}
	}
	for _, want := range []string{
		`id="sf-loc_nl-accepts_reservations-help">Not stated uses the default locale&#39;s value.</p>`,
		`<span>Amenity presets Wifi: use the default locale&#39;s value</span>`,
	} {
		if !strings.Contains(nl, want) {
			t.Errorf("nl card: missing %q", want)
		}
	}
	g, _ := businessRig(t, false)
	rec := g.do("POST", "/admin/settings/locales/business/nl", "owner-token", url.Values{"loc_nl.rating.count": {"ten"}}, nil)
	if !strings.Contains(rec.Body.String(), `">Rating Count: `) {
		t.Error("the summary label is not Rating Count")
	}
}

func TestBusinessWordsCoverSchema(t *testing.T) {
	t.Parallel()

	root, err := schemaform.ParseSchema(businessSchemaWith(localeAddressProps))
	if err != nil {
		t.Fatal(err)
	}
	groups, items := map[string]bool{}, map[string]bool{}
	var walk func(n *schemaform.Node, prefix string)
	walk = func(n *schemaform.Node, prefix string) {
		for _, p := range n.Props {
			path := prefix + p.Name
			if g := strings.TrimSpace(p.Node.Group); g != "" {
				groups[g] = true
				if id, ok := businessGroupIDs[g]; !ok {
					t.Errorf("no heading id for %q", g)
				} else if got := adminEnglish().T(id); got != g {
					t.Errorf("heading id %s reads %q, schema has %q", id, got, g)
				}
			}
			if p.Node.ItemLabel != "" {
				items[path] = true
				if id, ok := businessItemIDs[path]; !ok {
					t.Errorf("no item word id for %q", path)
				} else if got := adminEnglish().T(id); got != p.Node.ItemLabel {
					t.Errorf("%s: id %s reads %q, schema has %q", path, id, got, p.Node.ItemLabel)
				}
			}
			walk(p.Node, path+".")
			if p.Node.Items != nil {
				walk(p.Node.Items, path+".")
			}
		}
	}
	walk(root, "")
	if len(groups) != 9 || len(items) != 12 {
		t.Errorf("%d headings and %d item words, want 9 and 12", len(groups), len(items))
	}
	for g := range businessGroupIDs {
		if !groups[g] {
			t.Errorf("stale heading row %q", g)
		}
	}
	for p := range businessItemIDs {
		if !items[p] {
			t.Errorf("stale item word row %q", p)
		}
	}
}

func TestPathLabelEnglish(t *testing.T) {
	t.Parallel()

	for path, want := range map[string]string{
		"name": "Name", "logo_object": "Logo object", "no_office": "No office", "office": "Office", "address": "Address",
		"special_hours": "Special hours", "service_provider": "Service provider", "amenity_presets": "Amenity presets",
		"amenities": "Amenities", "amenities.value": "Amenities Value", "public_access": "Public access",
		"sameas": "Profile address", "rating": "Rating", "rating.value": "Rating Value", "rating.best": "Rating Best",
		"rating.worst": "Rating Worst", "rating.count": "Rating Count",
		"sameas.1": "Profile address 2", "amenities.0.value": "Amenities 1 Value", "special_hours.0.opens": "Special hours 1 Opens",
		"opening_hours.0.opens": "Opening hours 1 Opens", "amenity_presets.wifi": "Amenity presets Wifi",
		"founders.0.name": "Founders 1 Name", "brands.1": "Brands 2", "no_inherit": "No inherit", "org_address": "Org address",
	} {
		if got := pathLabel(adminEnglish(), path); got != want {
			t.Errorf("pathLabel(%q) = %q, want %q", path, got, want)
		}
	}
}
