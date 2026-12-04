package wpimport

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/jsonx"
)

func TestParseWPFormsExport(t *testing.T) {
	forms, err := ParseWPFormsExport(bytes.NewReader(readFormFixture(t, "wpforms-export.json")))
	if err != nil {
		t.Fatal(err)
	}
	if len(forms) != 2 {
		t.Fatalf("forms = %d, want 2", len(forms))
	}
	c := forms[0]
	if c.Plugin != PluginWPForms || c.Via != ViaExport || c.ID != "12" || c.Title != "Contact form" {
		t.Fatalf("form = %+v", c)
	}
	m := c.Mapped
	got := strings.Join(fieldNames(m), " ")
	if !strings.HasPrefix(got, "text:first_name text:last_name email:email select:topic textarea:message consent:gdpr heading:") ||
		!strings.HasSuffix(got, "text:order_number") {
		t.Fatalf("fields = %q", got)
	}
	if m.Submit != "Send it" {
		t.Errorf("submit = %q", m.Submit)
	}
	if len(m.Dropped) != 1 || m.Dropped[0] != "payment-single Donation" {
		t.Errorf("dropped = %v", m.Dropped)
	}
	s := m.Settings
	if s.NotifyEmail == nil || *s.NotifyEmail != "office@example.com" {
		t.Fatalf("NotifyEmail = %v", s.NotifyEmail)
	}
	if s.NotifySubject != "New entry from {{first_name}} ()" || s.NotifyReplyTo != "email" {
		t.Errorf("subject %q reply-to %q", s.NotifySubject, s.NotifyReplyTo)
	}
	if s.SuccessMessage != "Thanks, we got it." {
		t.Errorf("success = %q", s.SuccessMessage)
	}
	// The single show-when rule is carried; the two-group hide rule is dropped.
	if m.Rules != 1 || m.Conditional {
		t.Errorf("rules = %d conditional = %v", m.Rules, m.Conditional)
	}
	msg := m.Fields[4]
	if msg.Logic == nil || msg.Logic.FieldID != m.Fields[3].ID || msg.Logic.Op != "is" || msg.Logic.Value != "support" {
		t.Errorf("logic = %+v", msg.Logic)
	}
	if msg.Validation == nil || *msg.Validation.MaxLength != 500 {
		t.Errorf("message validation = %+v", msg.Validation)
	}
	if o := m.Fields[3].Options; len(o) != 2 || o[0].Value != "Sales" || o[1].Value != "support" {
		t.Errorf("options = %+v", o)
	}
	if f := m.Fields[2]; !f.Required || f.HelpText != "We reply quickly" || f.Placeholder != "you@example.com" {
		t.Errorf("email = %+v", f)
	}
	if f := m.Fields[5]; f.Text != "I agree to the privacy policy" {
		t.Errorf("consent text = %q", f.Text)
	}
	notes := strings.Join(m.Notes, "|")
	for _, want := range []string{"1 more notifications not carried", "2 conditional rules not carried", "subject tags not carried: {form_name}", "site admin address is not added"} {
		if !strings.Contains(notes, want) {
			t.Errorf("notes %q lack %q", notes, want)
		}
	}
	if m.FieldNames["1"] != "first_name" || m.FieldNames["2"] != "email" {
		t.Errorf("FieldNames = %v", m.FieldNames)
	}

	n := forms[1].Mapped
	if len(n.Fields) != 2 || n.Settings.SuccessRedirectURL != "https://example.com/welcome" || n.Settings.NotifyEmail != nil {
		t.Errorf("signup = %+v", n)
	}
	if !strings.Contains(strings.Join(n.Notes, "|"), "notifications are off") {
		t.Errorf("signup notes = %v", n.Notes)
	}
}

func TestParseWPFormsExportShapes(t *testing.T) {
	single := `{"id":"4","fields":{"1":{"id":"1","type":"text","label":"A"}},"settings":{"form_title":"One"}}`
	for name, in := range map[string]string{"array": "[" + single + "]", "single": single} {
		forms, err := ParseWPFormsExport(strings.NewReader(in))
		if err != nil || len(forms) != 1 || forms[0].ID != "4" || len(forms[0].Mapped.Fields) != 1 {
			t.Errorf("%s: forms %+v err %v", name, forms, err)
		}
	}
	for _, bad := range []string{"", "<html>", "x", `{}`, `[]`, `{"version":"1"}`, `[{"a":1}]`} {
		if _, err := ParseWPFormsExport(strings.NewReader(bad)); !errors.Is(err, ErrFormFile) {
			t.Errorf("%q: err = %v, want ErrFormFile", bad, err)
		}
	}
}

func TestWPFormsFromJSON(t *testing.T) {
	sf, err := wpformsFromJSON([]byte(` {"id":"12","fields":[{"id":"1","type":"text","label":"A"}],"settings":{"form_title":"Post form"}}`), ViaWXR)
	if err != nil || sf.Via != ViaWXR || sf.ID != "12" || sf.Title != "Post form" || len(sf.Mapped.Fields) != 1 {
		t.Fatalf("sf = %+v err %v", sf, err)
	}
	for _, bad := range []string{"", "<p>hi</p>", `{"post":1}`, `[]`} {
		if _, err := wpformsFromJSON([]byte(bad), ViaREST); !errors.Is(err, ErrFormFile) {
			t.Errorf("%q: err = %v", bad, err)
		}
	}
}

func TestMapWPFormsDroppedLogicTarget(t *testing.T) {
	sf, err := wpformsFromJSON([]byte(`{"id":"1","fields":{
		"1":{"id":"1","type":"pagebreak"},
		"2":{"id":"2","type":"text","label":"T","conditional_logic":"1","conditional_type":"show","conditionals":[[{"field":"1","operator":"==","value":"x"}]]}},
		"settings":{"form_title":"X"}}`), ViaREST)
	if err != nil {
		t.Fatal(err)
	}
	m := sf.Mapped
	if len(m.Fields) != 1 || m.Fields[0].Logic != nil || m.Rules != 0 || !m.Conditional || m.Dropped[0] != "multi-page" {
		t.Fatalf("m = %+v", m)
	}
}

func TestMapWPFormsRuleOnUnknownChoiceKeyIsDropped(t *testing.T) {
	var f wpfForm
	src := `{"id":"1","settings":{"form_title":"T"},"fields":{
	"1":{"id":"1","type":"select","label":"Topic","choices":{"1":{"label":"Sales","value":""},"2":{"label":"Support","value":"support"}}},
	"2":{"id":"2","type":"text","label":"A","conditional_logic":"1","conditional_type":"show","conditionals":[[{"field":"1","operator":"==","value":"9"}]]}}}`
	if err := jsonx.Unmarshal([]byte(src), &f, jsonx.StoredLoose); err != nil {
		t.Fatal(err)
	}
	m := MapWPForms(f)
	if m.Rules != 0 || m.Fields[1].Logic != nil || !strings.Contains(strings.Join(m.Notes, "|"), "1 conditional rules not carried") {
		t.Errorf("rules=%d logic=%+v notes=%v", m.Rules, m.Fields[1].Logic, m.Notes)
	}
}
