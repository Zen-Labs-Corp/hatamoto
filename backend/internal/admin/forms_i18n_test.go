package admin

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/form"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/i18n/i18ntest"
)

// pseudoFormRig is newFormRig with the pseudo pack as the admin default and a
// usage index that places "contact" twice.
func pseudoFormRig(t *testing.T) (*rig, *fakeForms) {
	t.Helper()
	g, ff, _ := newFormRig(t, func(d *Deps) {
		d.Growth.FormUsage = func(context.Context) (map[string][]entity.FormPlacement, error) {
			return map[string][]entity.FormPlacement{"contact": {
				{Kind: entity.PlacementArea, Area: "Footer", Name: "Footer"},
				{Kind: entity.PlacementPage, Name: "Contact page", Slug: "contact"},
			}}, nil
		}
	})
	pseudoDefault(t, g)
	return g, ff
}

func TestFormsListFollowsUserLanguage(t *testing.T) {
	t.Parallel()

	P := i18ntest.Pseudo
	pl := pseudoL(t)
	g, ff := pseudoFormRig(t)
	contact := ff.addForm("Contact", contactFields...)
	paused := ff.addForm("Paused one", contactFields...)
	paused.Status = form.StatusInactive
	ff.addForm("Archived one").Status = form.StatusArchived
	ff.addSub(contact, form.SubmissionStatusNew, time.Now().Add(-time.Hour), map[string]any{"name": "Ada", "email": "ada@example.com", "message": "Hello"})
	control := g.do("GET", "/admin/profile", "owner-token", nil, nil).Body.String()
	body := g.do("GET", "/admin/forms", "owner-token", nil, nil).Body.String()

	// header, actions, table
	wantAt(t, body, `<title>`, "Forms", ` · `)
	wantAt(t, body, `<h1>`, "Forms", `</h1>`)
	wantAt(t, body, `<p class="hm-muted">`, "Build forms, see what comes in, and decide where it goes.", `</p>`)
	wantAt(t, body, `<span>`, "Spam protection", `</span></a>`)
	wantAt(t, body, `<span>`, "New form", `</span></a>`)
	wantAt(t, body, `<caption class="hm-visually-hidden">`, "Forms", `</caption>`)
	for _, c := range []struct{ attrs, en string }{
		{` class="hm-col-title"`, "Form"}, {``, "Status"}, {` class="hm-col-wide hm-table__right"`, "Fields"}, {``, "Submissions, 30 days"},
		{``, "Unread"}, {` class="hm-col-wide"`, "Last one"}, {``, "Used on"},
	} {
		wantAt(t, body, `<th scope="col"`+c.attrs+`>`, c.en, `</th>`)
	}
	badge := func(text string) string {
		return `<span class="hm-badge__dot" aria-hidden="true"></span>` + text + `</span>`
	}
	wantRaw(t, body, badge(P("Active")))
	wantRaw(t, body, badge(P("Paused")))
	wantRaw(t, body, badge(P("Archived")))
	wantRaw(t, body, pl.T(msgFormsNUnread, i18n.A("n", "1")))
	wantRaw(t, body, `<td data-label="`+P("Used on")+`">`+pl.Plural(msgFormsNPlaces, 2))
	wantRaw(t, body, `<td data-label="`+P("Used on")+`">`+P("Not placed")+`</td>`)
	wantRaw(t, body, `<td data-label="`+P("Last one")+`" class="hm-col-wide hm-table__nowrap">`+P("Never")+`</td>`)
	id := contact.ID.String()
	wantAt(t, body, `href="/admin/forms/design/`+id+`/submissions">`, "Submissions", `</a>`)
	wantAt(t, body, `href="/admin/forms/design/`+id+`/share">`, "Share and embed", `</a>`)
	wantAt(t, body, `href="/admin/forms/design/`+id+`">`, "Edit", `</a>`)
	wantRaw(t, body, `data-hm-confirm="`+esc(pl.T(msgFormsDeleteRowConfirm, i18n.A("name", "Contact")))+`" data-hm-confirm-label="`+P("Delete form")+`" data-hm-post="/admin/forms/delete/`+id+`" data-tone="danger" data-hm-danger>`+P("Delete")+`</a>`)

	// stat strip
	for _, c := range []struct{ label, note string }{
		{"Unread", pl.Plural(msgFormsAcrossForms, 1)}, {"Spam caught", P("never reached your inbox")},
		{"Active forms", pl.T(msgFormsOfTotal, i18n.A("n", "3"))},
	} {
		wantAt(t, body, `<dt class="hm-statcard__label">`, c.label, `</dt>`)
		wantRaw(t, body, `<dd class="hm-statcard__note hm-muted">`+c.note+`</dd>`)
	}
	wantAt(t, body, `<dt class="hm-statcard__label">`, "Submissions, 30 days", `</dt>`)
	wantAt(t, body, `<dt class="hm-statcard__label">`, "Last 14 days", `</dt>`)

	// latest submissions
	wantAt(t, body, `<h2>`, "Latest submissions, all forms", `</h2>`)
	wantAt(t, body, `<caption class="hm-visually-hidden">`, "Latest submissions, all forms", `</caption>`)
	for _, c := range []struct{ attrs, en string }{
		{` class="hm-col-title"`, "From"}, {``, "Form"}, {` class="hm-col-wide"`, "Message"}, {` class="hm-table__right"`, "Received"},
	} {
		wantAt(t, body, `<th scope="col"`+c.attrs+`>`, c.en, `</th>`)
	}
	wantRaw(t, body, `<span class="hm-badge hm-badge--info">`+badge(P("New")))

	// the new-form dialog
	wantAt(t, body, `id="new-form-title">`, "New form", `</h2>`)
	wantAt(t, body, `<legend class="hm-field__label">`, "Template", `</legend>`)
	wantAt(t, body, `for="slug">`, "Identifier", `</label>`)
	wantAt(t, body, `<p class="hm-muted" id="new-form-desc">`, "Pick a template to start from. The form starts paused, so nothing goes live until you set it to Active.", `</p>`)
	wantRaw(t, body, `<span>`+P("Cancel")+`</span></button><button type="submit" class="hm-btn hm-btn--primary" form="new-form-form"><span>`+P("Create form")+`</span>`)
	wantOwn(t, body, control, "Leave empty to use the template name.", "Only shown here, to you.", "Create form")
	wantRaw(t, body, `<p class="hm-field__help" id="slug-help">`+esc(P("Used in the form's address. Leave empty to make it from the name."))+`</p>`)

	// an empty site and an editor
	empty, _ := pseudoFormRig(t)
	eb := empty.do("GET", "/admin/forms", "owner-token", nil, nil).Body.String()
	wantAt(t, eb, `<p class="hm-empty__title">`, "No forms yet", `</p>`)
	wantAt(t, eb, `<p class="hm-muted">`, "A form collects enquiries from your pages.", `</p>`)
	wantRaw(t, eb[strings.Index(eb, `<div class="hm-empty">`):], `<a class="hm-btn hm-btn--primary" href="/admin/forms/new" data-hm-open="new-form"><span>`+P("New form")+`</span>`)
	if ed := g.do("GET", "/admin/forms", "editor-token", nil, nil).Body.String(); strings.Contains(ed, P("Spam protection")) {
		t.Error("an editor is offered the owner-only Spam protection page")
	}

	// the latest-table cells and the capped note, read through the context
	cf := newFakeForms()
	busy := cf.addForm("Busy", contactFields...)
	now := time.Now()
	for i := range submissionTrackerCap + 1 {
		cf.addSub(busy, form.SubmissionStatusRead, now.Add(-time.Duration(i)*time.Second), nil)
	}
	forms, _ := cf.ListForms(context.Background(), "")
	d := g.a.buildFormsList(context.Background(), cf, forms, true)
	if got, want := d.Stats[0].Note, pl.T(msgFormsCountedFrom, i18n.A("n", fmtNum(submissionTrackerCap))); got != want {
		t.Errorf("capped note %q, want %q", got, want)
	}
	if got, want := d.Latest.Rows[0].Label, pl.T(msgFormsRowFrom, i18n.A("name", pl.T(msgFormsAnonymous))); got != want {
		t.Errorf("latest row label %q, want %q", got, want)
	}
	if got := d.Table.Columns[1].Label; got != P("Status") {
		t.Errorf("column %q", got)
	}

	// English without a pack
	en, een, _ := newFormRig(t)
	een.addForm("Contact", contactFields...)
	eng := en.do("GET", "/admin/forms", "owner-token", nil, nil).Body.String()
	for _, w := range []string{"<h1>Forms</h1>", "Active forms", "Create form", "of 1", "Never"} {
		if !strings.Contains(eng, w) {
			t.Errorf("English list lacks %q", w)
		}
	}
}

func TestFormNewFollowsUserLanguage(t *testing.T) {
	t.Parallel()

	P := i18ntest.Pseudo
	pl := pseudoL(t)
	g, _ := pseudoFormRig(t)
	control := g.do("GET", "/admin/profile", "owner-token", nil, nil).Body.String()
	page := g.do("GET", "/admin/forms/new", "owner-token", nil, nil).Body.String()

	wantAt(t, page, `<h1>`, "New form", `</h1>`)
	wantAt(t, page, `<li aria-current="page">`, "New form", `</li>`)
	wantAt(t, page, `<li><a href="/admin/forms">`, "Forms", `</a></li>`)
	wantAt(t, page, `<legend class="hm-field__label">`, "Template", `</legend>`)
	wantAt(t, page, `for="name">`, "Name", ` <span class="hm-field__req">`)
	wantAt(t, page, `<span class="hm-field__req"><span class="hm-visually-hidden">(</span>`, "Required", `<span class="hm-visually-hidden">)</span>`)
	wantAt(t, page, `for="slug">`, "Identifier", `</label>`)
	wantAt(t, page, `for="description">`, "Description", `</label>`)
	wantAt(t, page, `<span>`, "Cancel", `</span></a>`)
	wantAt(t, page, `<button type="submit" class="hm-btn hm-btn--primary"><span>`, "Create form", `</span>`)
	wantOwn(t, page, control, "Only shown here, to you.")
	wantRaw(t, page, `<p class="hm-field__help" id="slug-help">`+esc(P("Used in the form's address. Leave empty to make it from the name."))+`</p>`)

	// the six template cards, titles and blurbs
	if len(formTemplateText) != 6 {
		t.Fatalf("%d template texts", len(formTemplateText))
	}
	for _, tpl := range form.Templates() {
		ids := formTemplateText[tpl.Key]
		wantRaw(t, page, `<span class="hm-radiocard__title">`+pl.T(ids[0])+`</span><span class="hm-muted">`+pl.T(ids[1])+`</span>`)
		if pl.T(ids[0]) == tpl.Name {
			t.Errorf("template %q title is not localized", tpl.Key)
		}
	}
}

func TestFormCreateErrorsFollowUserLanguage(t *testing.T) {
	t.Parallel()

	P := i18ntest.Pseudo
	pl := pseudoL(t)
	g, ff := pseudoFormRig(t)
	ff.addForm("Taken").Slug = "dup"
	post := func(v url.Values) string {
		t.Helper()
		rec := g.do("POST", "/admin/forms", "owner-token", v, nil)
		if rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("%v: %d", v, rec.Code)
		}
		return rec.Body.String()
	}
	link := func(id, label, msg string) string {
		return `<a href="#` + id + `">` + P(label) + `: ` + P(msg) + `</a>`
	}

	body := post(url.Values{"template": {"nope"}, "name": {""}, "slug": {"Bad Slug"}})
	wantRaw(t, body, link("name", "Name", "Enter a name"))
	wantRaw(t, body, link("slug", "Identifier", "Use lowercase letters, numbers and dashes"))
	wantRaw(t, body, link("template", "Template", "Choose one of the templates"))
	wantRaw(t, body, `<p class="hm-field__error" id="name-error">`+P("Enter a name")+`</p>`)
	wantRaw(t, body, `<h2 class="hm-formerrors__title">`+pl.Plural("admin.form.problems", 3)+`</h2>`)

	wantRaw(t, post(url.Values{"name": {strings.Repeat("n", 121)}}), `<p class="hm-field__error" id="name-error">`+P("Use at most 120 characters")+`</p>`)
	wantRaw(t, post(url.Values{"name": {"X"}, "description": {strings.Repeat("d", 501)}}), `<p class="hm-field__error" id="description-error">`+P("Use at most 500 characters")+`</p>`)
	wantRaw(t, post(url.Values{"name": {"X"}, "slug": {"dup"}}), `<p class="hm-field__error" id="slug-error">`+P("A form with this identifier already exists")+`</p>`)

	rec := g.do("POST", "/admin/forms", "owner-token", url.Values{"name": {"Fresh"}}, nil)
	if rec.Code != http.StatusSeeOther || flashText(t, rec) != pl.T(msgFormsCreated) {
		t.Errorf("create: %d flash %q", rec.Code, flashText(t, rec))
	}

	// the store fails
	fail := &zzCreateFail{fakeForms: ff}
	f, _, _ := newFormRig(t, func(d *Deps) { d.Growth.Forms = fail })
	pseudoDefault(t, f)
	rec = f.do("POST", "/admin/forms", "owner-token", url.Values{"name": {"Q"}}, nil)
	if rec.Code != 500 {
		t.Fatalf("create failure: %d", rec.Code)
	}
	wantAll(t, rec.Body.String(), "Something went wrong", "The form could not be created.")

	// English without a pack
	en, _, _ := newFormRig(t)
	if b := en.do("POST", "/admin/forms", "owner-token", url.Values{"name": {""}}, nil).Body.String(); !strings.Contains(b, "Enter a name") {
		t.Error("English create error lost")
	}
}

// zzCreateFail is a form store whose CreateForm, DeleteForm and UpdateForm fail.
type zzCreateFail struct{ *fakeForms }

func (zzCreateFail) CreateForm(context.Context, *form.CreateFormInput) (*form.Form, error) {
	return nil, errors.New("boom")
}
func (zzCreateFail) DeleteForm(context.Context, uuid.UUID) error { return errors.New("boom") }

func TestFormPagesFollowUserLanguage(t *testing.T) {
	t.Parallel()

	P := i18ntest.Pseudo
	pl := pseudoL(t)
	g, ff := pseudoFormRig(t)
	fm := ff.addForm("Contact", contactFields...)
	id := fm.ID.String()

	confirm := g.do("GET", "/admin/forms/delete/"+id, "owner-token", nil, nil).Body.String()
	wantRaw(t, confirm, `<h1>`+pl.T(msgFormsDeleteTitle, i18n.A("name", "Contact"))+`</h1>`)
	wantRaw(t, confirm, `<p>`+pl.T(msgFormsDeleteBody)+`</p>`)
	wantRaw(t, confirm, `<button type="submit" class="hm-btn hm-btn--danger"><span>`+P("Delete form")+`</span>`)

	// the loader's 404 and 500
	missing := g.do("GET", "/admin/forms/delete/"+uuid.NewString(), "owner-token", nil, nil)
	if missing.Code != 404 {
		t.Fatalf("unknown form: %d", missing.Code)
	}
	wantAll(t, missing.Body.String(), "Form not found", "That form does not exist.", "Back to forms")
	bad := g.do("GET", "/admin/forms/delete/zzz", "owner-token", nil, nil)
	wantAll(t, bad.Body.String(), "Form not found")

	loadFail := &zzLoadFail{fakeForms: ff}
	f, _, _ := newFormRig(t, func(d *Deps) { d.Growth.Forms = loadFail })
	pseudoDefault(t, f)
	rec := f.do("GET", "/admin/forms/delete/"+id, "owner-token", nil, nil)
	if rec.Code != 500 {
		t.Fatalf("load failure: %d", rec.Code)
	}
	wantAll(t, rec.Body.String(), "Something went wrong", "The form could not be loaded.")

	// the delete: flash, then the store failing
	del := g.do("POST", "/admin/forms/delete/"+id, "owner-token", url.Values{}, nil)
	if del.Code != 303 || flashText(t, del) != pl.T(msgFormsDeleted) {
		t.Errorf("delete: %d flash %q", del.Code, flashText(t, del))
	}
	other := ff.addForm("Other")
	fail := &zzCreateFail{fakeForms: ff}
	d, _, _ := newFormRig(t, func(d *Deps) { d.Growth.Forms = fail })
	pseudoDefault(t, d)
	rec = d.do("POST", "/admin/forms/delete/"+other.ID.String(), "owner-token", url.Values{}, nil)
	if rec.Code != 500 {
		t.Fatalf("delete failure: %d", rec.Code)
	}
	wantAll(t, rec.Body.String(), "The form could not be deleted.")

	// the forms service is off
	off := newRig(t)
	pseudoDefault(t, off)
	for _, p := range []string{"/admin/forms", "/admin/forms/new"} {
		rec := off.do("GET", p, "owner-token", nil, nil)
		if rec.Code != 503 {
			t.Fatalf("%s: %d", p, rec.Code)
		}
		wantAll(t, rec.Body.String(), "Not available", "Forms is not available on this server.")
	}

	// the tabs of the Forms pages
	a := &Admin{adminPath: "/admin", deps: Deps{AdminLanguages: shippedLanguages(t)}}
	tabs := a.formsTabs(pl, roleViewer("owner"), "forms")
	if len(tabs) != 3 || tabs[0].Label != P("Forms") || tabs[1].Label != P("Submissions") || tabs[2].Label != P("Spam") {
		t.Errorf("forms tabs %+v", tabs)
	}
}

// zzLoadFail is a form store whose GetForm fails.
type zzLoadFail struct{ *fakeForms }

func (zzLoadFail) GetForm(context.Context, uuid.UUID) (*form.Form, error) {
	return nil, errors.New("boom")
}

func TestFormDuplicateFollowsUserLanguage(t *testing.T) {
	t.Parallel()

	pl := pseudoL(t)
	g, ff := pseudoFormRig(t)
	fm := ff.addForm("Contact", contactFields...)
	dup := "/admin/forms/design/" + fm.ID.String() + "/duplicate"
	settings := "/admin/forms/design/" + fm.ID.String() + "/settings"

	bad := g.do("POST", dup, "owner-token", url.Values{"slug": {"Bad Slug"}}, nil)
	if bad.Code != 303 || bad.Header().Get("Location") != settings || flashText(t, bad) != pl.T(msgFormsDupSlugInvalid) {
		t.Errorf("bad identifier: %d flash %q", bad.Code, flashText(t, bad))
	}
	taken := g.do("POST", dup, "owner-token", url.Values{"slug": {"contact"}}, nil)
	if got, want := flashText(t, taken), pl.T(msgFormsDupSlugTaken, i18n.A("slug", "contact")); got != want || !strings.Contains(got, "contact") {
		t.Errorf("taken identifier flash %q, want %q", got, want)
	}
	ok := g.do("POST", dup, "owner-token", url.Values{}, nil)
	if ok.Code != 303 || flashText(t, ok) != pl.T(msgFormsDuplicated) {
		t.Errorf("duplicate: %d flash %q", ok.Code, flashText(t, ok))
	}
	var cp *form.Form
	for _, f := range ff.forms {
		if f.ID != fm.ID {
			cp = f
		}
	}
	if cp == nil || cp.Name != "Copy of Contact" {
		t.Errorf("the stored name must stay English data: %+v", cp)
	}

	// no free identifier: every create finds the slug taken
	full := &zzSlugTaken{fakeForms: ff}
	f, _, _ := newFormRig(t, func(d *Deps) { d.Growth.Forms = full })
	pseudoDefault(t, f)
	rec := f.do("POST", dup, "owner-token", url.Values{}, nil)
	if rec.Code != 409 {
		t.Fatalf("no free identifier: %d", rec.Code)
	}
	wantAll(t, rec.Body.String(), "Could not duplicate", "No free identifier was found for the copy. Rename a form and try again.")

	// the store failing, and the pause failing
	boom := &zzCreateFail{fakeForms: ff}
	b, _, _ := newFormRig(t, func(d *Deps) { d.Growth.Forms = boom })
	pseudoDefault(t, b)
	rec = b.do("POST", dup, "owner-token", url.Values{}, nil)
	if rec.Code != 500 {
		t.Fatalf("duplicate failure: %d", rec.Code)
	}
	wantAll(t, rec.Body.String(), "The form could not be duplicated.")
	pause := &zzPauseFail{fakeForms: ff}
	p, _, _ := newFormRig(t, func(d *Deps) { d.Growth.Forms = pause })
	pseudoDefault(t, p)
	rec = p.do("POST", dup, "owner-token", url.Values{}, nil)
	if rec.Code != 500 {
		t.Fatalf("pause failure: %d", rec.Code)
	}
	wantAll(t, rec.Body.String(), "The copy was made but could not be paused.")
}

// zzSlugTaken is a form store that refuses every create as a taken identifier.
type zzSlugTaken struct{ *fakeForms }

func (zzSlugTaken) CreateForm(context.Context, *form.CreateFormInput) (*form.Form, error) {
	return nil, form.ErrSlugAlreadyExists
}

// zzPauseFail is a form store whose UpdateForm fails.
type zzPauseFail struct{ *fakeForms }

func (zzPauseFail) UpdateForm(context.Context, uuid.UUID, *form.UpdateFormInput) (*form.Form, error) {
	return nil, errors.New("boom")
}

func TestFormDesignFollowsUserLanguage(t *testing.T) {
	t.Parallel()

	P := i18ntest.Pseudo
	pl := pseudoL(t)
	g, ff := pseudoFormRig(t)
	fm := ff.addForm("Contact", contactFields...)
	ff.addSub(fm, form.SubmissionStatusNew, time.Now(), map[string]any{"name": "Ada"})
	body := g.do("GET", "/admin/forms/design/"+fm.ID.String(), "owner-token", nil, nil).Body.String()

	wantRaw(t, body, `<title>`+pl.T(msgFormsDesignTitle, i18n.A("name", "Contact"))+` · `)
	wantRaw(t, body, `<li><a href="/admin/forms">`+P("Forms")+`</a></li><li aria-current="page">Contact</li>`)
	wantRaw(t, body, `<h1 class="hm-visually-hidden">`+pl.T("admin.forms.design_h1", i18n.A("name", "Contact"))+`</h1>`)
	wantRaw(t, body, `<nav class="hm-tabs" aria-label="`+P("Form sections")+`">`)
	for _, c := range []struct{ en, after string }{
		{"Build", `</a>`}, {"Settings", `</a>`}, {"Submissions", ` <span class="hm-tabs__count">`}, {"Share and embed", `</a>`},
	} {
		wantAt(t, body, `</svg>`, c.en, c.after)
	}
	wantRaw(t, body, `<option value="active" selected>`+P("Active")+`</option><option value="inactive">`+P("Paused")+`</option><option value="archived">`+P("Archived")+`</option>`)
	wantAt(t, body, `<div class="hm-callout__body">`, "The form designer needs JavaScript.", `</div>`)
	wantAt(t, body, `<span>`, "Add a field", `</span></button>`)
	wantRaw(t, body, `id="fd-add-sheet" aria-label="`+P("Add a field")+`"`)
	wantRaw(t, body, `<section class="hm-fd__canvas" aria-label="`+P("Form")+`"`)
	wantRaw(t, body, `<aside class="hm-fd__inspector" aria-label="`+P("Field settings")+`"`)
	wantRaw(t, body, `role="group" aria-label="`+P("View")+`">`)
	wantRaw(t, body, `</svg>`+P("Edit")+`</button>`)
	wantRaw(t, body, `</svg>`+P("Try it")+`</button>`)
	wantRaw(t, body, `role="group" aria-label="`+P("Screen size")+`">`)
	wantRaw(t, body, `aria-label="`+P("Desktop")+`" data-hm-fd-device="desktop" title="`+P("Desktop")+`"`)
	wantRaw(t, body, `aria-label="`+P("Phone")+`" data-hm-fd-device="phone" title="`+P("Phone")+`"`)
	wantRaw(t, body, `<template data-hm-bs-act><button type="button" class="hm-btn hm-btn--secondary hm-btn--sm"><span>`+P("Action")+`</span>`)
	wantRaw(t, body, `<template data-hm-bs-iconact><button type="button" class="hm-btn hm-btn--ghost hm-btn--sm hm-btn--icon" aria-label="`+P("Action")+`">`)

	// the other designer tabs read the same helpers
	share := g.do("GET", "/admin/forms/design/"+fm.ID.String()+"/share", "owner-token", nil, nil).Body.String()
	wantAt(t, share, `</svg>`, "Build", `</a>`)
	wantRaw(t, share, `<span class="hm-badge__dot" aria-hidden="true"></span>`+P("Active")+`</span>`)
	settings := g.do("GET", "/admin/forms/design/"+fm.ID.String()+"/settings", "owner-token", nil, nil).Body.String()
	wantRaw(t, settings, `<option value="active" selected>`+P("Active")+`</option><option value="inactive">`+P("Paused")+`</option><option value="archived">`+P("Archived")+`</option>`)

	// the Forms tabs of the spam page come from formsTabsFor
	g.a.deps.Spam = newFakeSpam()
	spamPage := g.do("GET", "/admin/forms/spam", "owner-token", nil, nil).Body.String()
	wantRaw(t, spamPage, `<li><a class="hm-tabs__tab" href="/admin/forms">`+P("Forms")+`</a></li>`)
	wantRaw(t, spamPage, `<li><a class="hm-tabs__tab" href="/admin/forms/submissions">`+P("Submissions")+`</a></li>`)
	wantRaw(t, spamPage, `<li><a class="hm-tabs__tab" href="/admin/forms/spam" aria-current="page">`+P("Spam")+`</a></li>`)

	// English without a pack
	en, een, _ := newFormRig(t)
	e := een.addForm("Contact", contactFields...)
	eb := en.do("GET", "/admin/forms/design/"+e.ID.String(), "owner-token", nil, nil).Body.String()
	for _, w := range []string{"<title>Design form: Contact", `<h1 class="hm-visually-hidden">Design Contact</h1>`, `aria-label="Form sections"`, `<option value="inactive">Paused</option>`, "The form designer needs JavaScript.", `aria-label="Screen size"`} {
		if !strings.Contains(eb, w) {
			t.Errorf("English designer lacks %q", w)
		}
	}
}

// Each template card's text is the service's: a new template or an edited
// name or blurb must be mirrored in the admin ids.
func TestFormTemplateTextsMatchService(t *testing.T) {
	t.Parallel()

	l := adminEnglish()
	tpls := form.Templates()
	if len(formTemplateText) != len(tpls) {
		t.Errorf("%d template texts for %d templates", len(formTemplateText), len(tpls))
	}
	for _, tpl := range tpls {
		ids, ok := formTemplateText[tpl.Key]
		if !ok {
			t.Errorf("template %q has no admin ids", tpl.Key)
			continue
		}
		if got := l.T(ids[0]); got != tpl.Name {
			t.Errorf("template %q title %q, service %q", tpl.Key, got, tpl.Name)
		}
		if got := l.T(ids[1]); got != tpl.Blurb {
			t.Errorf("template %q blurb %q, service %q", tpl.Key, got, tpl.Blurb)
		}
	}
}
