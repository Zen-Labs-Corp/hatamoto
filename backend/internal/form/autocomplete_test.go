package form

import (
	"strings"
	"testing"

	"hatamoto.dev/core/internal/jsonx"
)

func autocompleteProblem(s string) (msg string) {
	checkAutocomplete(s, func(m string) { msg = m })
	return msg
}

func TestAutocompleteProblem(t *testing.T) {
	t.Parallel()
	valid := []string{"email", "off", "ON", "section-a shipping street-address", "work email", "billing tel", "  Given-Name "}
	for _, s := range valid {
		if m := autocompleteProblem(s); m != "" {
			t.Errorf("%q refused: %s", s, m)
		}
	}
	invalid := []string{"emial", "work name", "email work", "cc-number", "new-password", "current-password",
		"one-time-code", "email webauthn", "section-", "", strings.Repeat("a", 201)}
	for _, s := range invalid {
		if autocompleteProblem(s) == "" {
			t.Errorf("%q accepted", s)
		}
	}
}

func TestAutocompleteToken(t *testing.T) {
	t.Parallel()
	rows := map[string]string{
		"name": "name", "full_name": "name", "fullname": "name", "your_name": "name",
		"first_name": "given-name", "firstname": "given-name", "given_name": "given-name",
		"last_name": "family-name", "lastname": "family-name", "surname": "family-name", "family_name": "family-name",
		"company": "organization", "company_name": "organization", "organization": "organization", "organisation": "organization",
		"job_title": "organization-title", "address": "street-address", "street_address": "street-address",
		"city": "address-level2", "town": "address-level2",
		"postcode": "postal-code", "postal_code": "postal-code", "zip": "postal-code", "zip_code": "postal-code", "zipcode": "postal-code",
		"country": "country-name", "email": "email", "email_address": "email",
		"phone": "tel", "telephone": "tel", "tel": "tel", "mobile": "tel",
		"Full_Name": "name",
		"title":     "", "role": "", "message": "", "budget": "",
	}
	for name, want := range rows {
		for _, typ := range []string{FieldTypeText, FieldTypeTextarea} {
			if got := (FormField{Type: typ, Name: name}).AutocompleteToken(); got != want {
				t.Errorf("%s %q = %q, want %q", typ, name, got, want)
			}
		}
	}
	cases := []struct {
		f    FormField
		want string
	}{
		{FormField{Type: FieldTypeEmail, Name: "x"}, "email"},
		{FormField{Type: FieldTypePhone, Name: "x"}, "tel"},
		{FormField{Type: FieldTypeURL, Name: "website"}, "url"},
		{FormField{Type: FieldTypeURL, Name: "link"}, ""},
		{FormField{Type: FieldTypeSelect, Name: "country"}, "country-name"},
		{FormField{Type: FieldTypeSelect, Name: "city"}, ""},
		{FormField{Type: FieldTypeDate, Name: "name"}, ""},
		{FormField{Type: FieldTypeNumber, Name: "zip"}, ""},
		{FormField{Type: FieldTypeHidden, Name: "email"}, ""},
		{FormField{Type: FieldTypeConsent, Name: "email"}, ""},
		{FormField{Type: FieldTypeCheckbox, Name: "email"}, ""},
		{FormField{Type: FieldTypeEmail, Name: "x", Autocomplete: "off"}, "off"},
		{FormField{Type: FieldTypeText, Name: "name", Autocomplete: "  Work  EMAIL "}, "work email"},
	}
	for _, c := range cases {
		if got := c.f.AutocompleteToken(); got != c.want {
			t.Errorf("%+v = %q, want %q", c.f, got, c.want)
		}
	}
}

func TestValidateDefinitionAutocomplete(t *testing.T) {
	t.Parallel()
	for _, typ := range []string{FieldTypeConsent, FieldTypeHidden, FieldTypeFile, FieldTypeCheckbox, FieldTypeRadio, FieldTypeHeading, FieldTypeParagraph, FieldTypeDivider} {
		errs := ValidateDefinition([]FormField{{ID: "a", Type: typ, Name: "a", Autocomplete: "email"}})
		found := false
		for _, e := range errs {
			found = found || strings.Contains(e.Message, "no autofill")
		}
		if !found {
			t.Errorf("%s: autocomplete not refused: %v", typ, errs)
		}
	}
	ok := []FormField{{ID: "a", Type: FieldTypeText, Name: "a", Autocomplete: "name"}}
	if errs := ValidateDefinition(ok); len(errs) != 0 {
		t.Errorf("good token refused: %v", errs)
	}
	bad := []FormField{{ID: "a", Type: FieldTypeText, Name: "a", Autocomplete: "cc-number"}}
	if errs := ValidateDefinition(bad); len(errs) != 1 || errs[0].FieldID != "a" {
		t.Errorf("card token: %v", errs)
	}
}

func TestFormFieldAutocompleteJSON(t *testing.T) {
	t.Parallel()
	b, err := jsonx.Marshal(FormField{ID: "a", Type: FieldTypeText, Autocomplete: "name"})
	if err != nil {
		t.Fatal(err)
	}
	var f FormField
	if err := jsonx.Unmarshal(b, &f); err != nil || f.Autocomplete != "name" {
		t.Fatalf("round trip: %v %q", err, f.Autocomplete)
	}
	b, _ = jsonx.Marshal(FormField{ID: "a"})
	if strings.Contains(string(b), "autocomplete") {
		t.Errorf("empty token serialised: %s", b)
	}
}
