package wpimport

import (
	"os"
	"testing"
)

// FuzzFormsFromHTML feeds arbitrary markup to the page form reader. A page of
// another site is untrusted: it must never panic and always stay within the
// field cap.
func FuzzFormsFromHTML(f *testing.F) {
	for _, name := range []string{"page-cf7.html", "page-gf.html", "page-wpforms.html"} {
		if b, err := os.ReadFile("testdata/forms/" + name); err == nil {
			f.Add(string(b))
		}
	}
	f.Add(`<div class="nf-form-cont" id="nf-form-5-cont"><input name="a"></div>`)
	f.Add("")
	f.Fuzz(func(t *testing.T, doc string) {
		for _, sf := range FormsFromHTML(doc) {
			if len(sf.Mapped.Fields) > cf7MaxFields {
				t.Fatalf("%d fields", len(sf.Mapped.Fields))
			}
		}
	})
}
