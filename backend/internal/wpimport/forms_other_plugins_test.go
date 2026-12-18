package wpimport

import (
	"os"
	"slices"
	"strings"
	"testing"
)

// Each fixture is the body WordPress 7.2 returns over REST (edit context) for a
// page holding one form of a plugin the import does not convert. The form must
// be reported, and its labels, options and button must not stay behind as
// loose text on the new page.
func TestConvertReportsFormsOfOtherPlugins(t *testing.T) {
	for _, tc := range []struct {
		file, plugin, intro string
		gone                []string
	}{
		{"page-forminator.html", "Forminator", "We take away clippings", []string{"How much green waste?", "Book a pickup", "Edit form", "Branches"}},
		{"page-everest.html", "Everest Forms", "Neat hedges, all year.", []string{"How tall is the hedge?", "Book the trim", "Take the clippings away", "Phone"}},
		{"page-kadence.html", "Kadence Blocks", "A plan for a greener lawn", []string{"Lawn size", "Request my plan", "Tell us about your lawn"}},
		{"page-spectra.html", "Spectra", "Book a one hour design consult", []string{"Garden size", "Book my consult", "Thanks, our designer will call", "There has been some error"}},
		{"page-mc4wp.html", "MC4WP", "Seasonal garden tips", []string{"Email address", "Leave this field empty"}},
		{"page-metform.html", "MetForm", "Overhanging branches", []string{"What needs doing?", "Send enquiry"}},
	} {
		b, err := os.ReadFile("testdata/forms/" + tc.file)
		if err != nil {
			t.Fatal(err)
		}
		c := Convert(string(b), false)
		if !slices.Contains(c.Forms, tc.plugin) {
			t.Errorf("%s: forms removed = %v, want %s reported", tc.file, c.Forms, tc.plugin)
		}
		if !strings.Contains(c.HTML, tc.intro) {
			t.Errorf("%s: the page text before the form is gone: %q", tc.file, c.HTML)
		}
		for _, g := range tc.gone {
			if strings.Contains(c.HTML, g) {
				t.Errorf("%s: %q left behind as text: %q", tc.file, g, c.HTML)
			}
		}
	}
}

// From a WXR file these forms are a shortcode or a block comment.
func TestConvertReportsShortcodesOfOtherFormPlugins(t *testing.T) {
	for body, plugin := range map[string]string{
		`<p>Pickups.</p>[forminator_form id="33"]`:                               "Forminator",
		`<p>Sign up.</p>[mc4wp_form id="40"]`:                                    "MC4WP",
		`<p>Trees.</p>[metform form_id="36"]`:                                    "MetForm",
		`<p>Hedges.</p><!-- wp:everest-forms/form-selector {"formId":"31"} /-->`: "Everest Forms",
	} {
		c := Convert(formBlocksToShortcodes(body), true)
		if !slices.Contains(c.Forms, plugin) {
			t.Errorf("%q: forms removed = %v, want %s", body, c.Forms, plugin)
		}
	}
}

// A form no marker names is still a lost form: it is removed and reported,
// not left as loose labels. Search forms and the forms other steps import
// are left alone.
func TestConvertReportsUnknownForms(t *testing.T) {
	c := Convert(`<p>Call or write.</p><form class="acme-form" method="post"><label>Your name <input type="text" name="acme_name"></label><button>Send it</button></form>`, false)
	if !slices.Contains(c.Forms, otherFormPlugin) || strings.Contains(c.HTML, "Your name") || strings.Contains(c.HTML, "Send it") {
		t.Errorf("unknown form: forms %v, html %q", c.Forms, c.HTML)
	}
	for name, body := range map[string]string{
		"search block": `<form role="search" method="get" class="wp-block-search"><label>Search</label><input type="search" name="s"><button>Search</button></form>`,
		"search box":   `<form method="get" action="/"><input type="text" name="s"><input type="submit" value="Go"></form>`,
		"elementor":    `<form class="elementor-form" method="post"><input type="text" name="form_fields[name]"></form>`,
		"divi":         `<form class="et_pb_contact_form clearfix" method="post"><input type="text" name="et_pb_contact_name_0"></form>`,
		"protected":    `<form action="/wp-login.php?action=postpass" class="post-password-form" method="post"><input name="post_password" type="password"></form>`,
		"buttons only": `<form method="post"><input type="hidden" name="x" value="1"><button>Add to cart</button></form>`,
	} {
		if c := Convert(body, false); len(c.Forms) != 0 {
			t.Errorf("%s: forms removed = %v, want none", name, c.Forms)
		}
	}
}

// An Elementor layout read from _elementor_data drops the MetForm widget: the
// page lost a form, and the scan says so as for any other form plugin.
func TestScanElementorMetFormIsAForm(t *testing.T) {
	data := `[{"id":"a1","elType":"section","settings":{},"elements":[{"id":"b2","elType":"column","settings":{},"elements":[` +
		`{"id":"c3","elType":"widget","widgetType":"text-editor","settings":{"editor":"<p>Tell us about your trees.</p>"}},` +
		`{"id":"c4","elType":"widget","widgetType":"metform","settings":{"mf_form_id":"36"}}]}]}]`
	d := &Dump{RawBodies: true, Items: []Item{{ID: "37", Type: "page", Status: "publish", Title: "Tree Pruning", Content: "Tell us about your trees.",
		Meta: map[string]string{elementorDataKey: data, elementorEditModeKey: "builder"}}}}
	r := Scan(d, "test")
	if len(r.LowFidelity) != 1 || !strings.Contains(r.LowFidelity[0].Reason, "form removed: MetForm (recreate it with Hatamoto forms)") {
		t.Errorf("review = %+v, want the MetForm form reported", r.LowFidelity)
	}
	if !slices.Contains(r.Forms, "MetForm") {
		t.Errorf("forms = %v, want MetForm on the scan's Forms line", r.Forms)
	}
}
