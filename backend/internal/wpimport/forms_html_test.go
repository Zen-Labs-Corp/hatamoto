package wpimport

import (
	"os"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/form"
)

func pageForms(t *testing.T, name string) []SourceForm {
	t.Helper()
	b, err := os.ReadFile("testdata/forms/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return FormsFromHTML(string(b))
}

// wantFields checks type, label and required per field name.
func wantFields(t *testing.T, m MappedForm, want map[string][3]any) {
	t.Helper()
	if len(m.Fields) != len(want) {
		t.Errorf("fields = %d, want %d: %+v", len(m.Fields), len(want), m.Fields)
	}
	for name, w := range want {
		f := fieldByName(m, name)
		if f == nil || f.Type != w[0] || f.Label != w[1] || f.Required != w[2] {
			t.Errorf("%s = %+v, want %v", name, f, w)
		}
	}
	if errs := form.ValidateDefinitionStrict(m.Fields); len(errs) != 0 {
		t.Errorf("definition errors: %v", errs)
	}
}

func TestFormsFromHTMLCF7(t *testing.T) {
	forms := pageForms(t, "page-cf7.html")
	if len(forms) != 1 {
		t.Fatalf("forms = %d", len(forms))
	}
	sf := forms[0]
	if sf.Plugin != PluginCF7 || sf.ID != "7" || sf.Via != ViaPage || sf.Mapped.Submit != "Send" || sf.Mapped.Settings.NotifyEmail != nil {
		t.Errorf("form = %+v", sf)
	}
	wantFields(t, sf.Mapped, map[string][3]any{
		"your_name":    {form.FieldTypeText, "Your name (required)", true},
		"your_email":   {form.FieldTypeEmail, "Your email", false},
		"topic":        {form.FieldTypeSelect, "Topic", false},
		"via":          {form.FieldTypeRadio, "Contact me by", false},
		"your_message": {form.FieldTypeTextarea, "Message", false},
	})
	if f := fieldByName(sf.Mapped, "topic"); len(f.Options) != 2 || f.Options[0].Value != "Sales" {
		t.Errorf("topic options = %+v", f.Options)
	}
	if f := fieldByName(sf.Mapped, "your_email"); f.Placeholder != "you@example.com" {
		t.Errorf("placeholder = %q", f.Placeholder)
	}
	if got := sf.Mapped.FieldNames["your-name"]; got != "your_name" {
		t.Errorf("FieldNames = %v", sf.Mapped.FieldNames)
	}
	if !strings.Contains(strings.Join(sf.Mapped.Notes, "|"), "notifications go to the site admin") {
		t.Errorf("notes = %v", sf.Mapped.Notes)
	}
}

func TestFormsFromHTMLGF(t *testing.T) {
	forms := pageForms(t, "page-gf.html")
	if len(forms) != 1 || forms[0].Plugin != PluginGF || forms[0].ID != "3" {
		t.Fatalf("forms = %+v", forms)
	}
	m := forms[0].Mapped
	if m.Submit != "Submit enquiry" {
		t.Errorf("submit = %q", m.Submit)
	}
	wantFields(t, m, map[string][3]any{
		"full_name":     {form.FieldTypeText, "Full name", true},
		"email_address": {form.FieldTypeEmail, "Email address", false},
		"interests":     {form.FieldTypeCheckbox, "Interests", true},
		"comments":      {form.FieldTypeTextarea, "Comments", false},
	})
	if f := fieldByName(m, "interests"); len(f.Options) != 2 || f.Options[1].Label != "Events" {
		t.Errorf("interests options = %+v", f.Options)
	}
}

func TestFormsFromHTMLWPForms(t *testing.T) {
	forms := pageForms(t, "page-wpforms.html")
	if len(forms) != 1 || forms[0].Plugin != PluginWPForms || forms[0].ID != "12" {
		t.Fatalf("forms = %+v", forms)
	}
	m := forms[0].Mapped
	if m.Submit != "Send feedback" {
		t.Errorf("submit = %q", m.Submit)
	}
	wantFields(t, m, map[string][3]any{
		"name":    {form.FieldTypeText, "Name", true},
		"email":   {form.FieldTypeEmail, "Email", false},
		"rating":  {form.FieldTypeSelect, "Rating", false},
		"updates": {form.FieldTypeCheckbox, "Updates", true},
	})
	// The box keeps its own words under the field's label.
	if f := fieldByName(m, "updates"); len(f.Options) != 1 || f.Options[0].Label != "Subscribe to updates" {
		t.Errorf("updates options = %+v, want the one choice kept", f.Options)
	}
}

func TestFormsFromHTMLNoFieldsAndNoise(t *testing.T) {
	forms := FormsFromHTML(`<div class="nf-form-cont" id="nf-form-5-cont"><div class="nf-loading-spinner"></div></div>
		<div class="wpcf7" id="nonsense"><input name="x"></div>
		<div class="wpforms-container" id="wpforms-9"></div><div class="wpforms-container" id="wpforms-9"></div>`)
	if len(forms) != 2 || forms[0].Plugin != PluginNinja || forms[0].ID != "5" || len(forms[0].Mapped.Fields) != 0 || forms[1].ID != "9" {
		t.Fatalf("forms = %+v", forms)
	}
	if FormsFromHTML("") != nil || FormsFromHTML("<p>no forms</p>") != nil {
		t.Error("page without forms must give none")
	}
}

func TestFormsFromHTMLCaps(t *testing.T) {
	var b strings.Builder
	b.WriteString(`<div class="wpcf7" id="wpcf7-f1-p1-o1">`)
	for i := range 80 {
		b.WriteString(`<input type="text" name="f` + string(rune('a'+i%26)) + string(rune('a'+i/26)) + `">`)
	}
	b.WriteString(`</div>`)
	forms := FormsFromHTML(b.String())
	if len(forms) != 1 || len(forms[0].Mapped.Fields) != cf7MaxFields || len(forms[0].Mapped.Dropped) != 20 {
		t.Fatalf("fields=%d dropped=%d", len(forms[0].Mapped.Fields), len(forms[0].Mapped.Dropped))
	}
}

// Anti-spam plugins add hidden trap controls to every form: CleanTalk a bare
// text input with the class apbct_special_field, Akismet a hidden container.
// Rebuilt from the page, the form must not turn them into visible fields.
func TestFormsFromHTMLSkipsAntiSpamTraps(t *testing.T) {
	forms := pageForms(t, "page-gf-antispam.html")
	if len(forms) != 1 {
		t.Fatalf("forms = %+v", forms)
	}
	wantFields(t, forms[0].Mapped, map[string][3]any{
		"full_name":     {form.FieldTypeText, "Full name", true},
		"email_address": {form.FieldTypeEmail, "Email address", false},
		"interests":     {form.FieldTypeCheckbox, "Interests", true},
		"comments":      {form.FieldTypeTextarea, "Comments", false},
	})
}
