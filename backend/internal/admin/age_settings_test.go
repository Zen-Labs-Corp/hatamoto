package admin

import (
	"net/url"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/admin/a11y"
	"hatamoto.dev/core/internal/siteaccess"
	"hatamoto.dev/core/internal/siteconfig"
)

func newAgeRig(t *testing.T) (*seoRig, *fakeSite) {
	t.Helper()
	s := newSEORig(t, newFakeSEO())
	site := newFakeSite("Example")
	s.a.deps.Site = site
	return s, site
}

func validAgeForm() url.Values {
	return url.Values{
		"on": {"true"}, "method": {"dob"}, "min_age": {"18"}, "days": {"30"},
		"country.0": {"US"}, "age.0": {"21"}, "country.1": {""}, "age.1": {""},
		"heading": {"Welcome"}, "exempt": {"/privacy\n\n/terms/\n"},
	}
}

func storedAge(site *fakeSite) siteaccess.AgeSettings {
	return siteaccess.ParseAge(site.cfg.ThemeExtra)
}

func TestAgeSettingsPageRendersDefaults(t *testing.T) {
	s, _ := newAgeRig(t)
	body := s.get(t, "/admin/settings/age-confirmation")
	for _, want := range []string{"Ask visitors to confirm their age", `name="min_age"`, `name="country.0"`, `name="country.3"`, "Static copies of the site do not ask"} {
		if !strings.Contains(body, want) {
			t.Errorf("page lacks %q", want)
		}
	}
	if issues := a11y.Check(body, a11y.Options{Page: true}); len(issues) > 0 {
		t.Errorf("a11y: %v", issues)
	}
	compareGolden(t, "pages/settings-age-confirm.html", normalizePage(body))
}

func TestAgeSettingsSavePatchesAuditsAndClearsCache(t *testing.T) {
	s, site := newAgeRig(t)
	rec := s.do("POST", "/admin/settings/age-confirmation", "owner-token", validAgeForm(), nil)
	if rec.Code != 303 {
		t.Fatalf("save = %d: %s", rec.Code, rec.Body.String())
	}
	got := storedAge(site)
	if !got.On || got.Heading != "Welcome" || len(got.Countries) != 1 || got.Countries[0] != (siteaccess.CountryAge{Code: "US", Age: 21}) {
		t.Errorf("stored = %+v", got)
	}
	if strings.Join(got.Exempt, ",") != "/privacy,/terms/" {
		t.Errorf("exempt = %v", got.Exempt)
	}
	if s.flushed != 1 {
		t.Errorf("page cache cleared %d times, want 1", s.flushed)
	}
	if len(s.events) != 1 || s.events[0].Action != "age_confirm.settings" {
		t.Errorf("audit = %+v", s.events)
	}
}

func TestAgeSettingsSaveRejectsInvalid(t *testing.T) {
	cases := []struct {
		name, id string
		edit     func(url.Values)
	}{
		{"days zero", "age-days", func(f url.Values) { f.Set("days", "0") }},
		{"days 91", "age-days", func(f url.Values) { f.Set("days", "91") }},
		{"age zero", "age-min_age", func(f url.Values) { f.Set("min_age", "0") }},
		{"unknown country", "age-countries", func(f url.Values) { f.Set("country.1", "XX"); f.Set("age.1", "18") }},
		{"exempt without slash", "age-exempt", func(f url.Values) { f.Set("exempt", "privacy") }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s, site := newAgeRig(t)
			f := validAgeForm()
			c.edit(f)
			rec := s.do("POST", "/admin/settings/age-confirmation", "owner-token", f, nil)
			if rec.Code != 422 {
				t.Fatalf("status %d, want 422", rec.Code)
			}
			if !strings.Contains(rec.Body.String(), `id="`+c.id) && !strings.Contains(rec.Body.String(), `#`+c.id) {
				t.Errorf("no %s in the error response", c.id)
			}
			if len(site.cfg.ThemeExtra) != 0 || s.flushed != 0 || len(s.events) != 0 {
				t.Error("an invalid post stored, audited or cleared the cache")
			}
		})
	}
}

func TestAgeSettingsEpoch(t *testing.T) {
	s, site := newAgeRig(t)
	post := func(edit func(url.Values)) {
		f := validAgeForm()
		edit(f)
		if rec := s.do("POST", "/admin/settings/age-confirmation", "owner-token", f, nil); rec.Code != 303 {
			t.Fatalf("save = %d: %s", rec.Code, rec.Body.String())
		}
	}
	post(func(url.Values) {})
	base := storedAge(site).Epoch
	post(func(f url.Values) { f.Set("heading", "Another heading") })
	if got := storedAge(site).Epoch; got != base {
		t.Errorf("a heading edit moved the epoch %d -> %d", base, got)
	}
	post(func(f url.Values) { f.Set("age.0", "22") })
	if got := storedAge(site).Epoch; got != base+1 {
		t.Errorf("raising the US minimum: epoch %d, want %d", got, base+1)
	}
}

func TestAgeSettingsSurviveEmailProtectionMerge(t *testing.T) {
	s, site := newAgeRig(t)
	if rec := s.do("POST", "/admin/settings/age-confirmation", "owner-token", validAgeForm(), nil); rec.Code != 303 {
		t.Fatalf("save = %d", rec.Code)
	}
	raw, err := siteconfig.MergeProtectEmail(site.cfg.ThemeExtra, false)
	if err != nil {
		t.Fatal(err)
	}
	if got := siteaccess.ParseAge([]byte(raw)); !got.On || got.Heading != "Welcome" {
		t.Errorf("ageGate lost after MergeProtectEmail: %+v", got)
	}
}

func TestAgeSettingsOwnerOnlyAndUnavailable(t *testing.T) {
	s, _ := newAgeRig(t)
	if rec := s.do("GET", "/admin/settings/age-confirmation", "editor-token", nil, nil); rec.Code == 200 {
		t.Error("an editor can open the age confirmation page")
	}
	s.a.deps.Site = nil
	if rec := s.do("GET", "/admin/settings/age-confirmation", "owner-token", nil, nil); rec.Code != 503 {
		t.Errorf("no store: status %d, want 503", rec.Code)
	}
}
