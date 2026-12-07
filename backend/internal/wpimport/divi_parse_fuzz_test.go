package wpimport

import "testing"

// FuzzParseDivi feeds arbitrary bodies to the Divi parser: it must not panic
// and the text it keeps never exceeds the input.
func FuzzParseDivi(f *testing.F) {
	f.Add(diviSample)
	f.Add(`<p>[et_pb_section][et_pb_row][et_pb_column type=&#8221;4_4&#8221;]</p><p>[et_pb_text title=&#8221;x %22y%22&#8221;]Hi[/et_pb_text]</p>[/et_pb_column][/et_pb_row]`)
	f.Add(`[et_pb_contact_form title="T"][et_pb_contact_field field_id="a" /][/et_pb_contact_form] [/et_pb_text] [et_pb_text a=`)
	f.Add("")
	f.Fuzz(func(t *testing.T, s string) {
		root, _, _ := parseDivi(s)
		total := 0
		var walk func(*diviNode)
		walk = func(n *diviNode) {
			total += len(n.Inner)
			for _, v := range n.Attrs {
				total += len(v)
			}
			if n.Name != "" {
				_ = diviFormID(n)
			}
			for _, k := range n.Kids {
				walk(k)
			}
		}
		walk(root)
		if total > len(s) {
			t.Fatalf("kept %d bytes from %d", total, len(s))
		}
	})
}
