package render

import (
	"bytes"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/i18n"
)

func step6Localizer(ov map[string]string) i18n.Localizer {
	return i18n.NewResolver(i18n.Public(), i18n.Overrides{"nl": ov}).For("nl")
}

func TestContactLabelLocalized(t *testing.T) {
	t.Parallel()
	nl := step6Localizer(map[string]string{"core.contact.whatsapp": "[nl] Chat"})
	if got := contactLabel(nl, "whatsapp", ""); got != "[nl] Chat" {
		t.Errorf("override: %q", got)
	}
	if got := contactLabel(nl, "whatsapp", "Our label"); got != "Our label" {
		t.Errorf("owner label: %q", got)
	}
	if got := contactLabel(englishLocalizer, "whatsapp", ""); got != "Chat on WhatsApp" {
		t.Errorf("english: %q", got)
	}
	d := &pageData{}
	d.Localizer = nl
	d.Site.ContactFloat = ContactFloat{Enabled: true, Channel: "whatsapp", To: "+41790000000"}
	if fl := contactFloatLink(d); fl == nil || fl.Label != "[nl] Chat" {
		t.Errorf("float link: %+v", fl)
	}
}

func TestNotFoundTitleLocalized(t *testing.T) {
	t.Parallel()
	e := newTestEngine(t, Options{})
	v := minimalView()
	v.Page.Title = ""
	v.Localizer = step6Localizer(map[string]string{"core.page.not_found": "[nl] Not found"})
	var b bytes.Buffer
	if err := e.RenderNotFound(&b, v); err != nil {
		t.Fatal(err)
	}
	if o := b.String(); !strings.Contains(o, "<title>[nl] Not found | Test Site</title>") {
		t.Errorf("localized 404:\n%s", o)
	}
	b.Reset()
	v = minimalView()
	v.Page.Title = ""
	if err := e.RenderNotFound(&b, v); err != nil {
		t.Fatal(err)
	}
	if o := b.String(); !strings.Contains(o, "<title>Page not found | Test Site</title>") {
		t.Errorf("english 404:\n%s", o)
	}
}
