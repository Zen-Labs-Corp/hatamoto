package siteaccess

import "testing"

func TestPreferredCountry(t *testing.T) {
	for in, want := range map[string]string{
		"en-AU,en;q=0.8":     "AU",
		"fr":                 "",
		"fr-CA;q=0.5, en-US": "US",
		"%%garbage;;":        "",
		"en-XX":              "",
		"":                   "",
		"fr, en-GB;q=0.4":    "GB",
	} {
		if got := PreferredCountry(in); got != want {
			t.Errorf("PreferredCountry(%q)=%q want %q", in, got, want)
		}
	}
	long := "fr,"
	for i := 0; i < 400; i++ {
		long += "xx,"
	}
	long += "en-AU"
	if got := PreferredCountry(long); got != "" {
		t.Errorf("header past the cap was read: %q", got)
	}
}

func TestCountryKnown(t *testing.T) {
	for code, want := range map[string]bool{"US": true, "FR": true, "EU": false, "DD": false, "UK": false, "EZ": false, "UN": false, "GB": true, "DE": true, "XX": false, "": false, "Us": false, "USA": false} {
		if got := CountryKnown(code); got != want {
			t.Errorf("CountryKnown(%q)=%v", code, got)
		}
	}
}

func TestCountries(t *testing.T) {
	en := Countries("en")
	if len(en) <= 240 {
		t.Fatalf("only %d countries", len(en))
	}
	for i := 1; i < len(en); i++ {
		if en[i-1].Name == "" || en[i-1].Code == en[i].Code {
			t.Fatalf("bad list near %d: %v %v", i, en[i-1], en[i])
		}
	}
	seen := map[string]string{}
	for _, c := range en {
		if other, dup := seen[c.Name]; dup {
			t.Errorf("%q is listed twice: %s and %s", c.Name, other, c.Code)
		}
		seen[c.Name] = c.Code
	}
	name := func(list []Country, code string) string {
		for _, c := range list {
			if c.Code == code {
				return c.Name
			}
		}
		return ""
	}
	if got := name(Countries("fr"), "DE"); got != "Allemagne" {
		t.Errorf("fr name = %q", got)
	}
	if got := name(Countries("not a tag"), "DE"); got != "Germany" {
		t.Errorf("fallback name = %q", got)
	}
}

func TestOldStoredCountryDoesNotCrash(t *testing.T) {
	s := AgeDefaults()
	s.On, s.Countries = true, []CountryAge{{Code: "DD", Age: 21}}
	if len(s.Validate()) == 0 {
		t.Error("Validate accepted the retired code DD")
	}
	if got := s.MinFor("DE"); got != s.MinAge {
		t.Errorf("MinFor(DE)=%d, want the everywhere minimum %d", got, s.MinAge)
	}
}
