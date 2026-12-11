package siteaccess

import (
	"encoding/json/jsontext"
	"fmt"
	"strings"
	"unicode/utf8"

	"hatamoto.dev/core/internal/jsonx"
)

// AgeKey is the theme_extra key that holds the age confirmation settings.
const AgeKey = "ageGate"

// AgeSubmitPath is the reserved path the age form posts to.
const AgeSubmitPath = "/-/age-confirm"

// AgeCookieName is the visitor cookie of the age gate.
const AgeCookieName = "hatamoto_age"

// The ways a visitor confirms their age.
const (
	AgeMethodDOB   = "dob"
	AgeMethodYesNo = "yesno"
)

// Limits of the settings form.
const (
	ageMaxCountries = 50
	ageMaxExempt    = 50
	ageMaxPathLen   = 200
	ageMaxHeading   = 120
	ageMaxMessage   = 500
)

// CountryAge is a minimum age that applies in one country.
type CountryAge struct {
	Code string `json:"code"`
	Age  int    `json:"age"`
}

// AgeSettings is the stored age confirmation configuration. Countries is a
// slice, not a map, so that a decode into the defaults replaces the list
// instead of merging into it. Epoch rises when confirmed visitors must be
// asked again.
type AgeSettings struct {
	On        bool         `json:"on"`
	Method    string       `json:"method"`
	MinAge    int          `json:"min_age"`
	Countries []CountryAge `json:"countries"`
	Days      int          `json:"days"`
	Heading   string       `json:"heading"`
	Message   string       `json:"message"`
	LeaveURL  string       `json:"leave_url"`
	Exempt    []string     `json:"exempt"`
	Epoch     int          `json:"epoch"`
}

// AgeFieldError names the setting that failed validation.
type AgeFieldError struct {
	Field, Message string
}

// AgeDefaults is the gate switched off, asking for a date of birth, with 18
// everywhere and 21 in the United States, remembered for 30 days.
func AgeDefaults() AgeSettings {
	return AgeSettings{
		Method:    AgeMethodDOB,
		MinAge:    18,
		Countries: []CountryAge{{Code: "US", Age: 21}},
		Days:      30,
	}
}

// ParseAge reads the ageGate key of the theme settings JSON. Absent or
// malformed data gives the defaults.
func ParseAge(themeExtra []byte) AgeSettings {
	var top map[string]jsontext.Value
	if jsonx.Unmarshal(themeExtra, &top, jsonx.StoredLoose) != nil || len(top[AgeKey]) == 0 {
		return AgeDefaults()
	}
	s := AgeDefaults()
	if jsonx.Unmarshal(top[AgeKey], &s, jsonx.StoredLoose) != nil {
		return AgeDefaults()
	}
	return s
}

// AgeRaw is the JSON value to store under AgeKey.
func AgeRaw(s AgeSettings) (jsontext.Value, error) {
	if s.Countries == nil {
		s.Countries = []CountryAge{}
	}
	if s.Exempt == nil {
		s.Exempt = []string{}
	}
	raw, err := jsonx.Marshal(s)
	if err != nil {
		return nil, err
	}
	return jsontext.Value(raw), nil
}

// EnableAge returns the stored value with the gate turned on, every other
// setting kept (or defaulted when none is stored).
func EnableAge(themeExtra []byte) (jsontext.Value, error) {
	s := ParseAge(themeExtra)
	s.On = true
	return AgeRaw(s)
}

// Validate lists every setting that is out of range.
func (s AgeSettings) Validate() []AgeFieldError {
	var errs []AgeFieldError
	add := func(field, msg string) { errs = append(errs, AgeFieldError{field, msg}) }
	if s.Method != AgeMethodDOB && s.Method != AgeMethodYesNo {
		add("method", "Choose date of birth or yes/no.")
	}
	if s.MinAge < 1 || s.MinAge > 99 {
		add("min_age", "The minimum age must be between 1 and 99.")
	}
	if len(s.Countries) > ageMaxCountries {
		add("countries", fmt.Sprintf("Use at most %d countries.", ageMaxCountries))
	}
	seen := map[string]bool{}
	for _, c := range s.Countries {
		switch {
		case !CountryKnown(c.Code):
			add("countries", fmt.Sprintf("%q is not a country code.", c.Code))
		case seen[c.Code]:
			add("countries", fmt.Sprintf("%s is listed twice.", c.Code))
		case c.Age < 1 || c.Age > 99:
			add("countries", fmt.Sprintf("The minimum age for %s must be between 1 and 99.", c.Code))
		}
		seen[c.Code] = true
	}
	if s.Days < 1 || s.Days > 90 {
		add("days", "Remember the answer for 1 to 90 days.")
	}
	if s.LeaveURL != "" && !strings.HasPrefix(s.LeaveURL, "https://") && !strings.HasPrefix(s.LeaveURL, "http://") {
		add("leave_url", "The leave address must start with http:// or https://.")
	}
	if len(s.Exempt) > ageMaxExempt {
		add("exempt", fmt.Sprintf("Use at most %d pages.", ageMaxExempt))
	}
	for _, p := range s.Exempt {
		switch {
		case !strings.HasPrefix(p, "/"):
			add("exempt", fmt.Sprintf("%q must start with /.", p))
		case strings.Contains(p, "?"):
			add("exempt", fmt.Sprintf("%q must not contain a query.", p))
		case len(p) > ageMaxPathLen:
			add("exempt", fmt.Sprintf("An address is longer than %d characters.", ageMaxPathLen))
		}
	}
	if utf8.RuneCountInString(s.Heading) > ageMaxHeading {
		add("heading", fmt.Sprintf("The heading is limited to %d characters.", ageMaxHeading))
	}
	if utf8.RuneCountInString(s.Message) > ageMaxMessage {
		add("message", fmt.Sprintf("The message is limited to %d characters.", ageMaxMessage))
	}
	return errs
}

// MinFor is the minimum age for a country code, or the everywhere value.
func (s AgeSettings) MinFor(code string) int {
	for _, c := range s.Countries {
		if c.Code == code {
			return c.Age
		}
	}
	return s.MinAge
}

// Exempted reports whether path is an exempt page: an exact match with the
// trailing slash ignored.
func (s AgeSettings) Exempted(path string) bool {
	path = trimSlash(path)
	for _, p := range s.Exempt {
		if trimSlash(p) == path {
			return true
		}
	}
	return false
}

func trimSlash(p string) string {
	if len(p) > 1 {
		return strings.TrimRight(p, "/")
	}
	return p
}

// NextAgeEpoch is the epoch to store when old becomes next: it rises when the
// method changed, a minimum rose or a country was added, so earlier answers
// stop counting; any other edit keeps confirmed visitors confirmed.
func NextAgeEpoch(old, next AgeSettings) int {
	if old.Method != next.Method || next.MinAge > old.MinAge {
		return old.Epoch + 1
	}
	for _, c := range next.Countries {
		known := false
		for _, o := range old.Countries {
			known = known || o.Code == c.Code
		}
		if !known || c.Age > old.MinFor(c.Code) {
			return old.Epoch + 1
		}
	}
	// A removed country falls back to the everywhere value, which may be higher.
	for _, o := range old.Countries {
		if next.MinFor(o.Code) > o.Age {
			return old.Epoch + 1
		}
	}
	return old.Epoch
}
