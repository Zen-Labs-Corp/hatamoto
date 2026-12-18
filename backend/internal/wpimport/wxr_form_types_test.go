package wpimport

import (
	"os"
	"slices"
	"strings"
	"testing"
)

// An "All content" export of a site with Ninja Forms, Formidable, Everest
// Forms, Forminator, MetForm and MC4WP holds their forms, settings and
// entries as posts. None of them is a page: before, the scan offered them as
// content types and the import published "Email Notification" with
// Formidable's notification settings, and one empty page per Ninja Forms entry.
func TestWXRLeavesFormPluginTypesOut(t *testing.T) {
	f, err := os.Open("testdata/forms/form-plugin-types.wxr.xml")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	d, err := ParseWXR(f, WXROptions{})
	if err != nil {
		t.Fatal(err)
	}
	var types []string
	for _, it := range d.Items {
		types = append(types, it.Type)
	}
	if !slices.Equal(types, []string{"page"}) {
		t.Errorf("item types = %v, want only the page", types)
	}
	if len(d.Detect.CustomTypes) != 0 {
		t.Errorf("custom types = %+v", d.Detect.CustomTypes)
	}
	if rep := Scan(d, "test"); len(rep.CustomTypes) != 0 {
		t.Errorf("scan offers %v as content types", rep.CustomTypes)
	}
	var notes []string
	for _, w := range d.Warnings {
		if strings.Contains(w, "form entr") || strings.Contains(w, "metform") || strings.Contains(w, "forminator") || strings.Contains(w, "everest") {
			notes = append(notes, w)
		}
	}
	if !slices.Equal(notes, []string{"2 form entries in the file left out: entries are not pages"}) {
		t.Errorf("warnings = %q", d.Warnings)
	}
}

// Over REST the same types are skipped: Everest Forms and Kadence Blocks show
// theirs in the REST API.
func TestSkipTypeFormPlugins(t *testing.T) {
	for _, typ := range []string{"everest_form", "kadence_form", "nf_sub", "frm_form_actions", "mc4wp-form", "metform-form", "forminator_forms"} {
		if !skipType(typ) {
			t.Errorf("%s is imported as content", typ)
		}
	}
	if skipType("event") {
		t.Error("an ordinary custom type is skipped")
	}
}
