package wpimport

import (
	"os"
	"strings"
	"testing"
)

func readFormFixture(t testing.TB, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/forms/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestCF7FromRESTDetail(t *testing.T) {
	f, err := cf7FromREST(readFormFixture(t, "cf7-rest-form.json"))
	if err != nil {
		t.Fatal(err)
	}
	if f.ID != "7" || f.Slug != "contact" || f.Title != "Contact" || f.Hash != "a1b2c3d" || !f.HasMail {
		t.Fatalf("form = %+v", f)
	}
	sf := cf7SourceForm(f, ViaREST)
	if sf.Plugin != PluginCF7 || sf.Via != ViaREST || sf.ID != "7" {
		t.Fatalf("source form = %+v", sf)
	}
	m := sf.Mapped
	if len(m.Fields) != 3 || m.Submit != "Send" {
		t.Fatalf("fields = %d, submit %q", len(m.Fields), m.Submit)
	}
	s := m.Settings
	if s.NotifyEmail == nil || *s.NotifyEmail != "office@example.com" {
		t.Fatalf("NotifyEmail = %v", s.NotifyEmail)
	}
	if s.NotifySubject != "New message from {{your_name}} on" {
		t.Fatalf("subject = %q", s.NotifySubject)
	}
	if s.NotifyReplyTo != "your_email" {
		t.Fatalf("reply-to = %q", s.NotifyReplyTo)
	}
	if m.FieldNames["your-email"] != "your_email" {
		t.Fatalf("FieldNames = %v", m.FieldNames)
	}
	notes := strings.Join(m.Notes, "|")
	for _, want := range []string{"Cc and Bcc", "site admin address is not added"} {
		if !strings.Contains(notes, want) {
			t.Errorf("notes %q lack %q", notes, want)
		}
	}
	for _, not := range []string{"_site_title", "mail body"} {
		if strings.Contains(notes, not) {
			t.Errorf("notes %q mention the benign %q", notes, not)
		}
	}
}

// Contact Form 7 serves properties.form as an object: the template is in
// "content", next to the parsed "fields".
func TestCF7FromRESTFormObject(t *testing.T) {
	f, err := cf7FromREST(readFormFixture(t, "cf7-rest-form-object.json"))
	if err != nil {
		t.Fatal(err)
	}
	if f.ID != "12" || f.Title != "Quote request" || !strings.Contains(f.Template, "[email* your-email") {
		t.Fatalf("form = %+v", f)
	}
	m := cf7SourceForm(f, ViaREST).Mapped
	if len(m.Fields) != 4 || m.Submit != "Request a quote" {
		t.Fatalf("fields = %d, submit %q", len(m.Fields), m.Submit)
	}
	if sel := m.Fields[2]; sel.Type != "select" || len(sel.Options) != 2 || sel.Label != "Service" {
		t.Fatalf("select field = %+v", sel)
	}
	// Neither shape of an unknown value is a template.
	for _, v := range []any{nil, 3.0, map[string]any{"content": 1}, []any{"x"}} {
		if got := cf7Template(v); got != "" {
			t.Errorf("cf7Template(%v) = %q", v, got)
		}
	}
}

func TestCF7StockMailIsNotPartly(t *testing.T) {
	stock := CF7Form{ID: "1", Template: "[text* your-name] [email* your-email] [text your-subject] [textarea your-message]", HasMail: true, Mail: CF7Mail{
		Recipient: "[_site_admin_email]", Subject: `[_site_title] "[your-subject]"`,
		Body: "From: [your-name] <[your-email]>\nSubject: [your-subject]\n\nMessage Body:\n[your-message]\n\n-- \nThis e-mail was sent from a contact form on [_site_title] ([_site_url])",
	}}
	sf := cf7SourceForm(stock, ViaREST)
	if len(sf.Mapped.Notes) != 0 {
		t.Errorf("stock mail gave notes %v", sf.Mapped.Notes)
	}
	modern := stock
	modern.Mail.Body = "From: [your-name] <[your-email]>\nSubject: [your-subject]\n\nMessage Body:\n[your-message]\n\n-- \nThis is a notification that a contact form was submitted on your website ([_site_title] [_site_url])."
	if n := cf7SourceForm(modern, ViaREST).Mapped.Notes; len(n) != 0 {
		t.Errorf("modern stock mail gave notes %v", n)
	}
	custom := stock
	custom.Mail.Body = "Please call this person back today.\n[your-message]"
	custom.Mail.Subject = "[_remote_ip] [your-subject]"
	notes := strings.Join(cf7SourceForm(custom, ViaREST).Mapped.Notes, "|")
	for _, want := range []string{"custom mail body", "[_remote_ip]"} {
		if !strings.Contains(notes, want) {
			t.Errorf("notes %q lack %q", notes, want)
		}
	}
}

func TestCF7FromRESTAdminOnlyRecipient(t *testing.T) {
	f, err := cf7FromREST([]byte(`{"id":"3","title":{"rendered":"Ask"},"properties":{"form":"[text your-name]","mail":{"recipient":"[_site_admin_email]","subject":"Hi [your-name]"}}}`))
	if err != nil {
		t.Fatal(err)
	}
	sf := cf7SourceForm(f, ViaREST)
	if sf.Title != "Ask" || sf.Mapped.Settings.NotifyEmail != nil {
		t.Fatalf("title %q notify %v", sf.Title, sf.Mapped.Settings.NotifyEmail)
	}
	if sf.Mapped.Settings.NotifySubject != "Hi {{your_name}}" {
		t.Fatalf("subject = %q", sf.Mapped.Settings.NotifySubject)
	}
}

func TestCF7FromRESTTolerant(t *testing.T) {
	// An empty mail object arrives as [] and a missing properties block is fine.
	f, err := cf7FromREST([]byte(`{"id":4,"properties":{"form":"[text a]","mail":[]}}`))
	if err != nil || f.HasMail || f.Template != "[text a]" {
		t.Fatalf("f = %+v err %v", f, err)
	}
	if f, err = cf7FromREST([]byte(`{"id":5}`)); err != nil || f.ID != "5" {
		t.Fatalf("f = %+v err %v", f, err)
	}
	for _, bad := range []string{``, `[]`, `{"slug":"x"}`, `{"id":`, `"x"`} {
		if _, err := cf7FromREST([]byte(bad)); err == nil {
			t.Errorf("%q: want an error", bad)
		}
	}
}

func TestCF7ListFromREST(t *testing.T) {
	forms, err := cf7ListFromREST(readFormFixture(t, "cf7-rest-list.json"))
	if err != nil || len(forms) != 2 {
		t.Fatalf("forms = %+v err %v", forms, err)
	}
	if forms[0].ID != "7" || forms[0].Hash != "a1b2c3d" || forms[1].ID != "9" || forms[1].Title != "Newsletter" {
		t.Fatalf("forms = %+v", forms)
	}
}

// The message a Contact Form 7 form shows once it has sent becomes the form's
// success message, over REST and from an export file; a form without one keeps
// Hatamoto's default.
func TestCF7SentMessageCarried(t *testing.T) {
	const sent = "Thanks, we will call you back within a day."
	rest, err := cf7FromREST([]byte(`{"id":"3","title":"Ask","properties":{"form":"[text your-name]",
		"messages":{"mail_sent_ok":"Thanks, we will call you back <strong>within a day</strong>.","mail_sent_ng":"Something went wrong."}}}`))
	if err != nil {
		t.Fatal(err)
	}
	wxr := cf7FromWXR(wxrItem{
		fields: map[string]string{"post_id": "300", "post_name": "ask", "title": "Ask"},
		meta: map[string]string{
			"_form":     "[text your-name]",
			"_messages": `a:2:{s:12:"mail_sent_ok";s:43:"Thanks, we will call you back within a day.";s:12:"mail_sent_ng";s:21:"Something went wrong.";}`,
		},
	})
	for name, f := range map[string]CF7Form{"rest": rest, "wxr": wxr} {
		if got := cf7SourceForm(f, ViaREST).Mapped.Settings.SuccessMessage; got != sent {
			t.Errorf("%s: success message = %q, want %q", name, got, sent)
		}
	}
	none, err := cf7FromREST([]byte(`{"id":"4","properties":{"form":"[text a]","messages":[]}}`))
	if err != nil {
		t.Fatal(err)
	}
	if got := cf7SourceForm(none, ViaREST).Mapped.Settings.SuccessMessage; got != "" {
		t.Errorf("no messages: success message = %q, want the default", got)
	}
}

// A form whose Mail (2) is on (a receipt to the visitor) says on its report
// line that the receipt is not carried, over REST and from an export file. A
// Mail (2) left off says nothing.
func TestCF7Mail2Reported(t *testing.T) {
	mail2 := func(active string) string {
		return `{"id":"3","title":"Ask","properties":{"form":"[text your-name] [email* your-email]","mail":{"recipient":"office@example.test","subject":"Question"},
			"mail_2":{"active":` + active + `,"recipient":"[your-email]","subject":"Thanks, [your-name]","body":"We reply within two days."}}}`
	}
	wxr := func(active string) CF7Form {
		return cf7FromWXR(wxrItem{
			fields: map[string]string{"post_id": "300", "post_name": "ask", "title": "Ask"},
			meta: map[string]string{
				"_form":   "[text your-name] [email* your-email]",
				"_mail":   `a:2:{s:9:"recipient";s:18:"office@example.test";s:7:"subject";s:8:"Question";}`,
				"_mail_2": `a:2:{s:6:"active";` + active + `s:9:"recipient";s:12:"[your-email]";}`,
			},
		})
	}
	for name, c := range map[string]struct {
		f    func() CF7Form
		want bool
	}{
		"rest on":     {func() CF7Form { f, _ := cf7FromREST([]byte(mail2("true"))); return f }, true},
		"rest number": {func() CF7Form { f, _ := cf7FromREST([]byte(mail2("1"))); return f }, true},
		"rest off":    {func() CF7Form { f, _ := cf7FromREST([]byte(mail2("false"))); return f }, false},
		"wxr on":      {func() CF7Form { return wxr(`b:1;`) }, true},
		"wxr off":     {func() CF7Form { return wxr(`b:0;`) }, false},
	} {
		notes := strings.Join(cf7SourceForm(c.f(), ViaREST).Mapped.Notes, "|")
		if got := strings.Contains(notes, "Mail (2) to the visitor not carried"); got != c.want {
			t.Errorf("%s: notes %q, want the Mail (2) note %v", name, notes, c.want)
		}
	}
}

func TestCF7FromWXRMail(t *testing.T) {
	w := wxrItem{
		fields: map[string]string{"post_id": "300", "post_name": "contact", "title": "Contact"},
		meta: map[string]string{
			"_form": "[text* your-name]\n[email* your-email]",
			"_mail": `a:5:{s:7:"subject";s:15:"New [your-name]";s:6:"sender";s:5:"a@b.c";s:9:"recipient";s:17:"info@example.test";s:4:"body";s:14:"[your-message]";s:18:"additional_headers";s:22:"Reply-To: [your-email]";}`,
			"_hash": "a1b2c3d4e5f6",
		},
	}
	f := cf7FromWXR(w)
	if !f.HasMail || f.Mail.Recipient != "info@example.test" || f.Mail.Subject != "New [your-name]" || !f.Mail.Active {
		t.Fatalf("mail = %+v", f.Mail)
	}
	s := cf7SourceForm(f, ViaWXR).Mapped.Settings
	if s.NotifyEmail == nil || *s.NotifyEmail != "info@example.test" || s.NotifySubject != "New {{your_name}}" || s.NotifyReplyTo != "your_email" {
		t.Fatalf("settings = %+v", s)
	}
}
