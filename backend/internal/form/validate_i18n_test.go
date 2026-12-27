package form

import (
	"strings"
	"testing"

	"hatamoto.dev/core/internal/i18n"
)

func TestValidateMessagesEnglishUnchanged(t *testing.T) {
	t.Parallel()
	opts := []FieldOption{{Value: "a", Label: "A"}}
	long := strings.Repeat("x", maxAnswerRunes+1)
	cases := []struct {
		name  string
		field FormField
		in    any
		want  string
	}{
		{"required", FormField{Name: "n", Label: "Name", Type: FieldTypeText, Required: true}, "", "Name is required"},
		{"required no label", FormField{Name: "n", Type: FieldTypeText, Required: true}, nil, "n is required"},
		{"choose one", FormField{Name: "n", Label: "Pick", Type: FieldTypeSelect, Options: opts}, "z", "Choose one of the listed options for Pick"},
		{"choose listed", FormField{Name: "n", Label: "Pick", Type: FieldTypeCheckbox, Options: opts}, []any{"z"}, "Choose only the listed options for Pick"},
		{"not text", FormField{Name: "n", Label: "Name", Type: FieldTypeText}, 5.0, "Name must be text"},
		{"not file", FormField{Name: "n", Label: "Doc", Type: FieldTypeFile}, "x", "Doc must be a file upload"},
		{"not yes no", FormField{Name: "n", Label: "Ok", Type: FieldTypeCheckbox}, []any{"x"}, "Ok must be yes or no"},
		{"not number", FormField{Name: "n", Label: "Age", Type: FieldTypeNumber}, "x", "Age must be a number"},
		{"out of range", FormField{Name: "n", Label: "Age", Type: FieldTypeNumber, Validation: &FieldValidation{Min: ip(18)}}, "3", "Age is out of range"},
		{"not email", FormField{Name: "n", Label: "Mail", Type: FieldTypeEmail}, "x", "Mail must be a valid email address"},
		{"not url", FormField{Name: "n", Label: "Site", Type: FieldTypeURL}, "x", "Site must be a web address starting with http:// or https://"},
		{"not date", FormField{Name: "n", Label: "Day", Type: FieldTypeDate}, "x", "Day must be a date like 2026-01-31"},
		{"too long", FormField{Name: "n", Label: "Name", Type: FieldTypeText}, long, "Name is too long"},
		{"too short", FormField{Name: "n", Label: "Code", Type: FieldTypeText, Validation: &FieldValidation{MinLength: ip(3)}}, "ab", "Code must be at least 3 characters"},
		{"bad format", FormField{Name: "n", Label: "Code", Type: FieldTypeText, Validation: &FieldValidation{Pattern: sp(`[A-Z]+`)}}, "abc", "Code is not in the expected format"},
		{"work email", FormField{Name: "n", Label: "Mail", Type: FieldTypeEmail, BlockFreeEmail: true}, "a@" + FreeEmailDomains()[0], "Mail must be a work email address"},
		{"consent", FormField{Name: "n", Label: "Terms", Type: FieldTypeConsent}, false, "Terms is required"},
	}
	nlOnly := i18n.NewResolver(i18n.Public(), i18n.Overrides{"nl": {"core.form.required": "[nl] {label} is required"}}).For("es-MX")
	for _, c := range cases {
		for name, ctx := range map[string]SubmitContext{"zero": {}, "no override": {Localizer: nlOnly}} {
			in := map[string]any{"n": c.in}
			_, errs := Validate([]FormField{c.field}, in, ctx)
			if errs["n"] != c.want {
				t.Errorf("%s/%s: got %q, want %q", c.name, name, errs["n"], c.want)
			}
		}
	}
}

func TestValidateMessagesOverride(t *testing.T) {
	t.Parallel()
	l := i18n.NewResolver(i18n.Public(), i18n.Overrides{"nl": {
		"core.form.required":                   "[nl] {label} is required",
		i18n.Key("core.form.too_short", "one"): "[nl] {label} one {n}",
		"core.form.too_short":                  "[nl] {label} other {n}",
	}}).For("nl")
	ctx := SubmitContext{Localizer: l}
	req := FormField{Name: "n", Label: "Name", Type: FieldTypeText, Required: true}
	if _, errs := Validate([]FormField{req}, nil, ctx); errs["n"] != "[nl] Name is required" {
		t.Errorf("required: %q", errs["n"])
	}
	short := FormField{Name: "n", Label: "Code", Type: FieldTypeText, Validation: &FieldValidation{MinLength: ip(3)}}
	if _, errs := Validate([]FormField{short}, map[string]any{"n": "a"}, ctx); errs["n"] != "[nl] Code other 3" {
		t.Errorf("too short: %q", errs["n"])
	}
	// A one-character minimum never fails on a non-empty answer, so the
	// singular form is checked on the localizer directly.
	if got := l.Plural(idTooShort, 1, i18n.A("label", "Code")); got != "[nl] Code one 1" {
		t.Errorf("plural one: %q", got)
	}
	msg := req
	msg.Validation = &FieldValidation{Message: sp("Editor text"), Pattern: sp(`[A-Z]+`)}
	if _, errs := Validate([]FormField{msg}, map[string]any{"n": "abc"}, ctx); errs["n"] != "Editor text" {
		t.Errorf("editor message: %q", errs["n"])
	}
}
