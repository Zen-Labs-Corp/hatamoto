package wpimport

import (
	"strings"
	"testing"

	"hatamoto.dev/core/internal/form"
)

func TestMapElementorForm(t *testing.T) {
	m := MapElementorForm(map[string]any{
		"button_text":     "Send it",
		"success_message": "<p>Thanks</p>",
		"email_to":        "someone@example.com",
		"form_fields": []any{
			map[string]any{"field_type": "text", "field_label": "Name", "_id": "name", "required": "true", "placeholder": "Your name"},
			map[string]any{"field_type": "email", "field_label": "Email", "custom_id": "mail"},
			map[string]any{"field_type": "select", "field_label": "Topic", "_id": "t1", "field_options": "One|1\nTwo\n\nThree|3"},
			map[string]any{"field_type": "tel", "field_label": "Phone", "_id": "p1"},
			map[string]any{"field_type": "acceptance", "field_label": "I agree", "_id": "ok", "required": "yes"},
			map[string]any{"field_type": "upload", "field_label": "CV", "_id": "up"},
		},
	})
	if len(m.Fields) != 5 {
		t.Fatalf("fields = %d: %+v", len(m.Fields), m.Fields)
	}
	if f := m.Fields[0]; f.Type != "text" || !f.Required || f.Placeholder != "Your name" || f.Name != "name" {
		t.Errorf("text field: %+v", f)
	}
	if m.Fields[1].Required || m.Fields[1].Name != "mail" {
		t.Errorf("email field: %+v", m.Fields[1])
	}
	opts := m.Fields[2].Options
	if len(opts) != 3 || opts[0] != (form.FieldOption{Label: "One", Value: "1"}) || opts[1] != (form.FieldOption{Label: "Two", Value: "Two"}) {
		t.Errorf("options: %+v", opts)
	}
	if m.Fields[3].Type != form.FieldTypePhone || m.Fields[4].Type != form.FieldTypeConsent || !m.Fields[4].Required {
		t.Errorf("tel/acceptance: %+v %+v", m.Fields[3], m.Fields[4])
	}
	if m.Submit != "Send it" || m.Settings.SuccessMessage != "Thanks" {
		t.Errorf("submit %q message %q", m.Submit, m.Settings.SuccessMessage)
	}
	if len(m.Dropped) != 1 || !strings.Contains(m.Dropped[0], "upload") {
		t.Errorf("dropped: %v", m.Dropped)
	}
	if m.Settings.NotifyEmail != nil {
		t.Errorf("notification recipient imported: %v", *m.Settings.NotifyEmail)
	}
}

func TestElementorFormsFromItems(t *testing.T) {
	const data = `[{"id":"s1","elType":"section","elements":[{"id":"c1","elType":"column","elements":[
		{"id":"w1","elType":"widget","widgetType":"form","settings":{"form_name":"Contact","form_fields":[{"field_type":"text","field_label":"Name","_id":"n"}]}},
		{"id":"w2","elType":"widget","widgetType":"heading","settings":{}}]}]}]`
	const data2 = `[{"id":"w9","elType":"widget","widgetType":"form","settings":[]}]`
	items := []Item{
		{ID: "10", Title: "Home", Meta: map[string]string{elementorDataKey: data, elementorEditModeKey: "builder"}},
		{ID: "11", Title: "Other", Meta: map[string]string{elementorDataKey: data2, elementorEditModeKey: "builder"}},
		{ID: "12", Title: "Broken", Meta: map[string]string{elementorDataKey: `[{"id":`}},
		{ID: "13", Title: "None"},
	}
	got := elementorForms(items)
	if len(got) != 2 {
		t.Fatalf("forms = %d: %+v", len(got), got)
	}
	if got[0].ID != "10-w1" || got[0].Title != "Contact" || got[0].Slug != "contact" || got[0].Plugin != PluginElementor || got[0].Via != ViaWXR || len(got[0].Mapped.Fields) != 1 {
		t.Errorf("first: %+v", got[0])
	}
	if got[1].ID != "11-w9" || got[1].Title != "Other form" {
		t.Errorf("second: %+v", got[1])
	}
}
