package bizprofile

import (
	"strings"
	"unicode"
)

// OrgType is one kind of organisation the site graph's Organization node may print.
type OrgType struct{ Value, Label string }

// DefaultOrgType prints when no kind is chosen.
const DefaultOrgType = "Organization"

// OrgTypes is the fixed list of organisation kinds, default first.
var OrgTypes = []OrgType{
	{"Organization", "Organisation"}, {"Corporation", "Corporation"}, {"NGO", "NGO"},
	{"MusicGroup", "Music group"}, {"SportsTeam", "Sports team"},
	{"EducationalOrganization", "Educational organisation"}, {"GovernmentOrganization", "Government organisation"},
	{"MedicalOrganization", "Medical organisation"}, {"PerformingGroup", "Performing group"},
	{"SportsOrganization", "Sports organisation"},
}

// IsOrgType reports whether v is one of OrgTypes. The empty string is not.
func IsOrgType(v string) bool {
	for _, o := range OrgTypes {
		if o.Value == v {
			return true
		}
	}
	return false
}

// IsPlaceType reports whether a business type is a schema.org Place rather than a
// LocalBusiness: it prints without priceRange, currenciesAccepted and paymentAccepted.
func IsPlaceType(t string) bool {
	switch t {
	case "Museum", "PlaceOfWorship", "Church", "TouristAttraction", "EventVenue",
		"PerformingArtsTheater", "Park", "Zoo", "Aquarium",
		"Mosque", "Synagogue", "CatholicChurch", "HinduTemple", "BuddhistTemple":
		return true
	}
	return false
}

var typeLabels = map[string]string{"LocalBusiness": "Local business", "Mosque": "Mosque", "Synagogue": "Synagogue",
	"CatholicChurch": "Catholic church", "HinduTemple": "Hindu temple", "BuddhistTemple": "Buddhist temple"}

// TypeLabel is the admin label of a business type: explicit labels first, else
// the CamelCase value split into words in sentence case, acronyms kept ("HVAC business").
func TypeLabel(v string) string {
	if l, ok := typeLabels[v]; ok {
		return l
	}
	r := []rune(v)
	var words []string
	start := 0
	for i := 1; i < len(r); i++ {
		prev, cur := r[i-1], r[i]
		if !unicode.IsUpper(cur) {
			continue
		}
		lowerBefore := unicode.IsLower(prev) || unicode.IsDigit(prev)
		acronymEnd := unicode.IsUpper(prev) && i+1 < len(r) && unicode.IsLower(r[i+1])
		if lowerBefore || acronymEnd {
			words = append(words, string(r[start:i]))
			start = i
		}
	}
	words = append(words, string(r[start:]))
	for i, w := range words {
		if i > 0 && w != strings.ToUpper(w) {
			words[i] = strings.ToLower(w)
		}
	}
	return strings.Join(words, " ")
}
