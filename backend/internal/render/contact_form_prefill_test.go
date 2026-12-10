package render

import (
	"strings"
	"testing"
)

func prefillFields() []FormField {
	return []FormField{
		{Name: "when", Label: "When", Type: "date", Value: "2027-05-01"},
		{Name: "kind", Label: "Kind", Type: "select", Value: "garden", Options: []FormOption{{Value: "house", Label: "House"}, {Value: "garden", Label: "Garden"}}},
		{Name: "size", Label: "Size", Type: "radio", Value: "big", Options: []FormOption{{Value: "small", Label: "Small"}, {Value: "big", Label: "Big"}}},
		{Name: "note", Label: "Note", Type: "textarea", Value: "hello"},
		{Name: "ok", Label: "OK", Type: "checkbox", Value: "true"},
		{Name: "evil", Label: "Evil", Type: "text", Value: "\"><script>"},
		{Name: "plain", Label: "Plain", Type: "text"},
		{Name: "plainbox", Label: "Box", Type: "checkbox"},
	}
}

func checkPrefill(t *testing.T, out string) {
	t.Helper()
	for _, want := range []string{
		`type="date" value="2027-05-01"`,
		`<option value="garden" selected>`,
		`value="big" checked>`,
		`>hello</textarea>`,
		`name="ok" value="true" checked>`,
		`value="&#34;&gt;&lt;script&gt;"`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q\n%s", want, out)
		}
	}
	for _, bad := range []string{"<script>", `<option value="house" selected>`, `value="small" checked`, `name="plainbox" value="true" checked`, `name="plain" type="text" value=`} {
		if strings.Contains(out, bad) {
			t.Errorf("unexpected %q\n%s", bad, out)
		}
	}
}

func TestContactFormSectionPrefill(t *testing.T) {
	e, err := New(Options{})
	if err != nil {
		t.Fatal(err)
	}
	v := minimalView()
	v.Forms = map[string]FormView{"enquire": {Slug: "enquire", Name: "E", Fields: prefillFields()}}
	v.Sections = []Section{{ID: "s", Type: "contact_form", Content: map[string]any{"form_slug": "enquire"}}}
	var buf strings.Builder
	if err := e.RenderPage(&buf, v); err != nil {
		t.Fatal(err)
	}
	checkPrefill(t, mainInner(t, buf.String()))
}

func TestFormWidgetPrefill(t *testing.T) {
	v := minimalView()
	v.Doc = dataDoc(t, "form")
	v.Forms = map[string]FormView{"contact": {Slug: "contact", Name: "E", Fields: prefillFields()}}
	checkPrefill(t, renderWithData(t, nil, v, false))
}
