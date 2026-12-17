package wpimport

import (
	"slices"
	"strings"
	"testing"
)

// fluentRESTPage is a page with a Fluent Forms form as the REST API renders it
// (trimmed): the importer cannot bring the form across.
const fluentRESTPage = `<p class="wp-block-paragraph">Pick a visit type and the days that suit you.</p>
<div class='fluentform ff-default fluentform_wrapper_1  ff_guten_block ff_guten_block-1 ffs_default_wrap'><form data-form_id="1" id="fluentform_1" class="frm-fluent-form fluent_form_1 ff-el-form-top ff_form_instance_1_2 ff-form-loading ffs_default" data-form_instance="ff_form_instance_1_2" method="POST" ><fieldset style="border: none!important;">
<legend class="ff_screen_reader_title">Book a garden visit</legend><input type='hidden' name='__fluent_form_embded_post_id' value='18' />
<div class='ff-el-group'><div class="ff-el-input--label ff-el-is-required asterisk-right"><label for='ff_1_email' aria-label="Email">Email</label></div><div class='ff-el-input--content'><input type="email" name="email" id="ff_1_email" class="ff-el-form-control"></div></div>
<div class='ff-el-group'><div class="ff-el-input--label ff-el-is-required asterisk-right"><label for='ff_1_visit_type'>Type of visit</label></div><div class='ff-el-input--content'><select name="visit_type" id="ff_1_visit_type" class="ff-el-form-control"><option value="">- Select -</option><option value="Quote visit">Quote visit</option></select></div></div>
<div class='ff-el-group ff-text-left ff_submit_btn_wrapper'><button type="submit" class="ff-btn ff-btn-submit ff-btn-md ff_btn_style">Book my visit</button></div></fieldset></form><div id='fluentform_1_errors' class='ff-errors-in-stack ff_form_instance_1_2 ff-form-loading_errors ff_form_instance_1_2_errors'></div></div>
<p>Or call us.</p>`

// Over REST the Fluent Forms markup was left behind as text ("Type of visit",
// "Book my visit") with its controls stripped, and the page was not listed for
// review. It is now removed and reported like a Formidable form.
func TestConvertRemovesAndReportsFluentForms(t *testing.T) {
	c := Convert(fluentRESTPage, false)
	for _, gone := range []string{"Type of visit", "Book my visit", "Quote visit", "fluentform", "ff-el-group"} {
		if strings.Contains(c.HTML, gone) {
			t.Errorf("html keeps %q: %q", gone, c.HTML)
		}
	}
	if !strings.Contains(c.HTML, "Pick a visit type") || !strings.Contains(c.HTML, "Or call us.") {
		t.Errorf("page text lost: %q", c.HTML)
	}
	if !slices.Equal(c.Forms, []string{"Fluent Forms"}) {
		t.Errorf("forms = %v, want [Fluent Forms]", c.Forms)
	}
}

// In a WordPress export the forms are a shortcode or a block comment. The
// blocks of Formidable and Fluent Forms vanished with the other block comments
// without a word; they are now reported as removed forms.
func TestConvertReportsFluentAndFormidableInExport(t *testing.T) {
	for name, in := range map[string]struct {
		body string
		want []string
	}{
		"fluent shortcode": {`<p>Book below.</p>` + "\n" + `[fluentform id="1"]`, []string{"Fluent Forms"}},
		"fluent block":     {`<p>Book below.</p>` + "\n" + `<!-- wp:fluentfom/guten-block {"formId":"1"} /-->`, []string{"Fluent Forms"}},
		"formidable block": {`<p>Ask below.</p>` + "\n" + `<!-- wp:formidable/simple-form {"formId":"2","title":"1"} /-->`, []string{"Formidable"}},
	} {
		c := Convert(in.body, true)
		if !slices.Equal(c.Forms, in.want) {
			t.Errorf("%s: forms = %v, want %v (html %q)", name, c.Forms, in.want, c.HTML)
		}
		if strings.Contains(c.HTML, "[") || strings.Contains(c.HTML, "wp:") {
			t.Errorf("%s: html = %q", name, c.HTML)
		}
	}
	if refs := scanFormRefs(`<!-- wp:fluentfom/guten-block {"formId":"1"} /--><!-- wp:formidable/simple-form {"formId":"2"} /-->`); len(refs) != 0 {
		t.Errorf("refs = %v: these forms have no import source", refs)
	}
}
