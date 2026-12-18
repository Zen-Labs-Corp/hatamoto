package wpimport

import (
	"testing"

	"hatamoto.dev/core/internal/form"
)

// WPForms 1.9 and later put a spam trap before a random field: a plain text
// field whose label is made of words from the form ("suburb are Which"),
// hidden by a style rule its script adds. Rebuilt from the page, the form
// must not show it to visitors as a field.
func TestFormsFromHTMLSkipsWPFormsTrap(t *testing.T) {
	forms := pageForms(t, "page-wpforms-trap.html")
	if len(forms) != 1 || forms[0].Plugin != PluginWPForms || forms[0].ID != "11" {
		t.Fatalf("forms = %+v", forms)
	}
	m := forms[0].Mapped
	if m.Submit != "Call me back" {
		t.Errorf("submit = %q", m.Submit)
	}
	wantFields(t, m, map[string][3]any{
		"first":                    {form.FieldTypeText, "First", true},
		"last":                     {form.FieldTypeText, "Last", true},
		"phone_number":             {form.FieldTypeText, "Phone number", true},
		"which_suburb_are_you_in_": {form.FieldTypeRadio, "Which suburb are you in?", false},
		"anything_we_should_know_": {form.FieldTypeTextarea, "Anything we should know?", false},
	})
	for _, f := range m.Fields {
		if f.Label == "suburb are Which" {
			t.Errorf("the spam trap became a field: %+v", f)
		}
	}
}

// A style rule for some other element is not a trap.
func TestHTMLTrapIDsOnlyReadsTheTrapRule(t *testing.T) {
	doc := `<div class="wpforms-container" id="wpforms-3"><form id="wpforms-form-3">
<div id="wpforms-3-field_1-container"><label for="a">Name</label><input id="a" name="wpforms[fields][1]"></div>
<script>document.createTextNode('#wpforms-3-field_1-container { color: red; }')</script>
</form></div>`
	forms := FormsFromHTML(doc)
	if len(forms) != 1 || len(forms[0].Mapped.Fields) != 1 || forms[0].Mapped.Fields[0].Label != "Name" {
		t.Errorf("forms = %+v", forms)
	}
}
