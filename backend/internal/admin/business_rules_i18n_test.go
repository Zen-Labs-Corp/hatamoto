package admin

import (
	"maps"
	"net/url"
	"slices"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/bizprofile"
	"hatamoto.dev/core/internal/i18n"
)

func TestProfileMessagesCoverCodes(t *testing.T) {
	t.Parallel()
	l := adminEnglish()
	want := slices.Sorted(slices.Values(bizprofile.Codes))
	got := slices.Sorted(maps.Keys(profileMessageIDs))
	if !slices.Equal(got, want) {
		t.Errorf("profileMessageIDs codes = %v, want %v", got, want)
	}
	ids := map[string]bizprofile.Code{}
	for code, id := range profileMessageIDs {
		if other, dup := ids[id]; dup {
			t.Errorf("id %s names both %s and %s", id, other, code)
		}
		ids[id] = code
		if l.T(id, i18n.N(2), i18n.A("min", "1"), i18n.A("max", "2")) == "" {
			t.Errorf("id %s has no English", id)
		}
	}
}

func TestProfileMessagesEnglish(t *testing.T) {
	t.Parallel()
	l := adminEnglish()
	long := strings.Repeat("x", 3000)
	profiles := []bizprofile.Profile{
		{
			Name: long, Email: "nope", BookingURL: "nope", FoundingDate: "soon", EmployeesMin: 5, EmployeesMax: 2,
			OrgAddress: "x", BusinessType: "Band", Currency: "EURO", ServiceRadiusKm: "far",
			Naics: "x", Isic: "x", Duns: "x", Lei: "x", Gln: "x",
			Address:      bizprofile.Address{Lat: "999", Lng: "1", MapURL: long},
			OpeningHours: []bizprofile.Hours{{Days: []string{"Funday"}, Opens: "9am"}},
			SpecialHours: []bizprofile.SpecialHours{{From: "x", To: "2030-01-01"}},
			Founders:     []bizprofile.Person{{URL: "nope"}},
			Brands:       make([]string, 51),
			Services: []bizprofile.Service{
				{Name: "a", Price: "cheap", URL: "nope", PriceMin: "9", PriceMax: "1"},
				{Name: "b", URL: "//host"},
			},
			AdditionalProperties: []bizprofile.AdditionalProperty{{Name: "a"}, {Name: "b", Value: "1", MinValue: "q"}},
			Rating:               bizprofile.Rating{Count: "0", Value: "7", CountType: "both"},
			NoInherit:            []string{"hours_note", "hours_note"},
		},
		{EmployeesMin: -1},
		{Address: bizprofile.Address{Lat: "1"}},
		{Rating: bizprofile.Rating{Count: "3"}},
		{Rating: bizprofile.Rating{Best: "NaN"}},
		{Rating: bizprofile.Rating{Best: "1", Worst: "3"}},
		{Rating: bizprofile.Rating{Value: "7", Best: "6"}},
	}
	seen := map[bizprofile.Code]bool{}
	for i, p := range profiles {
		for _, def := range []bool{false, true} {
			check, validate := bizprofile.Check, bizprofile.Validate
			if def {
				check, validate = bizprofile.CheckDefault, bizprofile.ValidateDefault
			}
			probs, msgs := check(p), validate(p)
			words := profileErrors(l, probs)
			if len(words) != len(msgs) {
				t.Errorf("profile %d (default %v): %d worded, %d validated", i, def, len(words), len(msgs))
			}
			for path, msg := range msgs {
				if got := words[path]; len(got) != 1 || got[0] != msg {
					t.Errorf("profile %d %s (default %v) = %q, want %q", i, path, def, got, msg)
				}
				seen[probs[path].Code] = true
			}
		}
	}
	// The default card refuses inheritance on top of Validate's rules.
	def := bizprofile.Profile{NoInherit: []string{"hours_note"}}
	if got := profileErrors(l, bizprofile.CheckDefault(def))["no_inherit"]; len(got) != 1 || got[0] != bizprofile.ValidateDefault(def)["no_inherit"] {
		t.Errorf("default no_inherit = %q", got)
	}
	seen[bizprofile.CheckDefault(def)["no_inherit"].Code] = true
	for _, c := range bizprofile.Codes {
		if !seen[c] {
			t.Errorf("no sample profile produces %q", c)
		}
	}
}

func TestBusinessRulesFollowUserLanguage(t *testing.T) {
	t.Parallel()
	const path = "/admin/settings/locales/business/"
	post := func(t *testing.T, tag string, v url.Values) string {
		t.Helper()
		g, _ := businessRig(t, true)
		rec := g.do("POST", path+tag, "owner-token", v, nil)
		if rec.Code != 422 {
			t.Fatalf("status %d", rec.Code)
		}
		return rec.Body.String()
	}

	t.Run("plain message", func(t *testing.T) {
		t.Parallel()
		body := post(t, "nl", url.Values{"loc_nl.rating.count": {"ten"}})
		msg := escaped("Enter a whole number of 1 or more.")
		wantRaw(t, body, `">`, escaped("Rating")+" "+escaped("Count"), `: `, msg, `</a></li>`)
		wantRaw(t, body, `id="sf-loc_nl-rating-count-error">`, msg, `</p>`)
		if strings.Contains(body, `: Enter a whole number of 1 or more.</a>`) || strings.Contains(body, `-error">Enter a whole number`) {
			t.Error("the English message reaches the page")
		}
	})
	t.Run("range", func(t *testing.T) {
		t.Parallel()
		body := post(t, "en", url.Values{"loc_en.address.lat": {"999"}, "loc_en.address.lng": {"10"}})
		msg := escaped("Enter a number between {min} and {max}.", i18n.A("min", "-90"), i18n.A("max", "90"))
		wantRaw(t, body, `: `, msg, `</a></li>`)
		wantRaw(t, body, `id="sf-loc_en-address-lat-error">`, msg, `</p>`)
	})
	t.Run("plural", func(t *testing.T) {
		t.Parallel()
		body := post(t, "en", url.Values{"loc_en.slogan": {strings.Repeat("s", 201)}})
		msg := escaped("Use at most {n} characters.", i18n.N(200))
		wantRaw(t, body, `: `, msg, `</a></li>`)
		wantRaw(t, body, `id="sf-loc_en-slogan-error">`, msg, `</p>`)
	})
}

func TestBusinessRulesEnglish(t *testing.T) {
	t.Parallel()
	g, _ := businessRig(t, false)
	post := func(tag string, v url.Values) string {
		rec := g.do("POST", "/admin/settings/locales/business/"+tag, "owner-token", v, nil)
		if rec.Code != 422 {
			t.Fatalf("status %d", rec.Code)
		}
		return rec.Body.String()
	}
	body := post("nl", url.Values{"loc_nl.rating.count": {"ten"}})
	wantRaw(t, body, `: Enter a whole number of 1 or more.</a></li>`)
	wantRaw(t, body, `id="sf-loc_nl-rating-count-error">Enter a whole number of 1 or more.</p>`)
	body = post("en", url.Values{"loc_en.address.lat": {"999"}, "loc_en.address.lng": {"10"}})
	wantRaw(t, body, `id="sf-loc_en-address-lat-error">Enter a number between -90 and 90.</p>`)
	body = post("en", url.Values{"loc_en.slogan": {strings.Repeat("s", 201)}})
	wantRaw(t, body, `: Use at most 200 characters.</a></li>`)
}
