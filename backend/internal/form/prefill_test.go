package form

import (
	"hatamoto.dev/core/internal/jsonx"
	"strings"
	"testing"
)

func TestPrefillJSONRoundTrip(t *testing.T) {
	t.Parallel()
	b, err := jsonx.Marshal(FormField{ID: "a", Type: FieldTypeDate})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "prefill") {
		t.Errorf("unset prefill serialised: %s", b)
	}
	b, err = jsonx.Marshal(FormField{ID: "a", Type: FieldTypeDate, Prefill: &PrefillSpec{Param: "date"}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"prefill":{"param":"date"}`) {
		t.Errorf("prefill missing: %s", b)
	}
	var back FormField
	if err := jsonx.Unmarshal(b, &back, jsonx.StoredLoose); err != nil {
		t.Fatal(err)
	}
	if back.Prefill == nil || back.Prefill.Param != "date" {
		t.Errorf("round trip = %+v", back.Prefill)
	}
}

func TestPrefillValue(t *testing.T) {
	t.Parallel()
	opts := []FieldOption{{Value: "garden", Label: "Garden"}, {Value: "hall", Label: "Hall"}}
	maxLen := 5
	pattern := "^[a-z]+$"
	num := func(min, max int) *FieldValidation { return &FieldValidation{Min: &min, Max: &max} }
	tests := []struct {
		name string
		f    FormField
		raw  string
		want string
		ok   bool
	}{
		{"date ok", FormField{Type: FieldTypeDate}, "2027-05-01", "2027-05-01", true},
		{"date bad", FormField{Type: FieldTypeDate}, "2027-13-40", "", false},
		{"select listed", FormField{Type: FieldTypeSelect, Options: opts}, "garden", "garden", true},
		{"select unlisted", FormField{Type: FieldTypeSelect, Options: opts}, "attic", "", false},
		{"radio listed", FormField{Type: FieldTypeRadio, Options: opts}, "hall", "hall", true},
		{"text over max length", FormField{Type: FieldTypeText, Validation: &FieldValidation{MaxLength: &maxLen}}, "abcdefg", "", false},
		{"text pattern miss", FormField{Type: FieldTypeText, Validation: &FieldValidation{Pattern: &pattern}}, "ABC", "", false},
		{"text trimmed", FormField{Type: FieldTypeText}, "  hi ", "hi", true},
		{"textarea", FormField{Type: FieldTypeTextarea}, "a note", "a note", true},
		{"number ok", FormField{Type: FieldTypeNumber}, "12", "12", true},
		{"number fraction", FormField{Type: FieldTypeNumber}, "1.5", "1.5", true},
		{"number overflow", FormField{Type: FieldTypeNumber}, "1e400", "", false},
		{"number out of range", FormField{Type: FieldTypeNumber, Validation: num(1, 10)}, "11", "", false},
		{"email ok", FormField{Type: FieldTypeEmail}, "a@example.com", "a@example.com", true},
		{"email free blocked", FormField{Type: FieldTypeEmail, BlockFreeEmail: true}, "a@" + FreeEmailDomains()[0], "", false},
		{"email free allowed", FormField{Type: FieldTypeEmail}, "a@" + FreeEmailDomains()[0], "a@" + FreeEmailDomains()[0], true},
		{"tickbox 1", FormField{Type: FieldTypeCheckbox}, "1", "true", true},
		{"tickbox YES", FormField{Type: FieldTypeCheckbox}, "YES", "true", true},
		{"tickbox maybe", FormField{Type: FieldTypeCheckbox}, "maybe", "", false},
		{"tickbox with options", FormField{Type: FieldTypeCheckbox, Options: opts}, "garden", "", false},
		{"file", FormField{Type: FieldTypeFile}, "x", "", false},
		{"consent", FormField{Type: FieldTypeConsent}, "yes", "", false},
		{"hidden", FormField{Type: FieldTypeHidden}, "x", "", false},
		{"heading", FormField{Type: FieldTypeHeading}, "x", "", false},
		{"blank", FormField{Type: FieldTypeText}, "   ", "", false},
		{"over the cap is dropped, not cut", FormField{Type: FieldTypeText}, strings.Repeat("a", 600), "", false},
		{"at the cap is kept", FormField{Type: FieldTypeText}, strings.Repeat("a", 500), strings.Repeat("a", 500), true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, ok := PrefillValue(tc.f, tc.raw)
			if got != tc.want || ok != tc.ok {
				t.Errorf("PrefillValue = (%q, %v), want (%q, %v)", got, ok, tc.want, tc.ok)
			}
		})
	}
}

func TestReservedParam(t *testing.T) {
	t.Parallel()
	for _, n := range []string{"page", " submitted ", "form_error"} {
		if !ReservedParam(n) {
			t.Errorf("ReservedParam(%q) = false", n)
		}
	}
	if ReservedParam("date") {
		t.Error("ReservedParam(date) = true")
	}
}
