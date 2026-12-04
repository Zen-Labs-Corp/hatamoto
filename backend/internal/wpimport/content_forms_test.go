package wpimport

import (
	"strings"
	"testing"
)

var testFormSlugs = map[string]string{
	"cf7:7": "contact", "gf:3": "gravity", "wpforms:12": "wpf", "ninja:5": "ninja",
}

func TestConvertReplacesPluginShortcodes(t *testing.T) {
	in := `[contact-form-7 id="7" title="Contact"]
[gravityform id=3 title=false]
[gravityforms id="3"]
[wpforms id="12"]
[ninja_form id=5]`
	c := Convert(in, true, WithForms(testFormSlugs))
	for _, slug := range []string{"contact", "gravity", "wpf", "ninja"} {
		if !strings.Contains(c.HTML, `slug=&#34;`+slug+`&#34;`) {
			t.Errorf("slug %s missing in %q", slug, c.HTML)
		}
	}
	if c.FormsImported != 5 || len(c.FormRefs) != 5 || c.FormRefs[1] != "gf:3" {
		t.Errorf("imported=%d refs=%v", c.FormsImported, c.FormRefs)
	}
	if len(c.Shortcodes) != 0 || len(c.Forms) != 0 {
		t.Errorf("replaced shortcodes still reported: %v %v", c.Shortcodes, c.Forms)
	}
}

func TestConvertReplacesRenderedWrappers(t *testing.T) {
	cases := map[string]struct{ html, slug string }{
		"cf7":              {`<div class="wpcf7 no-js" id="wpcf7-f7-p2-o1" lang="en"><form class="wpcf7-form"><input name="x"></form></div>`, "contact"},
		"gf":               {`<div class='gform_wrapper gravity-theme' id='gform_wrapper_3'><form id="gform_3"><input name="input_1"></form></div>`, "gravity"},
		"wpforms":          {`<div class="wpforms-container wpforms-container-full" id="wpforms-12"><form class="wpforms-form" id="wpforms-form-12"></form></div>`, "wpf"},
		"wpforms inner id": {`<div class="wpforms-container"><form class="wpforms-form" id="wpforms-form-12"></form></div>`, "wpf"},
		"ninja":            {`<div id="nf-form-5-cont" class="nf-form-cont"><div class="nf-form-layout"></div></div>`, "ninja"},
	}
	for name, c := range cases {
		got := Convert("<p>Before</p>"+c.html+"<p>After</p>", false, WithForms(testFormSlugs))
		if !strings.Contains(got.HTML, `slug=&#34;`+c.slug+`&#34;`) || strings.Contains(got.HTML, "<form") || strings.Contains(got.HTML, "<input") {
			t.Errorf("%s: html = %q", name, got.HTML)
		}
		if got.FormsImported != 1 || len(got.Forms) != 0 {
			t.Errorf("%s: imported=%d forms=%v", name, got.FormsImported, got.Forms)
		}
		if !strings.Contains(got.HTML, "Before") || !strings.Contains(got.HTML, "After") {
			t.Errorf("%s: surrounding text lost: %q", name, got.HTML)
		}
	}
}

func TestConvertUnresolvedWrapperKeepsOldBehaviour(t *testing.T) {
	got := Convert(`<div class="gform_wrapper" id="gform_wrapper_9"><form></form></div>`, false, WithForms(testFormSlugs))
	if strings.Contains(got.HTML, "form") || got.FormsImported != 0 || len(got.Forms) != 1 || got.Forms[0] != "Gravity Forms" {
		t.Errorf("html=%q imported=%d forms=%v", got.HTML, got.FormsImported, got.Forms)
	}
	got = Convert(`[gravityforms id="9"]`, true, WithForms(testFormSlugs))
	if got.FormsImported != 0 || len(got.Forms) != 1 || got.Forms[0] != "Gravity Forms" {
		t.Errorf("shortcode: imported=%d forms=%v shortcodes=%v", got.FormsImported, got.Forms, got.Shortcodes)
	}
}

func TestConvertCF7LegacyKeys(t *testing.T) {
	legacy := map[string]string{"7": "contact", "a1b2c3d": "contact"}
	got := Convert(`[contact-form-7 id="a1b2c3d"]<div class="wpcf7" id="wpcf7-f7-p2-o1"></div>`, true, WithForms(legacy))
	if got.FormsImported != 2 {
		t.Errorf("imported = %d in %q", got.FormsImported, got.HTML)
	}
	// Other plugins never fall back to the bare id.
	got = Convert(`[gravityforms id="7"]`, true, WithForms(legacy))
	if got.FormsImported != 0 {
		t.Errorf("gf matched a legacy key: %q", got.HTML)
	}
}
