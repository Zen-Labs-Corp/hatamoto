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
	for _, want := range []string{"[_site_title]", "Cc and Bcc", "custom mail body", "site admin address is not added"} {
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
