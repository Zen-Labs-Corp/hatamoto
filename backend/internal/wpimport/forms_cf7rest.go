package wpimport

import (
	"encoding/json/jsontext"
	"errors"
	"regexp"
	"slices"
	"strings"
	"sync"

	"hatamoto.dev/core/internal/form"
	"hatamoto.dev/core/internal/jsonx"
)

// cf7MailTagRe finds a [mail-tag] in a Contact Form 7 mail template.
var cf7MailTagRe = sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(`\[([^\[\]\s]+)\]`) })

// cf7ReplyToRe finds the Reply-To line in the additional mail headers.
var cf7ReplyToRe = sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(`(?im)^\s*reply-to\s*:(.*)$`) })

// cf7CCRe finds a Cc or Bcc line in the additional mail headers.
var cf7CCRe = sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(`(?im)^\s*b?cc\s*:`) })

// cf7Mail2Note is the report note of a form whose Mail (2) was on. Hatamoto's
// receipt to the visitor has its own fixed text, so the mail is not carried;
// the owner chooses whether to switch the receipt on.
const cf7Mail2Note = `Mail (2) to the visitor not carried: switch on "Email the visitor a copy" in the form's settings to send a receipt`

// cf7AdminTag is the mail tag for the site administrator address.
const cf7AdminTag = "_site_admin_email"

// cf7RESTForm is a form as /contact-form-7/v1/contact-forms[/{id}] returns it.
// Values are read loosely: properties.form is an object (see cf7Template), and
// the plugin writes an empty PHP array as [] where a settings object is expected.
type cf7RESTForm struct {
	ID         jsonNumberOrString `json:"id"`
	Slug       string             `json:"slug"`
	Title      any                `json:"title"`
	Hash       string             `json:"hash"`
	Properties struct {
		Form     any `json:"form"`
		Mail     any `json:"mail"`
		Mail2    any `json:"mail_2"`
		Messages any `json:"messages"`
	} `json:"properties"`
}

// cf7SentKey is the message Contact Form 7 shows once a form has sent.
const cf7SentKey = "mail_sent_ok"

// cf7Mail2On reads the "active" member of Contact Form 7's second mail, which
// is off unless the owner ticked "Use Mail (2)".
func cf7Mail2On(active any) bool {
	switch t := active.(type) {
	case bool:
		return t
	case string:
		return t != "" && t != "0"
	case jsontext.Value: // a number, read exactly
		n := strings.TrimSpace(string(t))
		return n != "" && strings.Trim(n, "0.") != ""
	}
	return false
}

// toForm converts the decoded REST form.
func (r cf7RESTForm) toForm() CF7Form {
	f := CF7Form{ID: string(r.ID), Slug: r.Slug, Hash: r.Hash, Title: restString(r.Title)}
	if len(f.Hash) > 7 {
		f.Hash = f.Hash[:7]
	}
	f.Template = cf7Template(r.Properties.Form)
	if m, ok := r.Properties.Mail.(map[string]any); ok && len(m) > 0 {
		f.Mail = cf7MailFromMap(func(k string) string { return restString(m[k]) }, m["active"])
		f.HasMail = true
	}
	if m, ok := r.Properties.Messages.(map[string]any); ok {
		f.Sent = restString(m[cf7SentKey])
	}
	if m, ok := r.Properties.Mail2.(map[string]any); ok {
		f.Mail2 = cf7Mail2On(m["active"])
	}
	return f
}

// cf7Template reads properties.form. The REST API of Contact Form 7 serves it
// as an object whose "content" is the template (and whose "fields" are the
// parsed tags); a plain string is read too.
func cf7Template(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case map[string]any:
		s, _ := t["content"].(string)
		return s
	}
	return ""
}

// restString reads a JSON string, or the "rendered" member of a WordPress
// text object; anything else is "".
func restString(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case map[string]any:
		s, _ := t["rendered"].(string)
		return s
	}
	return ""
}

// cf7MailFromMap builds the mail template from a getter for its keys.
// CF7 always sends the first mail, so an absent "active" counts as on.
func cf7MailFromMap(get func(string) string, active any) CF7Mail {
	on := true
	switch t := active.(type) {
	case bool:
		on = t
	case string:
		on = t != "" && t != "0"
	}
	return CF7Mail{
		Recipient: get("recipient"), Subject: get("subject"), Sender: get("sender"),
		ReplyTo: get("additional_headers"), Body: get("body"), Active: on,
	}
}

// cf7FromREST decodes /contact-form-7/v1/contact-forms/{id}: id, slug, title,
// hash (when present), properties.form and properties.mail.
func cf7FromREST(b []byte) (CF7Form, error) {
	var r cf7RESTForm
	if err := jsonx.Unmarshal(b, &r, jsonx.ExactNumbers); err != nil {
		return CF7Form{}, errors.New("not a Contact Form 7 form")
	}
	if r.ID == "" {
		return CF7Form{}, errors.New("form without an id (Contact Form 7)")
	}
	return r.toForm(), nil
}

// cf7ListFromREST decodes /contact-form-7/v1/contact-forms: an array of forms
// that usually carry no properties, so the template is read from each detail.
func cf7ListFromREST(b []byte) ([]CF7Form, error) {
	var rs []cf7RESTForm
	if err := jsonx.Unmarshal(b, &rs, jsonx.ExactNumbers); err != nil {
		return nil, errors.New("not a Contact Form 7 form list")
	}
	var out []CF7Form
	for _, r := range rs {
		if r.ID != "" {
			out = append(out, r.toForm())
		}
	}
	return out, nil
}

// cf7SourceForm maps a CF7Form (any source) to a SourceForm with the
// notification settings of its first mail and the message it shows once sent.
func cf7SourceForm(f CF7Form, via string) SourceForm {
	m := MapCF7(f.Template)
	if f.HasMail || f.Mail != (CF7Mail{}) {
		cf7ApplyMail(&m, f.Mail)
	}
	applyConfirmation(&m, f.Sent, "")
	if f.Mail2 {
		m.Notes = append(m.Notes, cf7Mail2Note)
	}
	return SourceForm{Plugin: PluginCF7, Via: via, ID: f.ID, Hash: f.Hash, Title: f.Title, Slug: f.Slug, Mapped: m}
}

// cf7BenignTags are the special mail tags about the site or the moment. A
// notification has no use for them, so dropping them is not a loss to report.
var cf7BenignTags = map[string]bool{
	"_site_title": true, "_site_url": true, "_site_description": true, "_site_admin_email": true,
	"_date": true, "_time": true,
}

// cf7StockLineRe matches a line of the stock Contact Form 7 mail body once its
// tags are replaced by "§": a header or a bare list of tags, the "Message
// Body:" caption, the "--" rule and the "sent from a contact form" footer (or the 5.4+ "notification" one).
var cf7StockLineRe = sync.OnceValue(func() *regexp.Regexp {
	return regexp.MustCompile(`(?i)^(?:(?:from|subject|to|reply-to):?\s*)?[§\s<>"',:()-]*$|^message body:$|^--\s*$|^this e-?mail was sent from a contact form on [§\s()]*$|^this is a notification that a contact form was submitted on your website [§\s().]*$`)
})

// cf7StockBody tells whether a mail body only lays out the form's own fields
// and the site tags, as the stock template does. Notifications list every
// field anyway, so nothing is lost; any other text is a custom body.
func cf7StockBody(body string) bool {
	body = cf7MailTagRe().ReplaceAllString(body, "§")
	for _, line := range strings.Split(body, "\n") {
		if !cf7StockLineRe().MatchString(strings.TrimSpace(line)) {
			return false
		}
	}
	return true
}

// cf7ApplyMail sets the notification from the first CF7 mail template.
// Mail tags become {{name}} of the field they name; the others are dropped.
func cf7ApplyMail(m *MappedForm, mail CF7Mail) {
	names := map[string]string{}
	lookup := func(tok string) (string, bool) {
		tok = strings.TrimPrefix(tok, "_raw_")
		name := uniqueFieldName(tok, map[string]bool{})
		for _, f := range m.Fields {
			if f.Name == name && f.Type != form.FieldTypeHeading && f.Type != form.FieldTypeParagraph {
				names[tok] = name
				return name, true
			}
		}
		return "", false
	}
	var n notification
	for _, part := range strings.Split(mail.Recipient, ",") {
		part = oneLine(part)
		if sub := cf7MailTagRe().FindStringSubmatch(part); sub != nil && sub[1] == cf7AdminTag {
			n.ToAdmin = true
		} else if strings.Contains(part, "@") && !strings.Contains(part, "[") {
			n.To = append(n.To, part)
		}
	}
	subject, removed := rewriteTokens(mail.Subject, cf7MailTagRe(), lookup)
	n.Subject = subject
	removed = slices.DeleteFunc(removed, func(tag string) bool { return cf7BenignTags[strings.Trim(tag, "[]")] })
	if len(removed) > 0 {
		m.Notes = append(m.Notes, "mail subject tags not carried: "+strings.Join(removed, " "))
	}
	if sub := cf7ReplyToRe().FindStringSubmatch(mail.ReplyTo); sub != nil {
		for _, t := range cf7MailTagRe().FindAllStringSubmatch(sub[1], -1) {
			if name, ok := lookup(t[1]); ok && m.fieldType(name) == form.FieldTypeEmail {
				n.ReplyToField = name
				break
			}
		}
	}
	if cf7CCRe().MatchString(mail.ReplyTo) {
		m.Notes = append(m.Notes, "Cc and Bcc recipients not carried")
	}
	if !cf7StockBody(mail.Body) {
		m.Notes = append(m.Notes, "custom mail body not carried: notifications list every field")
	}
	applyNotification(m, n)
	if m.FieldNames == nil {
		m.FieldNames = map[string]string{}
	}
	for tok, name := range names {
		m.FieldNames[tok] = name
	}
}

// fieldType is the type of the field with the given name, "" when absent.
func (m *MappedForm) fieldType(name string) string {
	for _, f := range m.Fields {
		if f.Name == name {
			return f.Type
		}
	}
	return ""
}
