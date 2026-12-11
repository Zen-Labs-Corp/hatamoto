package sdk

import (
	"strings"
	"testing"
)

func suggestsManifest(sdk string, perms []Permission, s ...Suggest) Manifest {
	r := validRun()
	r.Suggests = s
	return Manifest{Name: "enricher", Version: "0.1.0", SDK: sdk, Permissions: perms, Runs: []Run{r}}
}

func TestSuggestsValid(t *testing.T) {
	m := suggestsManifest("^0.32", []Permission{PermEntitiesRead},
		Suggest{Schema: "place", Fields: []string{"phone", "website"}},
		Suggest{Schema: "event-page", Fields: []string{"starts_at"}})
	if err := m.Validate(); err != nil {
		t.Errorf("Validate = %v", err)
	}
}

func TestSuggestsRefused(t *testing.T) {
	many := make([]string, MaxSuggestFields+1)
	for i := range many {
		many[i] = "f" + strings.Repeat("a", i)
	}
	read := []Permission{PermEntitiesRead}
	tests := []struct {
		name   string
		perms  []Permission
		suggst []Suggest
	}{
		{"no entities.read", nil, []Suggest{{Schema: "place", Fields: []string{"phone"}}}},
		{"33 fields", read, []Suggest{{Schema: "place", Fields: many}}},
		{"no fields", read, []Suggest{{Schema: "place"}}},
		{"duplicate field", read, []Suggest{{Schema: "place", Fields: []string{"phone", "phone"}}}},
		{"duplicate schema", read, []Suggest{{Schema: "place", Fields: []string{"a"}}, {Schema: "place", Fields: []string{"b"}}}},
		{"bad schema", read, []Suggest{{Schema: "Place", Fields: []string{"phone"}}}},
		{"empty schema", read, []Suggest{{Fields: []string{"phone"}}}},
		{"field Name", read, []Suggest{{Schema: "place", Fields: []string{"Name"}}}},
		{"empty field", read, []Suggest{{Schema: "place", Fields: []string{""}}}},
	}
	for _, tc := range tests {
		if err := suggestsManifest("^0.32", tc.perms, tc.suggst...).Validate(); err == nil {
			t.Errorf("%s: accepted", tc.name)
		}
	}
}

func TestSuggestsNeedsSDK032(t *testing.T) {
	s := Suggest{Schema: "place", Fields: []string{"phone"}}
	for _, r := range []string{"^0.31", ">=0.5"} {
		err := suggestsManifest(r, []Permission{PermEntitiesRead}, s).Validate()
		if err == nil || !strings.Contains(err.Error(), `declare "sdk": "^0.32"`) {
			t.Errorf("sdk %q: err = %v", r, err)
		}
	}
}

func TestSuggestsInertWhenAbsent(t *testing.T) {
	if err := suggestsManifest("^0.22", nil).Validate(); err != nil {
		t.Errorf("Validate = %v", err)
	}
}
