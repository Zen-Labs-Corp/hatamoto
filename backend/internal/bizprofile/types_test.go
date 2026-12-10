package bizprofile

import "testing"

func TestTypeLabel(t *testing.T) {
	for in, want := range map[string]string{
		"IceCreamShop": "Ice cream shop", "FastFoodRestaurant": "Fast food restaurant",
		"HVACBusiness": "HVAC business", "BarOrPub": "Bar or pub", "CafeOrCoffeeShop": "Cafe or coffee shop",
		"CatholicChurch": "Catholic church", "PerformingArtsTheater": "Performing arts theater",
		"LocalBusiness": "Local business",
	} {
		if got := TypeLabel(in); got != want {
			t.Errorf("TypeLabel(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestEveryTypeHasALabel(t *testing.T) {
	seen := map[string]bool{}
	for _, v := range Types {
		if TypeLabel(v) == "" {
			t.Errorf("type %q has an empty label", v)
		}
		if seen[v] {
			t.Errorf("type %q listed twice", v)
		}
		seen[v] = true
	}
}

func TestIsPlaceType(t *testing.T) {
	for v, want := range map[string]bool{"Museum": true, "Mosque": true, "MedicalClinic": false,
		"Physiotherapy": false, "Restaurant": false, "": false} {
		if got := IsPlaceType(v); got != want {
			t.Errorf("IsPlaceType(%q) = %v, want %v", v, got, want)
		}
	}
}

func TestIsOrgType(t *testing.T) {
	for _, o := range OrgTypes {
		if !IsOrgType(o.Value) {
			t.Errorf("IsOrgType(%q) = false", o.Value)
		}
	}
	if len(OrgTypes) != 10 || OrgTypes[0].Value != DefaultOrgType {
		t.Errorf("OrgTypes = %d entries, first %q", len(OrgTypes), OrgTypes[0].Value)
	}
	for _, v := range []string{"", "Band"} {
		if IsOrgType(v) {
			t.Errorf("IsOrgType(%q) = true", v)
		}
	}
}

func TestOrgTypeLabels(t *testing.T) {
	want := []OrgType{
		{"Organization", "Organisation"}, {"Corporation", "Corporation"}, {"NGO", "NGO"},
		{"MusicGroup", "Music group"}, {"SportsTeam", "Sports team"},
		{"EducationalOrganization", "Educational organisation"},
		{"GovernmentOrganization", "Government organisation"},
		{"MedicalOrganization", "Medical organisation"}, {"PerformingGroup", "Performing group"},
		{"SportsOrganization", "Sports organisation"},
	}
	if len(OrgTypes) != len(want) {
		t.Fatalf("len = %d, want %d", len(OrgTypes), len(want))
	}
	for i, w := range want {
		if OrgTypes[i] != w {
			t.Errorf("OrgTypes[%d] = %v, want %v", i, OrgTypes[i], w)
		}
	}
}
