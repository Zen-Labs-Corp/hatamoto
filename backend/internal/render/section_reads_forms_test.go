package render

import (
	"io/fs"
	"strings"
	"testing"
	"testing/fstest"
)

// A theme whose only .Forms read is in one of its own sections still gets
// the form map, and the section renders the form from .Page.Forms.
func TestSectionOnlyFormsRead(t *testing.T) {
	t.Parallel()
	layer := fstest.MapFS{
		"theme.json": {Data: []byte(`{"name":"sf","version":"1"}`)},
		"sections/newsletter.html": {Data: []byte(`{{define "section-newsletter"}}` +
			`{{with index .Page.Forms "newsletter"}}<form data-slug="{{.Slug}}">{{.Name}}</form>{{end}}{{end}}`)},
	}
	e, err := New(Options{Layers: []fs.FS{layer}})
	if err != nil {
		t.Fatal(err)
	}
	if !e.ReadsForms() {
		t.Fatal("ReadsForms() = false, want true for a section that reads .Page.Forms")
	}
	v := minimalView()
	v.Forms = map[string]FormView{"newsletter": {Slug: "newsletter", Name: "Join"}}
	v.Sections = []Section{{ID: "s", Type: "newsletter"}}
	if out := renderToString(t, e, v); !strings.Contains(out, `<form data-slug="newsletter">Join</form>`) {
		t.Errorf("section form missing:\n%s", out)
	}
}

// The embedded default ships contact_form, which reads .Page.Forms; the
// server loads that form by slug, so it alone must not switch the query on.
func TestDefaultThemeDoesNotReadForms(t *testing.T) {
	t.Parallel()
	e, err := New(Options{})
	if err != nil {
		t.Fatal(err)
	}
	if e.ReadsForms() {
		t.Error("ReadsForms() = true for the embedded default, want false")
	}
}
