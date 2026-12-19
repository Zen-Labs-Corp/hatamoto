package wpimport

import "testing"

// Elementor writes isInner as true or false, but some real sites hold the text
// "1" in it. No value of this flag may cost the page.
func TestElementorIsInnerOfAnyType(t *testing.T) {
	for _, v := range []string{`""`, `null`, `0`, `"1"`, `"true"`, `true`, `[]`} {
		els, err := parseElementorData(`[{"id":"a1","elType":"container","isInner":` + v + `,"settings":[],"elements":[{"id":"b1","elType":"widget","widgetType":"heading","isInner":` + v + `,"settings":{"title":"Kettles"},"elements":[]}]}]`)
		if err != nil || len(els) != 1 || len(els[0].Elements) != 1 {
			t.Errorf("isInner %s: %v, %d elements: the whole page is lost", v, err, len(els))
			continue
		}
		if want := v == `"1"` || v == `"true"` || v == `true`; els[0].IsInner != want {
			t.Errorf("isInner %s read as %v", v, els[0].IsInner)
		}
	}
}
