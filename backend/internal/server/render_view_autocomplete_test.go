package server

import (
	"testing"

	"hatamoto.dev/core/internal/form"
)

func TestFormViewAutocomplete(t *testing.T) {
	t.Parallel()
	v := formView(&form.Form{Fields: []form.FormField{
		{ID: "1", Name: "contact", Type: form.FieldTypeEmail},
		{ID: "2", Name: "full_name", Type: form.FieldTypeText},
		{ID: "3", Name: "x", Type: form.FieldTypeText, Autocomplete: "off"},
		{ID: "4", Name: "agree", Type: form.FieldTypeConsent},
		{ID: "5", Name: "note", Type: form.FieldTypeTextarea},
	}}, nil)
	want := map[string]string{"contact": "email", "full_name": "name", "x": "off", "agree": "", "note": ""}
	for _, f := range v.Fields {
		if f.Autocomplete != want[f.Name] {
			t.Errorf("%s: Autocomplete %q, want %q", f.Name, f.Autocomplete, want[f.Name])
		}
	}
}
