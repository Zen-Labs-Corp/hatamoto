package wpimport

import (
	"reflect"
	"regexp"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/form"
	"hatamoto.dev/core/internal/jsonx"
)

func TestFieldLogic(t *testing.T) {
	ids := map[string]string{"3": "f3"}
	for _, tc := range []struct {
		name  string
		show  bool
		rules []rule
		want  *form.FieldLogic
	}{
		{"show is", true, []rule{{"3", "is", "yes"}}, &form.FieldLogic{FieldID: "f3", Op: "is", Value: "yes"}},
		{"show contains", true, []rule{{"3", "contains", "y"}}, &form.FieldLogic{FieldID: "f3", Op: "contains", Value: "y"}},
		{"hide is inverts", false, []rule{{"3", "is", "yes"}}, &form.FieldLogic{FieldID: "f3", Op: "is_not", Value: "yes"}},
		{"hide is_not inverts", false, []rule{{"3", "is_not", "yes"}}, &form.FieldLogic{FieldID: "f3", Op: "is", Value: "yes"}},
		{"hide filled inverts", false, []rule{{"3", "filled", ""}}, &form.FieldLogic{FieldID: "f3", Op: "empty"}},
		{"hide empty inverts", false, []rule{{"3", "empty", ""}}, &form.FieldLogic{FieldID: "f3", Op: "filled"}},
		{"hide contains has no inverse", false, []rule{{"3", "contains", "y"}}, nil},
		{"multi-rule dropped", true, []rule{{"3", "is", "a"}, {"3", "is", "b"}}, nil},
		{"numeric op dropped", true, []rule{{"3", "other", "5"}}, nil},
		{"unknown source field", true, []rule{{"9", "is", "a"}}, nil},
		{"no rules", true, nil, nil},
	} {
		got, ok := fieldLogic(tc.show, tc.rules, ids)
		if ok != (tc.want != nil) || !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: got %+v, %v; want %+v", tc.name, got, ok, tc.want)
		}
	}
}

func TestApplyNotification(t *testing.T) {
	var m MappedForm
	applyNotification(&m, notification{To: []string{"a@example.com", " b@example.com\r\n"}, Subject: "Hi\r\nBcc: x@example.com", ReplyToField: "email", Extra: 2})
	if m.Settings.NotifyEmail == nil || *m.Settings.NotifyEmail != "a@example.com,b@example.com" {
		t.Fatalf("NotifyEmail = %v", m.Settings.NotifyEmail)
	}
	if got := m.Settings.NotifySubject; strings.ContainsAny(got, "\r\n") || got != "Hi Bcc: x@example.com" {
		t.Errorf("subject = %q", got)
	}
	if m.Settings.NotifyReplyTo != "email" || len(m.Notes) != 1 || !strings.Contains(m.Notes[0], "2 more notifications") {
		t.Errorf("reply-to %q notes %v", m.Settings.NotifyReplyTo, m.Notes)
	}

	m = MappedForm{}
	applyNotification(&m, notification{ToAdmin: true, Subject: strings.Repeat("é", 300)})
	if m.Settings.NotifyEmail != nil {
		t.Errorf("admin recipient must leave NotifyEmail nil, got %q", *m.Settings.NotifyEmail)
	}
	if n := len([]rune(m.Settings.NotifySubject)); n != 200 {
		t.Errorf("subject runes = %d, want 200", n)
	}
	if errs := form.ValidateDefinitionStrict(nil); len(errs) != 0 {
		t.Fatal(errs)
	}
}

func TestRewriteTokens(t *testing.T) {
	re := regexp.MustCompile(`\{([a-z_]+)\}`)
	got, removed := rewriteTokens("Hello {name}, {all_fields} {all_fields} {x}", re, func(tok string) (string, bool) {
		return tok, tok == "name"
	})
	if got != "Hello {{name}},   " || !reflect.DeepEqual(removed, []string{"{all_fields}", "{x}"}) {
		t.Errorf("got %q removed %v", got, removed)
	}
}

func TestApplyConfirmation(t *testing.T) {
	var m MappedForm
	applyConfirmation(&m, "<p>Thanks &amp; bye</p>", "https://example.com/thanks")
	if m.Settings.SuccessMessage != "Thanks & bye" || m.Settings.SuccessRedirectURL != "https://example.com/thanks" {
		t.Errorf("%+v", m.Settings)
	}
	m = MappedForm{}
	applyConfirmation(&m, "", "javascript:alert(1)")
	if m.Settings.SuccessRedirectURL != "" || m.Settings.SuccessMessage != "" {
		t.Errorf("unsafe redirect kept: %+v", m.Settings)
	}
}

func TestUniqueFieldName(t *testing.T) {
	taken := map[string]bool{}
	for _, want := range []string{"your_name", "your_name_2", "f_1st"} {
		raw := "Your-Name"
		if want == "f_1st" {
			raw = "1st"
		}
		if got := uniqueFieldName(raw, taken); got != want {
			t.Errorf("got %q want %q", got, want)
		}
	}
}

func TestJSONNumberOrString(t *testing.T) {
	var v struct {
		A, B, C, D jsonNumberOrString
	}
	if err := jsonx.Unmarshal([]byte(`{"A":3,"B":"4","C":null,"D":true}`), &v); err != nil {
		t.Fatal(err)
	}
	if v.A != "3" || v.B != "4" || v.C != "" || v.D != "" {
		t.Errorf("%+v", v)
	}
}

func TestValidateMappedDropsBadLogic(t *testing.T) {
	text := func(id, name string, l *form.FieldLogic) form.FormField {
		return form.FormField{ID: id, Name: name, Label: name, Type: form.FieldTypeText, Logic: l}
	}
	m := MappedForm{Rules: 4, Fields: []form.FormField{
		text("a", "a", &form.FieldLogic{FieldID: "b", Op: "is", Value: "x"}),
		text("b", "b", &form.FieldLogic{FieldID: "a", Op: "is", Value: "x"}), // loop with a
		text("c", "c", &form.FieldLogic{FieldID: "c", Op: "filled"}),         // self
		text("d", "d", &form.FieldLogic{FieldID: "zz", Op: "filled"}),        // missing
		text("e", "e", &form.FieldLogic{FieldID: "d", Op: "filled"}),         // fine
	}}
	validateMapped(&m)
	if len(m.Fields) != 5 || len(m.Dropped) != 0 {
		t.Fatalf("fields=%d dropped=%v", len(m.Fields), m.Dropped)
	}
	if errs := form.ValidateDefinitionStrict(m.Fields); len(errs) != 0 {
		t.Fatalf("still invalid: %v", errs)
	}
	if m.Fields[4].Logic == nil {
		t.Error("valid logic was dropped")
	}
	if m.Rules != 1 {
		// a/b loop clears one side, c and d clear one each, e stays: 4 - 3.
		t.Errorf("Rules = %d, want 1", m.Rules)
	}
}

func TestValidateMappedDropsInvalidFields(t *testing.T) {
	m := MappedForm{Fields: []form.FormField{
		{ID: "h", Name: "h", Type: form.FieldTypeHeading},
		{ID: "t", Name: "t", Label: "T", Type: form.FieldTypeText},
	}}
	validateMapped(&m)
	if len(m.Fields) != 1 || m.Fields[0].ID != "t" || len(m.Dropped) != 1 {
		t.Errorf("fields=%+v dropped=%v", m.Fields, m.Dropped)
	}
}
