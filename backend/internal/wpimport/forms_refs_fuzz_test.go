package wpimport

import "testing"

// FuzzScanFormRefs feeds arbitrary page bodies to the reference scanner: it
// must not panic and every ref it returns has a plugin and an id.
func FuzzScanFormRefs(f *testing.F) {
	f.Add(`[contact-form-7 id="7"] [gravityform id=3] [wpforms id='12'] [ninja_form id=5]`)
	f.Add(`<div id="wpcf7-f7-p2-o1"></div><div id="gform_wrapper_3"></div><form id="wpforms-form-12"></form><div id="nf-form-5-cont">`)
	f.Add(`[contact-form-7 7 "Title"] [/wpforms] [wpforms id=`)
	f.Add("")
	f.Fuzz(func(t *testing.T, body string) {
		for _, r := range scanFormRefs(body) {
			if r.Plugin == "" || r.ID == "" {
				t.Fatalf("empty ref %+v", r)
			}
		}
	})
}
