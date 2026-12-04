package wpimport

import (
	"bytes"
	"errors"
	"strings"
	"testing"
	"time"
)

func fieldNames(m MappedForm) []string {
	var out []string
	for _, f := range m.Fields {
		out = append(out, f.Type+":"+f.Name)
	}
	return out
}

func TestParseGFExport(t *testing.T) {
	forms, err := ParseGFExport(bytes.NewReader(readFormFixture(t, "gf-export.json")))
	if err != nil {
		t.Fatal(err)
	}
	if len(forms) != 2 {
		t.Fatalf("forms = %d, want 2 (the version member is not a form)", len(forms))
	}
	c := forms[0]
	if c.Plugin != PluginGF || c.Via != ViaExport || c.ID != "1" || c.Title != "Contact us" {
		t.Fatalf("form = %+v", c)
	}
	m := c.Mapped
	got := strings.Join(fieldNames(m), " ")
	want := "text:first text:last email:email select:topic textarea:message heading:... consent:consent file:attachment text:reference"
	if strings.Count(got, " ")+1 != 9 || !strings.HasPrefix(got, "text:first text:last email:email select:topic textarea:message heading:") ||
		!strings.HasSuffix(got, "consent:consent file:attachment text:reference") {
		t.Fatalf("fields = %q, want like %q", got, want)
	}
	if m.Submit != "Send message" {
		t.Errorf("submit = %q", m.Submit)
	}
	if !strings.Contains(strings.Join(m.Dropped, "|"), "product Widget") || !strings.Contains(strings.Join(m.Dropped, "|"), "multi-page") {
		t.Errorf("dropped = %v", m.Dropped)
	}
	s := m.Settings
	if s.NotifyEmail == nil || *s.NotifyEmail != "office@example.com" {
		t.Fatalf("NotifyEmail = %v", s.NotifyEmail)
	}
	if s.NotifySubject != "New message from {{first}} Bcc: x@example.com" {
		t.Errorf("subject = %q (CRLF must be folded to one line)", s.NotifySubject)
	}
	if s.NotifyReplyTo != "email" {
		t.Errorf("reply-to = %q", s.NotifyReplyTo)
	}
	if s.SuccessMessage != "Thanks for writing, !" {
		t.Errorf("success message = %q", s.SuccessMessage)
	}
	// One show-when rule is carried; the two-rule group is dropped and counted.
	if m.Rules != 1 || m.Conditional {
		t.Errorf("rules = %d conditional = %v", m.Rules, m.Conditional)
	}
	if msg := m.Fields[4]; msg.Logic == nil || msg.Logic.FieldID != m.Fields[3].ID || msg.Logic.Op != "is" || msg.Logic.Value != "support" {
		t.Errorf("message logic = %+v", msg.Logic)
	}
	notes := strings.Join(m.Notes, "|")
	for _, want := range []string{"1 more notifications not carried", "2 conditional rules not carried", "site admin address is not added"} {
		if !strings.Contains(notes, want) {
			t.Errorf("notes %q lack %q", notes, want)
		}
	}
	if !m.Fields[2].Required || m.Fields[2].Placeholder != "you@example.com" || m.Fields[4].HelpText != "Tell us more" {
		t.Errorf("email/message = %+v / %+v", m.Fields[2], m.Fields[4])
	}
	if f := m.Fields[7]; f.Validation == nil || len(f.Validation.Accept) != 2 || *f.Validation.MaxMB != 2 {
		t.Errorf("file validation = %+v", f.Validation)
	}
	if m.FieldNames["1.3"] != "first" || m.FieldNames["2"] != "email" {
		t.Errorf("FieldNames = %v", m.FieldNames)
	}

	n := forms[1]
	if n.ID != "2" || len(n.Mapped.Fields) != 3 {
		t.Fatalf("newsletter = %+v", n)
	}
	// Hide-when "is not weekly" becomes show-when "is weekly".
	if l := n.Mapped.Fields[2].Logic; l == nil || l.Op != "is" || l.Value != "weekly" || l.FieldID != n.Mapped.Fields[1].ID {
		t.Errorf("hide logic = %+v", l)
	}
	if n.Mapped.Settings.SuccessRedirectURL != "https://example.com/thanks" || n.Mapped.Settings.NotifyEmail != nil {
		t.Errorf("settings = %+v", n.Mapped.Settings)
	}
}

func TestParseGFExportShapes(t *testing.T) {
	single := `{"title":"One","id":"9","fields":[{"type":"text","id":1,"label":"A"}]}`
	for name, in := range map[string]string{
		"array":  "[" + single + "]",
		"single": single,
		"bom":    "\xef\xbb\xbf[" + single + "]",
	} {
		forms, err := ParseGFExport(strings.NewReader(in))
		if err != nil || len(forms) != 1 || forms[0].ID != "9" || len(forms[0].Mapped.Fields) != 1 {
			t.Errorf("%s: forms %+v err %v", name, forms, err)
		}
	}
	for _, bad := range []string{"", "<html>", "plain text", `{"version":"2.7"}`, `[]`, `[1,2]`, `{"a":`} {
		if _, err := ParseGFExport(strings.NewReader(bad)); !errors.Is(err, ErrFormFile) {
			t.Errorf("%q: err = %v, want ErrFormFile", bad, err)
		}
	}
}

func TestMapGFFromREST(t *testing.T) {
	f, err := decodeGFForm(readFormFixture(t, "gf-rest-form.json"))
	if err != nil {
		t.Fatal(err)
	}
	sf := gfSourceForm(f, ViaREST)
	if sf.ID != "3" || sf.Via != ViaREST || sf.Title != "Callback" {
		t.Fatalf("sf = %+v", sf)
	}
	m := sf.Mapped
	if len(m.Fields) != 4 || m.Submit != "Call me" || m.Fields[1].Type != "phone" {
		t.Fatalf("fields = %v submit %q", fieldNames(m), m.Submit)
	}
	if m.Settings.NotifyEmail != nil || m.Settings.NotifySubject != "Callback request from {{your_name}}" {
		t.Errorf("settings = %+v", m.Settings)
	}
	if m.Settings.SuccessMessage != "We will call you." {
		t.Errorf("success = %q", m.Settings.SuccessMessage)
	}
	// Numeric field ids in rules ("fieldId": 3) are read like strings.
	if l := m.Fields[3].Logic; l == nil || l.Op != "is_not" || l.Value != "pm" || l.FieldID != m.Fields[2].ID {
		t.Errorf("logic = %+v", l)
	}
}

func TestMapGFLogicTargetDropped(t *testing.T) {
	// The rule points at a product field that is not carried: no dangling logic.
	f, err := decodeGFForm([]byte(`{"title":"X","fields":[
		{"type":"product","id":1,"label":"P"},
		{"type":"text","id":2,"label":"T","conditionalLogic":{"actionType":"show","rules":[{"fieldId":"1","operator":"is","value":"x"}]}}]}`))
	if err != nil {
		t.Fatal(err)
	}
	m := MapGF(f)
	if len(m.Fields) != 1 || m.Fields[0].Logic != nil || m.Rules != 0 || !m.Conditional {
		t.Fatalf("m = %+v", m)
	}
}

func TestGFEntry(t *testing.T) {
	names := map[string]string{"1.3": "first", "2": "email", "4": "updates"}
	e, ok := gfEntry(map[string]any{
		"id": "55", "date_created": "2024-03-05 14:15:16", "status": "spam", "ip": "203.0.113.9",
		"1.3": "Ada", "2": "ada@example.com", "4.2": "monthly", "4.1": "weekly", "9": "ignored", "1.6": "",
	}, names)
	if !ok || e.SourceID != "55" || e.Status != "spam" || !e.CreatedAt.Equal(time.Date(2024, 3, 5, 14, 15, 16, 0, time.UTC)) {
		t.Fatalf("entry = %+v ok %v", e, ok)
	}
	if e.Data["1.3"] != "Ada" || e.Data["2"] != "ada@example.com" || len(e.Data) != 3 {
		t.Fatalf("data = %v", e.Data)
	}
	if l, _ := e.Data["4"].([]any); len(l) != 2 || l[0] != "weekly" || l[1] != "monthly" {
		t.Fatalf("checkbox = %v", e.Data["4"])
	}
	if _, ok := gfEntry(map[string]any{"1.3": "x"}, names); ok {
		t.Error("entry without id accepted")
	}
}
