package siteaccess

import (
	"reflect"
	"strings"
	"testing"
)

func TestAgeParseDefaultsAndRoundTrip(t *testing.T) {
	for _, in := range []string{"", "null", "garbage", `{}`, `{"ageGate":"x"}`, `{"ageGate":{"days":"x"}}`} {
		if got := ParseAge([]byte(in)); !reflect.DeepEqual(got, AgeDefaults()) {
			t.Errorf("ParseAge(%q) = %+v, want defaults", in, got)
		}
	}
	x := AgeSettings{On: true, Method: AgeMethodYesNo, MinAge: 16, Countries: []CountryAge{{"DE", 16}, {"AU", 18}},
		Days: 7, Heading: "h", Message: "m", LeaveURL: "https://example.test", Exempt: []string{"/privacy"}, Epoch: 4}
	raw, err := AgeRaw(x)
	if err != nil {
		t.Fatal(err)
	}
	got := ParseAge([]byte(`{"other":1,"ageGate":` + string(raw) + `}`))
	if !reflect.DeepEqual(got, x) {
		t.Fatalf("round trip = %+v, want %+v", got, x)
	}
	// A stored empty list replaces the default US row.
	raw, _ = AgeRaw(AgeSettings{Method: AgeMethodDOB, MinAge: 18, Days: 30})
	if got := ParseAge([]byte(`{"ageGate":` + string(raw) + `}`)); len(got.Countries) != 0 {
		t.Fatalf("countries merged into defaults: %+v", got.Countries)
	}
}

func TestEnableAge(t *testing.T) {
	raw, err := EnableAge([]byte(`{"ageGate":{"min_age":21,"days":5,"method":"dob"}}`))
	if err != nil {
		t.Fatal(err)
	}
	got := ParseAge([]byte(`{"ageGate":` + string(raw) + `}`))
	if !got.On || got.MinAge != 21 || got.Days != 5 {
		t.Fatalf("got %+v", got)
	}
	raw, _ = EnableAge(nil)
	if got := ParseAge([]byte(`{"ageGate":` + string(raw) + `}`)); !got.On || got.MinAge != 18 {
		t.Fatalf("defaults: %+v", got)
	}
}

func TestAgeValidate(t *testing.T) {
	long := "/" + strings.Repeat("a", 200)
	many := make([]CountryAge, 0, 51)
	codes := []string{}
	for a := 'A'; a <= 'Z' && len(codes) < 51; a++ {
		for b := 'A'; b <= 'Z' && len(codes) < 51; b++ {
			if c := string(a) + string(b); CountryKnown(c) {
				codes = append(codes, c)
			}
		}
	}
	for _, c := range codes {
		many = append(many, CountryAge{c, 18})
	}
	tooManyPaths := make([]string, 51)
	for i := range tooManyPaths {
		tooManyPaths[i] = "/p"
	}
	for _, tc := range []struct {
		name  string
		edit  func(*AgeSettings)
		field string
	}{
		{"defaults ok", func(*AgeSettings) {}, ""},
		{"method", func(s *AgeSettings) { s.Method = "x" }, "method"},
		{"min 0", func(s *AgeSettings) { s.MinAge = 0 }, "min_age"},
		{"min 100", func(s *AgeSettings) { s.MinAge = 100 }, "min_age"},
		{"country unknown", func(s *AgeSettings) { s.Countries = []CountryAge{{"XX", 18}} }, "countries"},
		{"country dup", func(s *AgeSettings) { s.Countries = []CountryAge{{"US", 21}, {"US", 19}} }, "countries"},
		{"country age 0", func(s *AgeSettings) { s.Countries = []CountryAge{{"US", 0}} }, "countries"},
		{"country age 100", func(s *AgeSettings) { s.Countries = []CountryAge{{"US", 100}} }, "countries"},
		{"country count", func(s *AgeSettings) { s.Countries = many }, "countries"},
		{"days 0", func(s *AgeSettings) { s.Days = 0 }, "days"},
		{"days 91", func(s *AgeSettings) { s.Days = 91 }, "days"},
		{"days 90 ok", func(s *AgeSettings) { s.Days = 90 }, ""},
		{"leave scheme", func(s *AgeSettings) { s.LeaveURL = "javascript:x" }, "leave_url"},
		{"leave ok", func(s *AgeSettings) { s.LeaveURL = "https://example.test" }, ""},
		{"exempt slash", func(s *AgeSettings) { s.Exempt = []string{"privacy"} }, "exempt"},
		{"exempt query", func(s *AgeSettings) { s.Exempt = []string{"/a?b"} }, "exempt"},
		{"exempt long", func(s *AgeSettings) { s.Exempt = []string{long} }, "exempt"},
		{"exempt count", func(s *AgeSettings) { s.Exempt = tooManyPaths }, "exempt"},
		{"heading", func(s *AgeSettings) { s.Heading = strings.Repeat("é", 121) }, "heading"},
		{"heading ok", func(s *AgeSettings) { s.Heading = strings.Repeat("é", 120) }, ""},
		{"message", func(s *AgeSettings) { s.Message = strings.Repeat("a", 501) }, "message"},
	} {
		s := AgeDefaults()
		tc.edit(&s)
		errs := s.Validate()
		if tc.field == "" {
			if len(errs) != 0 {
				t.Errorf("%s: unexpected %v", tc.name, errs)
			}
			continue
		}
		if len(errs) == 0 || errs[0].Field != tc.field {
			t.Errorf("%s: errors %v, want field %s", tc.name, errs, tc.field)
		}
	}
}

func TestAgeMinForAndExempted(t *testing.T) {
	s := AgeDefaults()
	s.Exempt = []string{"/privacy/", "/"}
	if s.MinFor("US") != 21 || s.MinFor("AU") != 18 || s.MinFor("") != 18 {
		t.Fatal("MinFor")
	}
	for p, want := range map[string]bool{"/privacy": true, "/privacy/": true, "/": true, "/privacy/x": false, "/other": false} {
		if got := s.Exempted(p); got != want {
			t.Errorf("Exempted(%q)=%v", p, got)
		}
	}
}

func TestNextAgeEpoch(t *testing.T) {
	old := AgeDefaults()
	old.Epoch = 2
	edit := func(f func(*AgeSettings)) int {
		n := AgeDefaults()
		n.Epoch = 2
		f(&n)
		return NextAgeEpoch(old, n)
	}
	for name, tc := range map[string]struct {
		f    func(*AgeSettings)
		want int
	}{
		"same":            {func(*AgeSettings) {}, 2},
		"heading":         {func(s *AgeSettings) { s.Heading = "x"; s.Days = 3; s.Exempt = []string{"/a"} }, 2},
		"us up":           {func(s *AgeSettings) { s.Countries = []CountryAge{{"US", 22}} }, 3},
		"us down":         {func(s *AgeSettings) { s.Countries = []CountryAge{{"US", 19}} }, 2},
		"country added":   {func(s *AgeSettings) { s.Countries = append(s.Countries, CountryAge{"AU", 16}) }, 3},
		"method":          {func(s *AgeSettings) { s.Method = AgeMethodYesNo }, 3},
		"everywhere up":   {func(s *AgeSettings) { s.MinAge = 19 }, 3},
		"everywhere down": {func(s *AgeSettings) { s.MinAge = 16 }, 2},
		"us removed":      {func(s *AgeSettings) { s.Countries = nil }, 2},
		"us removed, up":  {func(s *AgeSettings) { s.Countries = nil; s.MinAge = 25 }, 3},
	} {
		if got := edit(tc.f); got != tc.want {
			t.Errorf("%s: epoch %d, want %d", name, got, tc.want)
		}
	}
}
