package admin

import (
	"context"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/form"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/i18n/i18ntest"
	"hatamoto.dev/core/internal/spam"
	"hatamoto.dev/core/internal/user"
)

func TestFormSettingsFollowsUserLanguage(t *testing.T) {
	t.Parallel()

	P := i18ntest.Pseudo
	pl := pseudoL(t)
	g, ff := pseudoFormRig(t)
	fm := ff.addForm("Contact", contactFields...)
	fm.Settings.EnableCaptcha = true
	spamSvc := newFakeSpam()
	g.a.deps.Spam = spamSvc
	page := func(token string) string {
		rec := g.do("GET", "/admin/forms/design/"+fm.ID.String()+"/settings", token, nil, nil)
		if rec.Code != 200 {
			t.Fatalf("settings: %d", rec.Code)
		}
		return rec.Body.String()
	}
	body := page("owner-token")

	// header, crumbs, tabs, noscript
	wantRaw(t, body, `<title>`+esc(pl.T(msgFormsSettingsTitle, i18n.A("name", "Contact")))+` · `)
	wantRaw(t, body, `<h1 class="hm-visually-hidden">`+pl.T("admin.forms.settings_h1", i18n.A("name", "Contact"))+`</h1>`)
	wantRaw(t, body, `<li><a href="/admin/forms">`+P("Forms")+`</a></li>`)
	wantRaw(t, body, `<li aria-current="page">`+P("Settings")+`</li>`)
	wantAt(t, body, `<nav class="hm-tabs" aria-label="`, "Form sections", `">`)
	wantRaw(t, body, `<div class="hm-callout__body">`+P("The form settings need JavaScript.")+`</div>`)

	// cards
	for id, title := range map[string]string{
		"fs-after": "After someone sends it", "fs-team": "Tell your team", "fs-confirm": "Confirmation to the visitor",
		"fs-spam": "Spam protection", "fs-storage": "Storage and privacy", "fs-hooks": "Send to other tools", "fs-danger": "Danger zone",
	} {
		wantAt(t, body, `<h2 class="hm-card__title" id="`+id+`-title">`, title, `</h2>`)
	}
	wantRaw(t, body, `<p class="hm-muted">`+P("Webhooks send form.submitted with every answer. Every active webhook on that event gets all forms.")+`</p>`)
	wantRaw(t, body, `<p class="hm-muted" data-hm-fs-nohooks hidden>`+P("No webhook listens for form submissions yet.")+`</p>`)

	// labels, switch labels, helps, placeholders
	for id, en := range map[string]string{
		"fs-submit-text": "Button text", "fs-success": "Message", "fs-redirect": "Page", "fs-notify-subject": "Subject",
		"fs-reply-to": "Hitting reply goes to", "fs-confirm-subject": "Subject", "fs-confirm-msg": "Message", "fs-rate": "Per visitor, at most (sends per hour)",
		"fs-words": "Treat as spam when it contains", "fs-duplicate-slug": "Identifier of the copy",
	} {
		wantRaw(t, body, `<label class="hm-field__label" for="`+id+`">`+P(en)+`</label>`)
	}
	for _, en := range []string{
		"Email the visitor a copy", "Require the spam check (captcha)", "Hidden trap field", "Keep submissions in the admin", "Do not record IP addresses",
	} {
		wantRaw(t, body, `<span>`+P(en)+`</span></label>`)
	}
	for id, en := range map[string]string{
		"fs-success":        "Shown after a successful send. Empty shows: Thank you for your submission!",
		"fs-redirect":       "A path on this site or a full address starting with https://.",
		"fs-notify-subject": "Click a field to put its answer in the subject.",
		"fs-confirm-on":     "Goes to the address in the form's email field.",
		"fs-confirm-msg":    "Sent as written, with the form name and the visitor's name added. Empty uses the message shown after sending.",
		"fs-captcha":        "Submissions without a passed check are refused.",
		"fs-honeypot":       "Invisible to people. Bots fill it in and are caught. No friction.",
		"fs-rate":           "Over the limit, a send is kept in Spam.",
		"fs-words":          "One word or domain per line. Matches land in Spam, so nothing is lost.",
		"fs-store":          `Off means email only: no answers are stored, and nothing about the visitor (address, browser, where they came from). The email still names the page and, unless "Do not record IP addresses" is on, the visitor's address. The admin only sees that a send arrived.`,
		"fs-noip":           "Leaves the visitor's address, browser and referrer out of stored submissions and notification emails.",
		"fs-duplicate-slug": "Optional. Themes and the [form] shortcode find the copy by it. Left empty, one is made from the name.",
		"fs-bcc":            "Each gets a copy of their own: no one else sees these addresses, and they do not see the others.",
	} {
		suffix := `-help">`
		if id == "fs-bcc" {
			suffix = `-hint">`
		}
		wantRaw(t, body, `id="`+id+suffix+esc(P(en))+`</p>`)
	}
	wantRaw(t, body, `id="fs-notify-hint">`+esc(pl.T("admin.forms.notify_hint", i18n.A("sep", ">")))+`</p>`)
	for _, ph := range []string{"Submit", "New enquiry", "No limit"} {
		wantRaw(t, body, `placeholder="`+P(ph)+`"`)
	}
	wantRaw(t, body, `<span class="hm-field__label" id="fs-notify-label">`+P("Send each one to")+`</span>`)
	wantRaw(t, body, `<span class="hm-field__label" id="fs-bcc-label">`+P("Hidden copy to")+`</span>`)
	wantRaw(t, body, `id="fs-notify" autocomplete="off" inputmode="email" aria-label="`+P("Add a recipient")+`"`)
	wantRaw(t, body, `id="fs-bcc" autocomplete="off" inputmode="email" aria-label="`+P("Add a hidden recipient")+`"`)
	wantRaw(t, body, `<p class="hm-field__label" id="fs-retention-label">`+P("Delete submissions after")+`</p>`)

	// segmented controls
	wantRaw(t, body, `<div class="hm-segmented" role="group" aria-label="`+P("Then")+`"`)
	wantRaw(t, body, `data-value="message">`+P("Show a message")+`</button>`)
	wantRaw(t, body, `data-value="redirect">`+P("Go to a page")+`</button>`)
	wantRaw(t, body, `<div class="hm-segmented" role="group" aria-label="`+P("Delete submissions after")+`"`)
	for _, c := range []struct {
		value, id string
		n         int
	}{
		{"30", "admin.forms.retention_days", 30}, {"90", "admin.forms.retention_days", 90},
		{"180", "admin.forms.retention_months", 6}, {"365", "admin.forms.retention_years", 1},
	} {
		wantRaw(t, body, `data-value="`+c.value+`">`+pl.Plural(c.id, c.n)+`</button>`)
	}
	wantRaw(t, body, `aria-pressed="true" data-value="0">`+P("Never")+`</button>`)

	// subject tokens, preview, reply-to options
	wantRaw(t, body, `<div class="hm-fs__tokens" role="group" aria-label="`+P("Fields to put in the subject")+`">`)
	wantRaw(t, body, `<p class="hm-field__label" id="fs-preview-label">`+P("Preview, with the latest real submission")+`</p>`)
	wantRaw(t, body, `<dt>`+P("To")+`</dt><dd data-hm-fs-mail-to></dd><dt>`+P("Subject")+`</dt>`)
	wantRaw(t, body, `<option value="" selected>`+P("The site address")+`</option>`)
	wantRaw(t, body, `<option value="email">`+esc(pl.T(msgFormsReplyVisitor, i18n.A("label", "Email")))+`</option>`)

	// captcha callouts: unset with the link (owner), without it (editor), then ready
	unset := P("Captcha is on for this form but no provider keys are set. Submissions are accepted unchecked.")
	wantRaw(t, body, unset+` <a href="/admin/forms/spam">`+P("Set up spam protection")+`</a></div>`)
	if ed := page("editor-token"); !strings.Contains(ed, unset+`</div>`) || strings.Contains(ed, "/admin/forms/spam") {
		t.Error("editor callout must read the pack and carry no link")
	}
	spamSvc.withSecret(spam.ProviderTurnstile, "0x4AAA-site")
	ready := page("owner-token")
	wantRaw(t, ready, P("The spam check keys are set up.")+` <a href="/admin/forms/spam">`+P("Change")+`</a></div>`)
	if strings.Contains(ready, unset) {
		t.Error("ready page still shows the unset callout")
	}

	// owner-only cards and the danger zone
	wantRaw(t, body, `<p class="hm-muted">`+P("Duplicate makes a paused copy with the same fields and settings. Archive takes the form out of use and keeps its submissions. Delete removes the form and all its submissions.")+`</p>`)
	wantRaw(t, body, `<span>`+P("Add webhook")+`</span>`)
	wantRaw(t, body, `<span>`+P("Duplicate form")+`</span></button>`)
	wantRaw(t, body, `data-hm-fs-archive=""><span>`+P("Archive")+`</span></button>`)
	wantRaw(t, body, `<span>`+P("Delete form")+`</span></a>`)
	if ed := page("editor-token"); strings.Contains(ed, `id="fs-hooks"`) {
		t.Error("an editor is offered the webhooks card")
	}

	// English without the pack
	en, enFF, _ := newFormRig(t)
	efm := enFF.addForm("Contact", contactFields...)
	eb := en.do("GET", "/admin/forms/design/"+efm.ID.String()+"/settings", "owner-token", nil, nil).Body.String()
	for _, want := range []string{
		`<title>Settings: Contact · `, `<h1 class="hm-visually-hidden">Settings for Contact</h1>`, `for="fs-reply-to">Hitting reply goes to</label>`,
		`<option value="" selected>The site address</option>`, `<option value="email">Email (the visitor)</option>`, `data-value="30">30 days</button>`,
		`data-value="365">1 year</button>`, `Settings &gt; Email.</p>`, `unless &#34;Do not record IP addresses&#34; is on, the visitor&#39;s address.`,
	} {
		if !strings.Contains(eb, want) {
			t.Errorf("English settings lacks %q", want)
		}
	}
}

func TestFormEditorBarFollowsUserLanguage(t *testing.T) {
	t.Parallel()

	P := i18ntest.Pseudo
	g, ff := pseudoFormRig(t)
	fm := ff.addForm("Contact", contactFields...)
	base := "/admin/forms/design/" + fm.ID.String()
	for _, path := range []string{base, base + "/settings"} {
		body := g.do("GET", path, "owner-token", nil, nil).Body.String()
		wantRaw(t, body, `aria-label="`+P("Back to forms")+`" data-flip=""`)
		wantRaw(t, body, `<a class="hm-fd-head__crumb" href="/admin/forms">`+P("Forms")+`</a>`)
		wantRaw(t, body, `aria-label="`+P("Form name")+`" placeholder="`+P("Form name")+`"`)
		wantRaw(t, body, `data-hm-fd-status aria-label="`+P("Status")+`"`)
		wantRaw(t, body, `<span class="hm-savestate__text">`+P("Saved")+`</span>`)
		wantRaw(t, body, `aria-label="`+P("Undo")+`" data-flip=""`)
		wantRaw(t, body, `title="`+P("Undo (Ctrl/Cmd + Z)")+`"`)
		wantRaw(t, body, `aria-label="`+P("Redo")+`" data-hm-bs-js=""`)
		wantRaw(t, body, `title="`+P("Redo (Ctrl/Cmd + Shift + Z)")+`"`)
		wantRaw(t, body, `data-hm-fd-save="" hidden="hidden"><span>`+P("Save")+`</span>`)
	}
	// the tag input chip (Settings only)
	st := g.do("GET", base+"/settings", "owner-token", nil, nil).Body.String()
	wantRaw(t, st, `aria-label="`+P("Remove")+`" data-hm-ti-remove`)

	// English without the pack
	en, enFF, _ := newFormRig(t)
	efm := enFF.addForm("Contact", contactFields...)
	eb := en.do("GET", "/admin/forms/design/"+efm.ID.String()+"/settings", "owner-token", nil, nil).Body.String()
	for _, want := range []string{
		`aria-label="Back to forms"`, `aria-label="Form name" placeholder="Form name"`, `aria-label="Status"`,
		`<span class="hm-savestate__text">Saved</span>`, `title="Undo (Ctrl/Cmd + Z)"`, `title="Redo (Ctrl/Cmd + Shift + Z)"`, `aria-label="Remove" data-hm-ti-remove`,
	} {
		if !strings.Contains(eb, want) {
			t.Errorf("English bar lacks %q", want)
		}
	}
}

// No t.Parallel: the authorizer is process-wide.
func TestFormTabErrorsFollowUserLanguage(t *testing.T) {
	ff := newFakeForms()
	var readOnly uuid.UUID
	g := newRig(t, func(d *Deps) {
		d.Growth.Forms = ff
		fu := d.Users.(fakeUsers)
		u := &user.User{ID: uuid.New(), Email: "readonly@example.com", Role: user.RoleReadOnly}
		fu[u.ID] = u
		readOnly = u.ID
	})
	pseudoDefault(t, g)
	fm := ff.addForm("Contact", contactFields...)
	base := "/admin/forms/design/" + fm.ID.String()

	rec := g.do("GET", base+"/bogus", "owner-token", nil, nil)
	if rec.Code != 404 {
		t.Fatalf("bogus tab: %d", rec.Code)
	}
	wantAll(t, rec.Body.String(), "That form page does not exist.", "Back to forms")
	wantRaw(t, rec.Body.String(), `>`+i18ntest.Pseudo("Page not found")+`<`)

	rec = g.do("GET", base+"/submissions", g.freshToken(readOnly), nil, nil)
	if rec.Code != 403 {
		t.Fatalf("submissions as read-only: %d", rec.Code)
	}
	wantAll(t, rec.Body.String(), "Not allowed", "Your role does not have access to this page.")

	// English without the pack
	en := newRig(t, func(d *Deps) { d.Growth.Forms = ff })
	if b := en.do("GET", base+"/bogus", "owner-token", nil, nil).Body.String(); !strings.Contains(b, "That form page does not exist.") || !strings.Contains(b, "Back to forms") {
		t.Error("English 404 lost")
	}
}

// zzDefFail is a form store whose SaveDefinition returns err.
type zzDefFail struct {
	*fakeForms
	err error
}

func (s zzDefFail) SaveDefinition(context.Context, uuid.UUID, time.Time, *form.SaveDefinitionInput) (*form.Form, error) {
	return nil, s.err
}

func TestFormDefinitionRepliesFollowUserLanguage(t *testing.T) {
	t.Parallel()

	pl := pseudoL(t)
	g, ff := pseudoFormRig(t)
	fm := ff.addForm("Contact", contactFields...)
	id, ver := fm.ID.String(), fm.Version()
	good := definitionBody(ver, definitionFields)
	with := func(old, repl string) string { return strings.Replace(good, old, repl, 1) }

	type want struct {
		code   int
		msgID  string
		fields map[string]string // field_id -> message id
	}
	redirect, emails := "admin.forms.def_redirect_invalid", "admin.forms.def_emails_invalid"
	for name, c := range map[string]struct {
		id, body string
		want     want
	}{
		"bad id":      {"zzz", good, want{404, "admin.forms.def_not_found", nil}},
		"too large":   {id, `{"name":"` + strings.Repeat("x", formDefinitionMaxBody) + `"}`, want{413, "admin.forms.def_too_large", nil}},
		"bad body":    {id, "{", want{400, "admin.forms.def_bad_body", nil}},
		"bad version": {id, with(ver, "nope"), want{400, "admin.forms.def_bad_version", nil}},
		"empty name":  {id, with(`"name":"Contact"`, `"name":" "`), want{422, "admin.forms.def_attention", map[string]string{"name": "admin.forms.name_empty"}}},
		"long name":   {id, with(`"name":"Contact"`, `"name":"`+strings.Repeat("e", 121)+`"`), want{422, "admin.forms.def_attention", map[string]string{"name": "admin.forms.name_too_long"}}},
		"all three": {id, with(`"settings":{`, `"settings":{"notify_email":"nope","notify_bcc":"nope","success_redirect_url":"javascript:x",`),
			want{422, "admin.forms.def_attention", map[string]string{"settings.notify_email": emails, "settings.notify_bcc": emails, "settings.success_redirect_url": redirect}}},
		"bad status": {id, with(`"status":"active"`, `"status":"weird"`), want{422, "admin.forms.def_attention", map[string]string{"status": "admin.forms.def_status_invalid"}}},
		"def errors": {id, definitionBody(ver, `[{"id":"a","type":"text","label":"A","name":"x","position":0},{"id":"a","type":"text","label":"B","name":"x","position":1}]`),
			want{422, "admin.forms.def_fields_attention", nil}},
		"unknown form": {uuid.NewString(), good, want{404, "admin.forms.def_not_found", nil}},
	} {
		rec := g.putDefinition(c.id, "owner-token", c.body, nil)
		got := decodeDefinitionReply(t, rec)
		if rec.Code != c.want.code || got.Error != pl.T(c.want.msgID) {
			t.Errorf("%s: %d %q, want %d %q", name, rec.Code, got.Error, c.want.code, pl.T(c.want.msgID))
		}
		for field, msgID := range c.want.fields {
			found := false
			for _, e := range got.Errors {
				found = found || (e.FieldID == field && e.Message == pl.T(msgID))
			}
			if !found {
				t.Errorf("%s: no %q message %q in %+v", name, field, pl.T(msgID), got.Errors)
			}
		}
	}

	// the service's own messages stay as it wrote them (the reply error is ours)
	reply := func(err error) (*httptest.ResponseRecorder, definitionReplyBody) {
		f, fff, _ := newFormRig(t, func(d *Deps) {})
		m := fff.addForm("Contact", contactFields...)
		f.a.deps.Growth.Forms = zzDefFail{fff, err}
		pseudoDefault(t, f)
		rec := f.putDefinition(m.ID.String(), "owner-token", definitionBody(m.Version(), definitionFields), nil)
		return rec, decodeDefinitionReply(t, rec)
	}
	rec, got := reply(form.DefinitionErrors{{FieldID: "a", Message: "service says"}})
	if rec.Code != 422 || got.Error != pl.T("admin.forms.def_fields_attention") || len(got.Errors) != 1 || got.Errors[0].Message != "service says" {
		t.Errorf("service field error: %d %+v", rec.Code, got)
	}
	rec, got = reply(form.ErrInvalidStatus)
	if rec.Code != 422 || got.Error != pl.T("admin.forms.def_attention") || len(got.Errors) != 1 || got.Errors[0].Message != pl.T("admin.forms.def_status_invalid") {
		t.Errorf("invalid status: %d %+v", rec.Code, got)
	}
	rec, got = reply(form.ErrFormNotFound)
	if rec.Code != 404 || got.Error != pl.T("admin.forms.def_not_found") {
		t.Errorf("not found: %d %+v", rec.Code, got)
	}
	rec, got = reply(form.ErrVersionConflict)
	if rec.Code != 409 || !got.Conflict || got.Error != pl.T("admin.forms.def_conflict") {
		t.Errorf("conflict: %d %+v", rec.Code, got)
	}
	rec, got = reply(errors.New("boom"))
	if rec.Code != 500 || got.Error != pl.T("admin.forms.def_save_fail") {
		t.Errorf("save failure: %d %+v", rec.Code, got)
	}

	// English without the pack
	en, eff, _ := newFormRig(t)
	em := eff.addForm("Contact", contactFields...)
	rec = en.putDefinition(em.ID.String(), "owner-token", strings.Replace(definitionBody(em.Version(), definitionFields), `"name":"Contact"`, `"name":" "`, 1), nil)
	if got := decodeDefinitionReply(t, rec); got.Error != "Some things need attention." || len(got.Errors) != 1 || got.Errors[0].Message != "Enter a name" {
		t.Errorf("English reply: %+v", got)
	}
}
