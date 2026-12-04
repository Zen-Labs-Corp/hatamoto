package wpimport

import (
	"errors"
	"os"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/form"
)

func ninjaFixture(t *testing.T) []SourceForm {
	t.Helper()
	f, err := os.Open("testdata/forms/ninja-export.nff")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	forms, err := ParseNinjaExport(f)
	if err != nil {
		t.Fatal(err)
	}
	return forms
}

func TestNinjaExportFixture(t *testing.T) {
	forms := ninjaFixture(t)
	if len(forms) != 1 {
		t.Fatalf("forms = %d", len(forms))
	}
	sf := forms[0]
	m := sf.Mapped
	if sf.Plugin != PluginNinja || sf.Via != ViaExport || sf.Title != "Contact us" || !strings.HasPrefix(sf.ID, "x") {
		t.Errorf("source form = %+v", sf)
	}
	if len(m.Fields) != 5 || m.Submit != "Send message" {
		t.Fatalf("fields=%d submit=%q", len(m.Fields), m.Submit)
	}
	for name, want := range map[string]struct {
		typ      string
		required bool
	}{
		"your_name": {form.FieldTypeText, true}, "email": {form.FieldTypeEmail, true},
		"topic": {form.FieldTypeSelect, false}, "message": {form.FieldTypeTextarea, false}, "terms": {form.FieldTypeConsent, true},
	} {
		f := fieldByName(m, name)
		if f == nil || f.Type != want.typ || f.Required != want.required {
			t.Errorf("%s = %+v, want %+v", name, f, want)
		}
	}
	if f := fieldByName(m, "topic"); len(f.Options) != 2 || f.Options[1].Value != "support" {
		t.Errorf("topic options = %+v", f.Options)
	}
	if len(m.Dropped) != 1 || m.Dropped[0] != "total total" {
		t.Errorf("dropped = %v", m.Dropped)
	}
	if !m.Conditional || m.FieldNames["11"] != "your_name" {
		t.Errorf("conditional=%v names=%v", m.Conditional, m.FieldNames)
	}
	s := m.Settings
	if s.NotifyEmail == nil || *s.NotifyEmail != "team@example.com" {
		t.Errorf("notify = %v", s.NotifyEmail)
	}
	if s.NotifySubject != "New message from {{your_name}}" || s.NotifyReplyTo != "email" {
		t.Errorf("subject=%q replyto=%q", s.NotifySubject, s.NotifyReplyTo)
	}
	if s.SuccessMessage != "Thanks, we will reply soon." || s.SuccessRedirectURL != "/thank-you" {
		t.Errorf("confirmation = %q %q", s.SuccessMessage, s.SuccessRedirectURL)
	}
	notes := strings.Join(m.Notes, "|")
	for _, want := range []string{"1 conditional rules not carried", "captcha", "1 more notifications not carried", "placeholders"} {
		if !strings.Contains(notes, want) {
			t.Errorf("notes %q lack %q", notes, want)
		}
	}
	if errs := form.ValidateDefinitionStrict(m.Fields); len(errs) != 0 {
		t.Errorf("definition errors: %v", errs)
	}
}

func TestNinjaExportSerializedAndFlat(t *testing.T) {
	ser := `a:2:{s:8:"settings";a:1:{s:5:"title";s:4:"Test";}s:6:"fields";a:2:{i:0;a:3:{s:4:"type";s:7:"textbox";s:5:"label";s:4:"Name";s:3:"key";s:4:"name";}i:1;a:2:{s:4:"type";s:6:"submit";s:5:"label";s:2:"Go";}}}`
	forms, err := ParseNinjaExport(strings.NewReader(ser))
	if err != nil || len(forms) != 1 {
		t.Fatalf("forms=%v err=%v", forms, err)
	}
	m := forms[0].Mapped
	if forms[0].Title != "Test" || len(m.Fields) != 1 || m.Fields[0].Name != "name" || m.Submit != "Go" {
		t.Errorf("mapped = %+v", forms[0])
	}
}

func TestNinjaExportRefuses(t *testing.T) {
	for _, in := range []string{"", "plain text", "<html></html>", "a:1:{", "{}", "[]", `{"fields":"x"}`} {
		if _, err := ParseNinjaExport(strings.NewReader(in)); !errors.Is(err, ErrFormFile) {
			t.Errorf("%q: err = %v, want ErrFormFile", in, err)
		}
	}
}

func TestNinjaVisitorOnlyEmail(t *testing.T) {
	forms, err := ParseNinjaExport(strings.NewReader(`{"fields":[{"settings":{"type":"email","key":"e","label":"E"}}],
		"actions":[{"settings":{"type":"email","to":"{field:e}"}}]}`))
	if err != nil {
		t.Fatal(err)
	}
	m := forms[0].Mapped
	if m.Settings.NotifyEmail != nil || !strings.Contains(strings.Join(m.Notes, "|"), "mail the visitor") {
		t.Errorf("notify=%v notes=%v", m.Settings.NotifyEmail, m.Notes)
	}
}
