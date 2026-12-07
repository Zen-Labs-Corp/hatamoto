package wpimport

import (
	"os"
	"strings"
	"testing"
)

// FuzzDiviDoc feeds arbitrary bodies to the flattening and the page doc: no
// panic, no shortcode left in the HTML, and a doc that is built always passes
// the write checks.
func FuzzDiviDoc(f *testing.F) {
	for _, name := range []string{"divi.wxr.xml", "rest-pages.json", "rest-posts.json"} {
		if b, err := os.ReadFile("testdata/divi/" + name); err == nil {
			f.Add(string(b))
		}
	}
	f.Add(diviSample)
	f.Add(diviAboutBody)
	f.Add(`[et_pb_section][et_pb_row][et_pb_column type="4_4"][et_pb_contact_form title="T"][et_pb_contact_field field_id="a" /][/et_pb_contact_form][/et_pb_column][/et_pb_row][/et_pb_section]`)
	f.Add("")
	f.Fuzz(func(t *testing.T, s string) {
		if out := Convert(s, true).HTML; strings.Contains(out, "[et_pb_") {
			t.Fatalf("shortcode left in %q", out)
		}
		root, ok, _ := parseDivi(s)
		if !ok {
			return
		}
		doc, _, reason := diviDoc(root, diviFixtureEnv(nil, nil))
		if reason != "" {
			return
		}
		if err := diviCheckDoc(doc); err != nil {
			t.Fatalf("doc built but does not pass the checks: %v", err)
		}
		for _, h := range diviDocHTML(doc.Nodes) {
			if strings.Contains(h, "[et_pb_") {
				t.Fatalf("Divi shortcode left in the doc: %q", h)
			}
			if c := Convert(h, false); len(c.Shortcodes) > 0 {
				t.Fatalf("shortcode %v left in the doc: %q", c.Shortcodes, h)
			}
		}
	})
}
