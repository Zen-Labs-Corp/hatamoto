package wpimport

import (
	"reflect"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/form"
)

const diviFormRaw = `[et_pb_section][et_pb_row][et_pb_column][et_pb_contact_form title="Say hello" email="owner@example.com" success_message="Thanks!" submit_button_text="Send"][et_pb_contact_field field_id="Name" field_title="Your name" field_type="input" /][et_pb_contact_field field_id="Email" field_title="Email" field_type="email" /][et_pb_contact_field field_id="Message" field_title="Message" field_type="text" required_mark="off" /][/et_pb_contact_form][/et_pb_column][/et_pb_row][/et_pb_section]`

const diviFormRendered = `<p>[et_pb_section][et_pb_row][et_pb_column][et_pb_contact_form title=&#8221;Say hello&#8221; email=&#8221;owner@example.com&#8221; success_message=&#8221;Thanks!&#8221; submit_button_text=&#8221;Send&#8221;]</p>
<p>[et_pb_contact_field field_id=&#8221;Name&#8221; field_title=&#8221;Your name&#8221; field_type=&#8221;input&#8221; /][et_pb_contact_field field_id=&#8221;Email&#8221; field_title=&#8221;Email&#8221; field_type=&#8221;email&#8221; /][et_pb_contact_field field_id=&#8221;Message&#8221; field_title=&#8221;Message&#8221; field_type=&#8221;text&#8221; required_mark=&#8221;off&#8221; /]</p>
<p>[/et_pb_contact_form][/et_pb_column][/et_pb_row][/et_pb_section]</p>`

func TestDiviFormsFromBodies(t *testing.T) {
	raw := &Runner{dump: &Dump{RawBodies: true, Items: []Item{
		{ID: "1", Title: "Contact", Content: diviFormRaw},
		{ID: "2", Title: "Again", Content: diviFormRaw},
		{ID: "3", Title: "No form", Content: "[et_pb_text]hi[/et_pb_text]"},
	}}}
	got := raw.diviForms()
	if len(got) != 1 {
		t.Fatalf("forms = %d, want 1 (same form on two pages)", len(got))
	}
	sf := got[0]
	if sf.Plugin != PluginDivi || sf.Via != ViaWXR || sf.Title != "Say hello" || len(sf.ID) != 12 || sf.Mapped.Submit != "Send" {
		t.Errorf("source form: %+v", sf)
	}
	if sf.Mapped.Settings.SuccessMessage != "Thanks!" || sf.Mapped.Settings.NotifyEmail != nil {
		t.Errorf("settings (recipient must not be copied): %+v", sf.Mapped.Settings)
	}
	var types []string
	for _, f := range sf.Mapped.Fields {
		types = append(types, f.Type)
	}
	if !reflect.DeepEqual(types, []string{form.FieldTypeText, form.FieldTypeEmail, form.FieldTypeTextarea}) {
		t.Fatalf("types = %v", types)
	}
	if f := sf.Mapped.Fields; !f[0].Required || !f[1].Required || f[2].Required || f[0].Name != "name" || f[0].Label != "Your name" {
		t.Errorf("fields: %+v", f)
	}

	rest := &Runner{dump: &Dump{Items: []Item{{ID: "1", Title: "Contact", Content: diviFormRendered}}}}
	rg := rest.diviForms()
	if len(rg) != 1 || rg[0].ID != sf.ID || rg[0].Via != ViaREST {
		t.Errorf("rendered body: want id %s via rest, got %+v", sf.ID, rg)
	}

	expanded := &Runner{dump: &Dump{Items: []Item{{ID: "1", Content: "<form>already expanded</form>", Raw: diviFormRaw}}}}
	if eg := expanded.diviForms(); len(eg) != 1 || eg[0].ID != sf.ID {
		t.Errorf("Raw fallback: %+v", eg)
	}
}

func TestDiviFormChoiceFields(t *testing.T) {
	body := `[et_pb_contact_form][et_pb_contact_field field_id="Topic" field_title="Topic" field_type="select" select_options="%91%22value%22:1%93" /][et_pb_contact_field field_id="Plan" field_title="Plan" field_type="radio" radio_options="%91{%22value%22:%22Basic%22,%22checked%22:0},{%22value%22:%22Pro%22}%93" /][et_pb_contact_field field_id="Odd" field_title="Odd" field_type="captcha" /][/et_pb_contact_form]`
	r := &Runner{dump: &Dump{Items: []Item{{ID: "1", Title: "Page", Content: body}}}}
	got := r.diviForms()
	if len(got) != 1 || got[0].Title != "Form on Page" {
		t.Fatalf("forms: %+v", got)
	}
	m := got[0].Mapped
	if len(m.Fields) != 1 || m.Fields[0].Type != form.FieldTypeRadio || len(m.Fields[0].Options) != 2 || m.Fields[0].Options[1].Value != "Pro" {
		t.Errorf("fields: %+v", m.Fields)
	}
	if len(m.Dropped) < 2 {
		t.Errorf("dropped = %v (want the bad select and the unknown type)", m.Dropped)
	}
}

// A data-divi-form element in a body is only honoured when the Divi pass wrote
// it: a contributor cannot place an imported form by guessing its id.
func TestConvertIgnoresForgedDiviPlaceholder(t *testing.T) {
	ref := formRef{Plugin: PluginDivi, ID: "0123456789ab"}
	forms := WithForms(map[string]string{ref.Key(): "contact"})
	for name, in := range map[string]string{
		"no Divi in the body": `<p>Hi</p><div data-divi-form="0123456789ab"></div>`,
		"guessed nonce":       `<p>Hi</p><div data-divi-form="0123456789ab" data-divi-nonce="0000000000000000"></div>`,
		"with Divi":           `[et_pb_text]<div data-divi-form="0123456789ab" data-divi-nonce=""></div>[/et_pb_text]`,
	} {
		if out := Convert(in, true, forms).HTML; strings.Contains(out, "[form") {
			t.Errorf("%s: placeholder honoured: %s", name, out)
		}
	}
}
