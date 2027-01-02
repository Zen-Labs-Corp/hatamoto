package admin

import (
	"net/url"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/bizprofile"
	"hatamoto.dev/core/internal/i18n/i18ntest"
)

// typeOption is one option of a business type select, as printed for code.
func typeOption(code, name string) []string {
	return []string{`<option value="` + code + `">`, name, `</option>`}
}

func TestBusinessTypesFollowUserLanguage(t *testing.T) {
	t.Parallel()

	t.Run("names", func(t *testing.T) {
		t.Parallel()
		en, nl := businessCards(t, true)
		wantRaw(t, en, typeOption("LocalBusiness", escaped("Local business"))...)
		wantRaw(t, en, typeOption("HVACBusiness", escaped("HVAC business"))...)
		wantRaw(t, en, typeOption("CafeOrCoffeeShop", escaped("Cafe or coffee shop"))...)
		wantRaw(t, nl, typeOption("Restaurant", escaped("Restaurant"))...)
		if strings.Contains(en, `>HVAC business</option>`) {
			t.Error("English type name under the pack")
		}
	})

	t.Run("selected", func(t *testing.T) {
		t.Parallel()
		g, site := businessRig(t, true)
		site.cfg.LocaleProfiles = []byte(`{"nl":{"business_type":"Restaurant"}}`)
		rec := g.do("GET", "/admin/settings/locales/business", "owner-token", nil, nil)
		if rec.Code != 200 {
			t.Fatalf("status %d", rec.Code)
		}
		_, rest, ok := strings.Cut(rec.Body.String(), `id="locale-nl"`)
		if !ok {
			t.Fatal("no nl card")
		}
		card, _, _ := strings.Cut(rest, `id="locale-fr"`)
		wantRaw(t, card, `<option value="Restaurant" selected>`, escaped("Restaurant"), `</option>`)
	})

	t.Run("saves the code", func(t *testing.T) {
		t.Parallel()
		g, site := businessRig(t, true)
		form := url.Values{"loc_nl.business_type": {"HVACBusiness"}}
		rec := g.do("POST", "/admin/settings/locales/business/nl", "owner-token", form, nil)
		if rec.Code != 303 {
			t.Fatalf("save: %d", rec.Code)
		}
		m, err := bizprofile.ParseLocales(site.cfg.LocaleProfiles)
		if err != nil {
			t.Fatal(err)
		}
		if got := m["nl"].BusinessType; got != "HVACBusiness" {
			t.Errorf("stored %q, want the code", got)
		}
		if strings.Contains(string(site.cfg.LocaleProfiles), i18ntest.Pseudo("HVAC business")) {
			t.Error("a pack name was stored")
		}
	})
}

func TestBusinessTypesEnglish(t *testing.T) {
	t.Parallel()

	en, nl := businessCards(t, false)
	for _, name := range []string{"Local business", "HVAC business", "Cafe or coffee shop"} {
		wantRaw(t, en, `>`+name+`</option>`)
	}
	wantRaw(t, nl, `<option value="Restaurant">Restaurant</option>`)
}

func TestBusinessTypesCoverTypes(t *testing.T) {
	t.Parallel()

	en := adminEnglish()
	inTypes := map[string]bool{}
	ids := map[string]string{}
	for _, v := range bizprofile.Types {
		inTypes[v] = true
		id, ok := businessTypeIDs[v]
		if !ok {
			t.Errorf("%s has no businessTypeIDs row", v)
			continue
		}
		if got, want := en.T(id), bizprofile.TypeLabel(v); got != want {
			t.Errorf("%s: English %q, want %q", v, got, want)
		}
		if prev, dup := ids[id]; dup {
			t.Errorf("id %s used by %s and %s", id, prev, v)
		}
		ids[id] = v
	}
	for v := range businessTypeIDs {
		if !inTypes[v] {
			t.Errorf("stale businessTypeIDs key %s", v)
		}
	}
	if len(businessTypeIDs) != 64 || len(bizprofile.Types) != 64 {
		t.Errorf("rows %d, types %d, want 64", len(businessTypeIDs), len(bizprofile.Types))
	}
}
