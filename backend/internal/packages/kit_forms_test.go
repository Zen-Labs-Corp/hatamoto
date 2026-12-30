package packages

import (
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/jsonx"
)

const okField = `{"id":"f1","type":"text","name":"full_name","label":"Name"}`

// formJSON builds one forms[] entry; empty fields and settings take defaults.
func formJSON(slug, fields, settings string) string {
	if fields == "" {
		fields = okField
	}
	if settings == "" {
		settings = `{}`
	}
	return fmt.Sprintf(`{"slug":%q,"name":"Enquiry","fields":[%s],"settings":%s}`, slug, fields, settings)
}

func formsKit(requires string, forms ...string) string {
	return kitWith(`,"requires":[` + requires + `],"forms":[` + strings.Join(forms, ",") + `]`)
}

func TestKitFormsValidate(t *testing.T) {
	t.Parallel()
	const kf = `"kit.forms"`
	richFields := okField + `,` +
		`{"id":"f2","type":"email","name":"email","label":"Email"},` +
		`{"id":"f3","type":"text","name":"company","label":"Company","logic":{"field_id":"f1","op":"filled"}},` +
		`{"id":"f4","type":"consent","name":"agree","label":"I agree","link":"/privacy"}`
	tests := []struct {
		name string
		json string
		want string // "" = parses
	}{
		{"ok", formsKit(kf, formJSON("enquiry", richFields, `{"retention_days":365,"success_redirect_url":"/thanks","no_ip":true}`)), ""},
		{"12 forms", formsKit(kf, repeatJSON(12, func(i int) string { return formJSON(fmt.Sprintf("form-%d", i), "", "") })), ""},
		{"13 forms", formsKit(kf, repeatJSON(13, func(i int) string { return formJSON(fmt.Sprintf("form-%d", i), "", "") })), "forms: at most 12"},
		{"no requires", formsKit("", formJSON("enquiry", "", "")), "kit.forms"},
		{"duplicate slug", formsKit(kf, formJSON("enquiry", "", ""), formJSON("enquiry", "", "")), "listed twice"},
		{"bad slug", formsKit(kf, formJSON("Bad_Slug", "", "")), "forms[0].slug"},
		{"blank name", formsKit(kf, `{"slug":"enquiry","name":" ","fields":[`+okField+`]}`), "forms[0] (enquiry).name"},
		{"name at the limit", formsKit(kf, `{"slug":"enquiry","name":"`+strings.Repeat("é", 120)+`","fields":[`+okField+`]}`), ""},
		{"name too long", formsKit(kf, `{"slug":"enquiry","name":"`+strings.Repeat("é", 121)+`","fields":[`+okField+`]}`), "forms[0] (enquiry).name: use at most 120"},
		{"logic to missing field", formsKit(kf, formJSON("enquiry", `{"id":"f1","type":"text","name":"a","label":"A","logic":{"field_id":"zz","op":"filled"}}`, "")), "forms[0] (enquiry)"},
		{"bad hidden source", formsKit(kf, formJSON("enquiry", okField+`,{"id":"f2","type":"hidden","name":"src","label":"Src","hidden":{"source":"bogus"}}`, "")), "forms[0] (enquiry)"},
		{"notify_email empty", formsKit(kf, formJSON("enquiry", "", `{"notify_email":""}`)), "settings.notify_email"},
		{"notify_email set", formsKit(kf, formJSON("enquiry", "", `{"notify_email":"a@example.org"}`)), "settings.notify_email"},
		{"redirect https", formsKit(kf, formJSON("enquiry", "", `{"success_redirect_url":"https://elsewhere.example"}`)), "settings.success_redirect_url"},
		{"redirect protocol-relative", formsKit(kf, formJSON("enquiry", "", `{"success_redirect_url":"//evil.example"}`)), "settings.success_redirect_url"},
		{"redirect slash backslash", formsKit(kf, formJSON("enquiry", "", `{"success_redirect_url":"/\\evil.example"}`)), "settings.success_redirect_url"},
		{"redirect double backslash", formsKit(kf, formJSON("enquiry", "", `{"success_redirect_url":"\\\\evil.example"}`)), "settings.success_redirect_url"},
		{"redirect tab after slash", formsKit(kf, formJSON("enquiry", "", `{"success_redirect_url":"/\t/evil.example"}`)), "settings.success_redirect_url"},
		{"redirect javascript scheme", formsKit(kf, formJSON("enquiry", "", `{"success_redirect_url":"javascript:alert(1)"}`)), "settings.success_redirect_url"},
		{"redirect relative path", formsKit(kf, formJSON("enquiry", "", `{"success_redirect_url":"thanks"}`)), "settings.success_redirect_url"},
		// null decodes to a nil pointer: not set, so it parses (a kit that sets notify_email is refused)
		{"notify_email null", formsKit(kf, formJSON("enquiry", "", `{"notify_email":null}`)), ""},
		{"retention", formsKit(kf, formJSON("enquiry", "", `{"retention_days":730}`)), "settings.retention_days"},
		{"retention 180", formsKit(kf, formJSON("enquiry", "", `{"retention_days":180}`)), ""},
		{"unknown form key", formsKit(kf, `{"slug":"enquiry","name":"E","fields":[`+okField+`],"extra":1}`), "extra"},
		{"unknown field key", formsKit(kf, formJSON("enquiry", `{"id":"f1","type":"text","name":"a","label":"A","extra":1}`, "")), "extra"},
		{"no fields", formsKit(kf, `{"slug":"enquiry","name":"E","fields":[]}`), "at least one field"},
		{"field without id", formsKit(kf, formJSON("enquiry", `{"type":"text","name":"a","label":"A"}`, "")), "forms[0] (enquiry)"},
		{"duplicate field id", formsKit(kf, formJSON("enquiry", okField+`,`+okField, "")), "forms[0] (enquiry)"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			k, err := parseKit([]byte(tc.json))
			if tc.want == "" {
				if err != nil {
					t.Fatalf("parse: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want it to contain %q (kit %v)", err, tc.want, k)
			}
		})
	}
}

func TestKitFormsKeepFieldIDs(t *testing.T) {
	t.Parallel()
	fields := okField + `,{"id":"f9","type":"text","name":"b","label":"B","logic":{"field_id":"f1","op":"filled"}}`
	k, err := parseKit([]byte(formsKit(`"kit.forms"`, formJSON("enquiry", fields, `{"retention_days":365}`))))
	if err != nil {
		t.Fatal(err)
	}
	got := k.Forms[0]
	if len(got.Fields) != 2 || got.Fields[0].ID != "f1" || got.Fields[1].ID != "f9" || got.Fields[1].Logic.FieldID != "f1" {
		t.Fatalf("fields = %+v", got.Fields)
	}
	if got.Settings.RetentionDays != 365 {
		t.Fatalf("retention = %d", got.Settings.RetentionDays)
	}
}

func TestKitFormsAutocompleteNeedsFeature(t *testing.T) {
	t.Parallel()
	field := `{"id":"f1","type":"text","name":"topic","label":"Topic","autocomplete":"organization"}`
	_, err := parseKit([]byte(formsKit(`"kit.forms"`, formJSON("enquiry", field, ""))))
	if err == nil {
		t.Fatal("autocomplete without forms.autocomplete was accepted")
	}
	for _, want := range []string{"forms[0] (enquiry)", "f1", "forms.autocomplete"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("err = %v, want it to contain %q", err, want)
		}
	}
	k, err := parseKit([]byte(formsKit(`"kit.forms","forms.autocomplete"`, formJSON("enquiry", field, ""))))
	if err != nil {
		t.Fatal(err)
	}
	if got := k.Forms[0].Fields[0].Autocomplete; got != "organization" {
		t.Fatalf("autocomplete = %q", got)
	}
	bad := `{"id":"f1","type":"text","name":"topic","label":"Topic","autocomplete":"cc-number"}`
	if _, err := parseKit([]byte(formsKit(`"kit.forms","forms.autocomplete"`, formJSON("enquiry", bad, "")))); err == nil {
		t.Fatal("card token accepted")
	}
}

func TestKitFormsPrefillNeedsFeature(t *testing.T) {
	t.Parallel()
	field := `{"id":"f1","type":"text","name":"topic","label":"Topic","prefill":{"param":"topic"}}`
	_, err := parseKit([]byte(formsKit(`"kit.forms"`, formJSON("enquiry", field, ""))))
	if err == nil {
		t.Fatal("prefill without forms.prefill was accepted")
	}
	for _, want := range []string{"forms[0] (enquiry)", "f1", "forms.prefill"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("err = %v, want it to contain %q", err, want)
		}
	}
	k, err := parseKit([]byte(formsKit(`"kit.forms","forms.prefill"`, formJSON("enquiry", field, ""))))
	if err != nil {
		t.Fatal(err)
	}
	if p := k.Forms[0].Fields[0].Prefill; p == nil || p.Param != "topic" {
		t.Fatalf("prefill = %+v", p)
	}
}

// TestKitFormsOldStructRefuses: a Kit without the Forms field, which is what an
// older core decodes into, refuses the new key instead of dropping it.
func TestKitFormsOldStructRefuses(t *testing.T) {
	t.Parallel()
	rt := reflect.TypeFor[Kit]()
	var fs []reflect.StructField
	for i := range rt.NumField() {
		if f := rt.Field(i); f.Name != "Forms" {
			fs = append(fs, f)
		}
	}
	doc := []byte(formsKit(`"kit.forms"`, formJSON("enquiry", "", "")))
	old := reflect.New(reflect.StructOf(fs)).Interface()
	err := jsonx.Unmarshal(doc, old, jsonx.StrictNoUnknown)
	if err == nil || !strings.Contains(err.Error(), "forms") {
		t.Fatalf("old struct err = %v, want one naming forms", err)
	}
	if _, err := parseKit(doc); err != nil {
		t.Fatalf("current parse: %v", err)
	}
}

// TestKitDocsFormsExampleParses extracts the forms example from docs/KITS.md
// and holds it to the same parse as a real kit, so the doc cannot drift.
func TestKitDocsFormsExampleParses(t *testing.T) {
	t.Parallel()
	doc, err := os.ReadFile("../../../docs/KITS.md")
	if err != nil {
		t.Fatal(err)
	}
	_, after, ok := strings.Cut(string(doc), "A form with one text field")
	if !ok {
		t.Fatal("the forms example heading is gone from docs/KITS.md")
	}
	_, after, ok = strings.Cut(after, "```json\n")
	if !ok {
		t.Fatal("no json block after the forms example heading")
	}
	example, _, ok := strings.Cut(after, "```")
	if !ok {
		t.Fatal("the forms example block is not closed")
	}
	k, err := parseKit([]byte(kitWith(`,"requires":["kit.forms"],` + strings.TrimSpace(example))))
	if err != nil {
		t.Fatalf("the documented forms example is refused: %v", err)
	}
	if len(k.Forms) != 1 || k.Forms[0].Slug != "enquiry" {
		t.Fatalf("forms = %+v", k.Forms)
	}
}
