package form

import "strings"

// acField holds the WHATWG autofill field names that are not contact details;
// acContact holds the contact ones, which may follow a home/work/... hint.
var acField = setOf("name", "honorific-prefix", "given-name", "additional-name", "family-name",
	"honorific-suffix", "nickname", "username", "organization-title", "organization",
	"street-address", "address-line1", "address-line2", "address-line3", "address-level4",
	"address-level3", "address-level2", "address-level1", "country", "country-name",
	"postal-code", "transaction-currency", "transaction-amount", "language", "bday",
	"bday-day", "bday-month", "bday-year", "sex", "url", "photo")

var acContact = setOf("tel", "tel-country-code", "tel-national", "tel-area-code", "tel-local",
	"tel-local-prefix", "tel-local-suffix", "tel-extension", "email", "impp")

var acContactHint = setOf("home", "work", "mobile", "fax", "pager")

const maxAutocompleteLen = 200

func setOf(v ...string) map[string]bool {
	m := make(map[string]bool, len(v))
	for _, s := range v {
		m[s] = true
	}
	return m
}

// autocompleteType reports whether a field type takes an owner-set autocomplete
// token. It matches the designer's Autofill box (admin forms/ops.js
// AUTOCOMPLETE_TYPES).
func autocompleteType(t string) bool {
	switch t {
	case FieldTypeText, FieldTypeEmail, FieldTypePhone, FieldTypeTextarea,
		FieldTypeNumber, FieldTypeURL:
		return true
	}
	return false
}

// normAutocomplete lower-cases a token list and collapses its spaces.
func normAutocomplete(s string) string {
	return strings.ToLower(strings.Join(strings.Fields(s), " "))
}

// checkAutocomplete reports a problem through bad for an invalid token list.
// Card, password, one-time-code and webauthn tokens are refused: a public
// form stores and mails its answers in clear.
func checkAutocomplete(s string, bad func(string)) {
	if len(s) > maxAutocompleteLen {
		bad("Autofill is too long")
		return
	}
	toks := strings.Fields(strings.ToLower(s))
	if len(toks) == 1 && (toks[0] == "on" || toks[0] == "off") {
		return
	}
	for _, t := range toks {
		if strings.HasPrefix(t, "cc-") || t == "new-password" || t == "current-password" ||
			t == "one-time-code" || t == "webauthn" {
			bad("Card, password and one-time-code autofill is not allowed on a public form")
			return
		}
	}
	rest := toks
	if len(rest) > 0 && len(rest[0]) > len("section-") && strings.HasPrefix(rest[0], "section-") {
		rest = rest[1:]
	}
	if len(rest) > 0 && (rest[0] == "shipping" || rest[0] == "billing") {
		rest = rest[1:]
	}
	switch {
	case len(rest) == 1 && (acField[rest[0]] || acContact[rest[0]]):
	case len(rest) == 2 && acContactHint[rest[0]] && acContact[rest[1]]:
	default:
		bad("Use an autofill word such as name, email, tel or street-address")
	}
}

// AutocompleteToken is the autocomplete value to render: the explicit token
// (normalised, "off" included) or an inferred one, "" for no attribute.
func (f FormField) AutocompleteToken() string {
	if !autocompleteType(f.Type) && f.Type != FieldTypeSelect {
		return ""
	}
	if t := normAutocomplete(f.Autocomplete); t != "" {
		return t
	}
	return inferAutocomplete(f)
}

var acInfer = map[string]string{
	"name": "name", "full_name": "name", "fullname": "name", "your_name": "name",
	"first_name": "given-name", "firstname": "given-name", "given_name": "given-name",
	"last_name": "family-name", "lastname": "family-name", "surname": "family-name", "family_name": "family-name",
	"company": "organization", "company_name": "organization", "organization": "organization", "organisation": "organization",
	"job_title": "organization-title",
	"address":   "street-address", "street_address": "street-address",
	"city": "address-level2", "town": "address-level2",
	"postcode": "postal-code", "postal_code": "postal-code", "zip": "postal-code", "zip_code": "postal-code", "zipcode": "postal-code",
	"country": "country-name",
	"email":   "email", "email_address": "email",
	"phone": "tel", "telephone": "tel", "tel": "tel", "mobile": "tel",
}

// inferAutocomplete guesses only from the type and exact, unambiguous names.
func inferAutocomplete(f FormField) string {
	name := strings.ToLower(f.Name)
	switch f.Type {
	case FieldTypeEmail:
		return "email"
	case FieldTypePhone:
		return "tel"
	case FieldTypeURL:
		switch name {
		case "website", "url", "homepage":
			return "url"
		}
	case FieldTypeSelect:
		if name == "country" {
			return "country-name"
		}
	case FieldTypeText, FieldTypeTextarea:
		return acInfer[name]
	}
	return ""
}
