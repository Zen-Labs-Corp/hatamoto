package bizprofile

import (
	"reflect"
	"strings"
	"testing"
)

func TestCheckCodes(t *testing.T) {
	long := strings.Repeat("x", 201)
	n := func(v string) map[string]string { return map[string]string{"n": v} }
	tests := []struct {
		name string
		p    Profile
		def  bool
		path string
		code Code
		args map[string]string
	}{
		{"inherit once", Profile{NoInherit: []string{"hours_note", "hours_note"}}, false, "no_inherit", CodeInheritOnce, nil},
		{"too long", Profile{Name: long}, false, "name", CodeTooLong, n("200")},
		{"email", Profile{Email: "nope"}, false, "email", CodeEmail, nil},
		{"web address", Profile{BookingURL: "nope"}, false, "booking_url", CodeWebAddress, nil},
		{"time", Profile{OpeningHours: []Hours{{Opens: "9am"}}}, false, "opening_hours.0.opens", CodeTime, nil},
		{"date", Profile{SpecialHours: []SpecialHours{{From: "x", Closed: true}}}, false, "special_hours.0.from", CodeDate, nil},
		{"coord", Profile{Address: Address{Lat: "999", Lng: "1"}}, false, "address.lat", CodeRange, map[string]string{"min": "-90", "max": "90"}},
		{"rating range", Profile{Rating: Rating{Value: "7"}}, false, "rating.value", CodeRange, map[string]string{"min": "0", "max": "5"}},
		{"name", Profile{Founders: []Person{{}}}, false, "founders.0.name", CodeName, nil},
		{"price", Profile{Services: []Service{{Name: "a", Price: "cheap"}}}, false, "services.0.price", CodePrice, nil},
		{"too many", Profile{Brands: make([]string, 51)}, false, "brands", CodeTooMany, n("50")},
		{"founding date", Profile{FoundingDate: "soon"}, false, "founding_date", CodeFoundingDate, nil},
		{"whole from zero", Profile{EmployeesMin: -1}, false, "employees_min", CodeWholeFromZero, nil},
		{"not below min", Profile{EmployeesMin: 5, EmployeesMax: 2}, false, "employees_max", CodeNotBelowMin, nil},
		{"org address", Profile{OrgAddress: "x"}, false, "org_address", CodeOrgAddress, nil},
		{"business type", Profile{BusinessType: "Band"}, false, "business_type", CodeBusinessType, nil},
		{"lat lng", Profile{Address: Address{Lat: "1"}}, false, "address.lng", CodeLatLng, nil},
		{"days", Profile{OpeningHours: []Hours{{Days: []string{"Funday"}}}}, false, "opening_hours.0.days", CodeDays, nil},
		{"times or closed", Profile{SpecialHours: []SpecialHours{{From: "2030-01-01"}}}, false, "special_hours.0.opens", CodeTimesOrClosed, nil},
		{"currency", Profile{Currency: "EURO"}, false, "currency", CodeCurrency, nil},
		{"naics", Profile{Naics: "x"}, false, "naics", CodeNAICS, nil},
		{"isic", Profile{Isic: "x"}, false, "isic", CodeISIC, nil},
		{"duns", Profile{Duns: "x"}, false, "duns", CodeDUNS, nil},
		{"lei", Profile{Lei: "x"}, false, "lei", CodeLEI, nil},
		{"gln", Profile{Gln: "x"}, false, "gln", CodeGLN, nil},
		{"radius", Profile{ServiceRadiusKm: "far"}, false, "service_radius_km", CodeRadius, nil},
		{"service url", Profile{Services: []Service{{Name: "a", URL: "nope"}}}, false, "services.0.url", CodeServiceURL, nil},
		{"service path", Profile{Services: []Service{{Name: "a", URL: "//host"}}}, false, "services.0.url", CodeServiceURL, nil},
		{"price order", Profile{Services: []Service{{Name: "a", PriceMin: "9", PriceMax: "1"}}}, false, "services.0.price_max", CodePriceOrder, nil},
		{"value", Profile{AdditionalProperties: []AdditionalProperty{{Name: "a"}}}, false, "additional_properties.0.value", CodeValue, nil},
		{"number", Profile{AdditionalProperties: []AdditionalProperty{{Name: "a", Value: "1", MinValue: "q"}}}, false, "additional_properties.0.min_value", CodeNumber, nil},
		{"whole from one", Profile{Rating: Rating{Count: "0"}}, false, "rating.count", CodeWholeFromOne, nil},
		{"rating value", Profile{Rating: Rating{Count: "3"}}, false, "rating.value", CodeRatingValue, nil},
		{"default inherits", Profile{NoInherit: []string{"hours_note"}}, true, "no_inherit", CodeDefaultInherits, nil},
		{"rating number", Profile{Rating: Rating{Best: "NaN"}}, false, "rating.best", CodeRatingNumber, nil},
		{"rating bounds", Profile{Rating: Rating{Best: "1", Worst: "3"}}, false, "rating.best", CodeRatingBounds, nil},
		{"count type", Profile{Rating: Rating{CountType: "both"}}, false, "rating.count_type", CodeCountType, nil},
	}
	seen := map[Code]bool{}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			check, validate := Check, Validate
			if tt.def {
				check, validate = CheckDefault, ValidateDefault
			}
			got, msgs := check(tt.p), validate(tt.p)
			pr, ok := got[tt.path]
			if !ok {
				t.Fatalf("no problem on %s: %v", tt.path, got)
			}
			if pr.Code != tt.code {
				t.Errorf("code = %q, want %q", pr.Code, tt.code)
			}
			if len(pr.Args) != len(tt.args) || (len(tt.args) > 0 && !reflect.DeepEqual(pr.Args, tt.args)) {
				t.Errorf("args = %v, want %v", pr.Args, tt.args)
			}
			if pr.Msg != msgs[tt.path] {
				t.Errorf("Msg = %q, Validate says %q", pr.Msg, msgs[tt.path])
			}
			if len(got) != len(msgs) {
				t.Errorf("Check has %d problems, Validate %d", len(got), len(msgs))
			}
		})
		seen[tt.code] = true
	}
	listed := map[Code]bool{}
	for _, c := range Codes {
		if listed[c] {
			t.Errorf("Codes lists %q twice", c)
		}
		listed[c] = true
		if !seen[c] {
			t.Errorf("no case produces %q", c)
		}
	}
	for c := range seen {
		if !listed[c] {
			t.Errorf("case code %q is not in Codes", c)
		}
	}
	if len(Codes) != 35 {
		t.Errorf("len(Codes) = %d, want 35", len(Codes))
	}
}

func TestCheckMessagesStayEnglish(t *testing.T) {
	for _, c := range []struct {
		got  string
		want string
	}{
		{Check(Profile{Name: strings.Repeat("x", 201)})["name"].Msg, "Use at most 200 characters."},
		{Check(Profile{Address: Address{Lat: "999", Lng: "1"}})["address.lat"].Msg, "Enter a number between -90 and 90."},
		{CheckDefault(Profile{NoInherit: []string{"hours_note"}})["no_inherit"].Msg, "The default business inherits nothing."},
	} {
		if c.got != c.want {
			t.Errorf("Msg = %q, want %q", c.got, c.want)
		}
	}
	if got := Validate(Profile{}); got == nil || len(got) != 0 {
		t.Errorf("Validate of a valid profile = %#v, want an empty non-nil map", got)
	}
}
