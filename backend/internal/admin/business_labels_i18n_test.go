package admin

import (
	"strings"
	"testing"

	"hatamoto.dev/core/internal/admin/schemaform"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/i18n/i18ntest"
)

// businessCards returns the default (en) card and the nl card of the Business tab.
func businessCards(t *testing.T, pseudo bool) (en, nl string) {
	t.Helper()
	g, _ := businessRig(t, pseudo)
	rec := g.do("GET", "/admin/settings/locales/business", "owner-token", nil, nil)
	if rec.Code != 200 {
		t.Fatalf("status %d", rec.Code)
	}
	_, rest, ok := strings.Cut(rec.Body.String(), `id="locale-en"`)
	if !ok {
		t.Fatal("no en card")
	}
	en, rest, ok = strings.Cut(rest, `id="locale-nl"`)
	if !ok {
		t.Fatal("no nl card")
	}
	nl, _, _ = strings.Cut(rest, `id="locale-fr"`)
	return en, nl
}

func TestBusinessTitlesCoverSchema(t *testing.T) {
	t.Parallel()

	root, err := schemaform.ParseSchema(businessSchemaWith(localeAddressProps))
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	var walk func(n *schemaform.Node, prefix string)
	walk = func(n *schemaform.Node, prefix string) {
		for _, p := range n.Props {
			path := prefix + p.Name
			if p.Node.Title != "" {
				seen[path] = true
				id, ok := businessTitles[path]
				if !ok {
					t.Errorf("no label id for %q (%q)", path, p.Node.Title)
				} else if got := adminEnglish().T(id); got != p.Node.Title {
					t.Errorf("%s: id %s reads %q, schema title is %q", path, id, got, p.Node.Title)
				}
			}
			walk(p.Node, path+".")
			if p.Node.Items != nil {
				walk(p.Node.Items, path+".")
			}
		}
	}
	walk(root, "")
	if len(seen) != 108 {
		t.Errorf("%d titled paths, want 108", len(seen))
	}
	for path := range businessTitles {
		if !seen[path] {
			t.Errorf("stale row %q", path)
		}
	}
}

func TestBusinessLabelsFollowUserLanguage(t *testing.T) {
	t.Parallel()
	P := i18ntest.Pseudo

	en, nl := businessCards(t, true)
	w := func(card string, parts ...string) { t.Helper(); wantRaw(t, card, parts...) }
	w(en, `for="sf-loc_en-slogan">`, P("Slogan"), `</label>`)
	w(en, `placeholder="`, escaped("Enter {label}", i18n.A("label", P("Slogan"))), `"`)
	w(en, `<option value="">`, escaped("Select {label}", i18n.A("label", P("Business type"))), `</option>`)
	w(en, `<span>`, P("This locale has an office"), `</span>`)
	w(en, `<legend class="hm-field__label">`, P("Postal address"), `</legend>`)
	w(en, `for="sf-loc_en-address-street">`, P("Street"), `</label>`)
	w(en, `<legend class="hm-field__label">`, P("Founders"), ` <span`)
	w(en, `for="sf-loc_en-service_provider">`, escaped("Show the organisation as each service's provider"), `</label>`)
	w(nl, `for="sf-loc_nl-hours_note">`, P("Hours note"), `</label>`)
}

func TestBusinessLabelsEnglish(t *testing.T) {
	t.Parallel()

	en, nl := businessCards(t, false)
	for _, want := range []string{
		`for="sf-loc_en-slogan">Slogan</label>`, `placeholder="Enter Slogan"`,
		`placeholder="Enter Profile addresses"`,
		`<option value="">Select Business type</option>`, `<span>This locale has an office</span>`,
		`<legend class="hm-field__label">Postal address</legend>`, `for="sf-loc_en-address-street">Street</label>`,
		`<legend class="hm-field__label">Founders <span`,
		`for="sf-loc_en-service_provider">Show the organisation as each service&#39;s provider</label>`,
	} {
		if !strings.Contains(en, want) {
			t.Errorf("en card: missing %q", want)
		}
	}
	if want := `for="sf-loc_nl-hours_note">Hours note</label>`; !strings.Contains(nl, want) {
		t.Errorf("nl card: missing %q", want)
	}
}
