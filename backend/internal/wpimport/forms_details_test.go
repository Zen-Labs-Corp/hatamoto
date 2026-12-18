package wpimport

import (
	"strings"
	"testing"

	"hatamoto.dev/core/internal/form"
)

// A WPForms checkbox field with one choice ("Newsletter" over "Send me
// seasonal garden tips") keeps the words of its choice; a choice that only
// repeats the label, or a field without a label, stays one yes/no box.
func TestWPFormsLoneCheckboxKeepsItsChoice(t *testing.T) {
	forms, err := ParseFormExport(strings.NewReader(`[{"id":"9","fields":{
		"7":{"id":"7","type":"checkbox","label":"Newsletter","choices":{"1":{"label":"Send me seasonal garden tips","value":""}}},
		"8":{"id":"8","type":"checkbox","label":"I agree","choices":{"1":{"label":"I agree","value":""}}},
		"9":{"id":"9","type":"checkbox","label":"","choices":{"1":{"label":"Call me back","value":""}}}},
		"settings":{"form_title":"Contact us"}}]`))
	if err != nil || len(forms) != 1 {
		t.Fatalf("forms = %v, err = %v", forms, err)
	}
	f := forms[0].Mapped.Fields
	if len(f) != 3 {
		t.Fatalf("fields = %+v", f)
	}
	if f[0].Label != "Newsletter" || len(f[0].Options) != 1 || f[0].Options[0].Label != "Send me seasonal garden tips" {
		t.Errorf("newsletter = %+v, want the choice kept under its label", f[0])
	}
	if f[1].Label != "I agree" || len(f[1].Options) != 0 {
		t.Errorf("same words = %+v, want one yes/no box", f[1])
	}
	if f[2].Label != "Call me back" || len(f[2].Options) != 0 {
		t.Errorf("no label = %+v, want a yes/no box named after its choice", f[2])
	}
}

// The same holds for Contact Form 7: [checkbox] with one choice inside a
// <label> keeps the choice; without a label the choice names the box.
func TestCF7LoneCheckboxKeepsItsChoice(t *testing.T) {
	m := MapCF7("<label> Newsletter\n[checkbox news \"Send me seasonal garden tips\"] </label>\n[checkbox call \"Call me back\"]")
	if len(m.Fields) != 2 {
		t.Fatalf("fields = %+v", m.Fields)
	}
	if f := m.Fields[0]; f.Label != "Newsletter" || len(f.Options) != 1 || f.Options[0].Label != "Send me seasonal garden tips" {
		t.Errorf("labelled = %+v", f)
	}
	if f := m.Fields[1]; f.Label != "Call me back" || len(f.Options) != 0 {
		t.Errorf("unlabelled = %+v", f)
	}
}

// Contact Form 7's stock subject is [_site_title] "[your-subject]". Without a
// your-subject field both tags go, and what was left ("\"\"") became the
// subject of every notification. The default subject applies instead.
func TestCF7SubjectOfRemovedTagsIsEmpty(t *testing.T) {
	m := MappedForm{Fields: []form.FormField{{Name: "your_name", Type: form.FieldTypeText}, {Name: "your_email", Type: form.FieldTypeEmail}}}
	cf7ApplyMail(&m, CF7Mail{Recipient: "questions@example.test", Subject: `[_site_title] "[your-subject]"`, ReplyTo: "Reply-To: [your-email]"})
	if s := m.Settings.NotifySubject; s != "" {
		t.Errorf("subject = %q, want none", s)
	}
	m = MappedForm{Fields: []form.FormField{{Name: "your_name", Type: form.FieldTypeText}}}
	cf7ApplyMail(&m, CF7Mail{Subject: `New question from [your-name] ([your-subject])`})
	if s := m.Settings.NotifySubject; s != "New question from {{your_name}}" {
		t.Errorf("subject = %q", s)
	}
}

// Ninja Forms: "Thanks {field:your_name}, we will..." lost its merge tag and
// read "Thanks , we will..." on the new site.
func TestNinjaSuccessMessageWithoutTagReadsWell(t *testing.T) {
	forms, err := ParseNinjaExport(strings.NewReader(`{"settings":{"title":"Quote"},"fields":[{"type":"textbox","key":"your_name","label":"Your name"}],
		"actions":[{"type":"successmessage","active":"1","success_msg":"<p>Thanks {field:your_name}, we will send your quote within two business days.</p>"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if got := forms[0].Mapped.Settings.SuccessMessage; got != "Thanks, we will send your quote within two business days." {
		t.Errorf("success message = %q", got)
	}
}

func TestTidyRemoved(t *testing.T) {
	for in, want := range map[string]string{
		`""`:                                "",
		` - `:                               "",
		`Bramblewood ""`:                    "Bramblewood",
		`Thanks , we got it .`:              "Thanks, we got it.",
		`Thanks for writing, !`:             "Thanks for writing!",
		`New entry from {{name}} ()`:        "New entry from {{name}}",
		`- New booking`:                     "New booking",
		`Quote request from {{your_name}}`:  "Quote request from {{your_name}}",
		`We'll call you: it's on the list.`: "We'll call you: it's on the list.",
	} {
		if got := tidyRemoved(in); got != want {
			t.Errorf("tidyRemoved(%q) = %q, want %q", in, got, want)
		}
	}
}

// WPForms puts a one-pixel image with an inline data address after its block
// (class wpforms-pix-trigger). Without its data it shows nothing and stayed
// in the page as <img alt="">.
func TestConvertDropsImagesWithOnlyInlineData(t *testing.T) {
	c := Convert(`<p>Write to us.</p><img decoding="async" src="data:image/gif;base64,R0lGODlhAQABAIAAAP///wAAACH5BAEAAAAALAAAAAABAAEAAAICRAEAOw==" onLoad="x()" class="wpforms-pix-trigger" alt=""><p>Or call.</p>`, false)
	if strings.Contains(c.HTML, "<img") || !strings.Contains(c.HTML, "Write to us.") || !strings.Contains(c.HTML, "Or call.") {
		t.Errorf("html = %q", c.HTML)
	}
	c = Convert(`<img src="data:image/gif;base64,R0lGODlh" data-src="https://old.example.test/wp-content/uploads/a.jpg" alt="A">`, false)
	if !strings.Contains(c.HTML, `src="https://old.example.test/wp-content/uploads/a.jpg"`) {
		t.Errorf("lazy image lost: %q", c.HTML)
	}
}
