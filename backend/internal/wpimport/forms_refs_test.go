package wpimport

import (
	"slices"
	"strings"
	"testing"
)

func TestShortcodeFormRef(t *testing.T) {
	for _, tc := range []struct {
		name, attrs string
		want        string
		ok          bool
	}{
		{"contact-form-7", ` id="7" title="Contact"`, "cf7:7", true},
		{"contact-form-7", ` id=7`, "cf7:7", true},
		{"contact-form-7", ` id="a1b2c3d" title="Contact"`, "cf7:a1b2c3d", true},
		{"contact-form-7", ` 7 "Contact"`, "cf7:7", true},
		{"Contact-Form-7", ` id='7'`, "cf7:7", true},
		{"contact-form-7", ``, "", false},
		{"gravityform", ` id=3 title=false description=false`, "gf:3", true},
		{"gravityform", ` id="3" ajax="true"`, "gf:3", true},
		{"gravityforms", ` id="3"`, "gf:3", true},
		{"gravityform", ` id="abc"`, "", false},
		{"gravityform", ` formid="3"`, "", false},
		{"wpforms", ` id="12" title="false"`, "wpforms:12", true},
		{"wpforms", ` id='12'`, "wpforms:12", true},
		{"wpforms", ``, "", false},
		{"ninja_form", ` id=5`, "ninja:5", true},
		{"ninja_form", ` id="5 "`, "ninja:5", true},
		{"ninja_form", ` id="5; drop"`, "", false},
		{"gallery", ` id="5"`, "", false},
	} {
		r, ok := shortcodeFormRef(tc.name, tc.attrs)
		if ok != tc.ok || (ok && r.Key() != tc.want) {
			t.Errorf("[%s%s] = %v, %v; want %q, %v", tc.name, tc.attrs, r, ok, tc.want, tc.ok)
		}
	}
}

func TestWrapperFormRef(t *testing.T) {
	for id, want := range map[string]string{
		"wpcf7-f7-p2-o1":       "cf7:7",
		"wpcf7-f123-o1":        "cf7:123",
		"gform_wrapper_3":      "gf:3",
		"wpforms-form-12":      "wpforms:12",
		"wpforms-12":           "wpforms:12",
		"wpforms-container-12": "wpforms:12",
		"nf-form-5-cont":       "ninja:5",
		"gform_wrapper_":       "",
		"gform_wrapper_3x":     "",
		"wpforms-12-field_0":   "",
		"nf-form-5":            "",
		"":                     "",
	} {
		r, ok := wrapperFormRef(id)
		if (want == "") == ok || (ok && r.Key() != want) {
			t.Errorf("%q = %v, %v; want %q", id, r, ok, want)
		}
	}
}

func TestScanFormRefs(t *testing.T) {
	body := `<p>[contact-form-7 id="7" title="Contact"] and [gravityform id=3] again [gravityforms id="3"]</p>
		[/contact-form-7] [wpforms id="12"] [ninja_form id=5] [gallery ids="1,2"]
		<div class="gform_wrapper" id="gform_wrapper_4"></div><div id='wpcf7-f7-p2-o1'></div>
		<form id="wpforms-form-12"></form><div id="nf-form-6-cont"></div><div id="main"></div>`
	var got []string
	for _, r := range scanFormRefs(body) {
		got = append(got, r.Key())
	}
	want := []string{"cf7:7", "gf:3", "wpforms:12", "ninja:5", "gf:4", "ninja:6"}
	if !slices.Equal(got, want) {
		t.Errorf("refs = %v, want %v", got, want)
	}
	if scanFormRefs("") != nil || scanFormRefs("<p>plain [gallery] text</p>") != nil {
		t.Error("body without forms must give none")
	}
}

func TestFormBlockEmbedsAreRefsAndReplaced(t *testing.T) {
	body := `<!-- wp:gravityforms/form {"formId":"3","title":false,"fieldValues":{"a":"b"}} /-->
<!-- wp:wpforms/form-selector {"formId":"12"} /-->
<!-- wp:ninja-forms/form {"formID":5} /-->
<!-- wp:paragraph --><p>Hi</p><!-- /wp:paragraph -->`
	var got []string
	for _, r := range scanFormRefs(body) {
		got = append(got, r.Key())
	}
	if want := []string{"gf:3", "wpforms:12", "ninja:5"}; !slices.Equal(got, want) {
		t.Fatalf("refs = %v, want %v", got, want)
	}
	res := Convert(body, true, WithForms(map[string]string{"gf:3": "quote", "wpforms:12": "contact", "ninja:5": "news"}))
	for _, slug := range []string{"quote", "contact", "news"} {
		if !strings.Contains(res.HTML, `[form slug=&#34;`+slug+`&#34;]`) {
			t.Errorf("html lacks form %s: %s", slug, res.HTML)
		}
	}
	if len(res.FormRefs) != 3 {
		t.Errorf("FormRefs = %v", res.FormRefs)
	}
}
