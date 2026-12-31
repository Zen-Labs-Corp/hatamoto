package admin

import (
	"strings"
	"testing"

	"hatamoto.dev/core/internal/form"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/i18n/i18ntest"
)

func TestFormShareFollowsUserLanguage(t *testing.T) {
	t.Parallel()

	P := i18ntest.Pseudo
	pl := pseudoL(t)
	g, ff := pseudoFormRig(t)
	contact := ff.addForm("Contact", contactFields...)
	solo := ff.addForm("Solo", contactFields[0])
	paused := ff.addForm("Paused one", contactFields...)
	paused.Status = form.StatusInactive
	paused.Settings.EnableCaptcha = true
	share := func(id string) string {
		return g.do("GET", "/admin/forms/design/"+id+"/share", "owner-token", nil, nil).Body.String()
	}
	body := share(contact.ID.String())

	// header, crumbs, tabs
	wantRaw(t, body, `<title>`+esc(pl.T(msgFormsShareTitle, i18n.A("name", "Contact")))+` · `)
	wantAt(t, body, `<h1>`, "Share and embed", `</h1>`)
	wantAt(t, body, `<li><a href="/admin/forms">`, "Forms", `</a></li>`)
	wantAt(t, body, `<nav class="hm-tabs" aria-label="`, "Form sections", `">`)

	// the usage table
	wantAt(t, body, `<caption class="hm-visually-hidden">`, "Where this form is used", `</caption>`)
	for _, c := range []struct{ attrs, en string }{
		{` class="hm-col-title"`, "Page"}, {``, "Title"}, {` class="hm-table__right"`, "Views, 30 days"},
		{` class="hm-table__right"`, "Submissions"}, {` class="hm-table__right"`, "Conversion"},
	} {
		wantAt(t, body, `<th scope="col"`+c.attrs+`>`, c.en, `</th>`)
	}
	wantRaw(t, body, `<span>`+P("Open page")+`</span></a>`)
	wantRaw(t, body, `aria-label="`+esc(pl.T(msgFormsShareOpenPageAria, i18n.A("path", "/f/contact")))+`"`)
	wantRaw(t, body, `<span class="hm-visually-hidden">`+P("Actions")+`</span></th>`)
	for _, note := range []string{"Shown on every page that uses it", "Not published", "Hosted form page"} {
		wantAt(t, body, `<td data-label="`+P("Title")+`">`, note, `</td>`)
	}
	eb := share(paused.ID.String())
	wantAt(t, eb, `<p class="hm-empty__title">`, "Not on any page yet", `</p>`)
	wantAt(t, eb, `<p class="hm-muted">`, "Add a Form block to a page, or use one of the options below.", `</p>`)

	// cards and copy rows
	for _, c := range []struct{ id, title string }{
		{"form-usage", "Where this form is used"}, {"form-editor", "In the page editor"},
		{"form-shortcode", "Shortcode and link"}, {"form-html", "Your own HTML"},
	} {
		wantAt(t, body, `<h2 class="hm-card__title" id="`+c.id+`-title">`, c.title, `</h2>`)
	}
	for _, c := range []struct{ card, en string }{
		{"form-usage", "Views are visits that started on the page, so a page people reach mid-visit can show fewer views than submissions."},
		{"form-editor", "Add a Form block and pick this form. Edits here show up everywhere it is used, with no copy to keep in sync."},
		{"form-html", "Build the markup yourself and post to the form address. Fields are matched by name, and the same checks, spam rules and notifications apply."},
	} {
		wantAt(t, body[strings.Index(body, `id="`+c.card+`-title"`):], `</h2><p class="hm-muted">`, c.en, `</p>`)
	}
	for _, c := range []struct{ id, label, help string }{
		{"share-shortcode", "Shortcode", "For rich text and templates. It shows nothing while the form is paused."},
		{"share-link", "Link to just the form", "A plain page with only this form, for emails, QR codes and ads."},
		{"share-endpoint", "Endpoint", "For scripts that send the form as JSON or a form post."},
		{"share-html", "HTML", ""},
	} {
		wantAt(t, body, `<label class="hm-field__label" for="`+c.id+`">`, c.label, `</label>`)
		if c.help != "" {
			wantAt(t, body, `<p class="hm-field__help" id="`+c.id+`-help">`, c.help, `</p>`)
		}
	}
	for _, c := range []struct{ field, label string }{
		{"share-shortcode", "Copy shortcode"}, {"share-link", "Copy link"}, {"share-endpoint", "Copy endpoint"}, {"share-html", "Copy HTML"},
	} {
		wantRaw(t, body, `data-hm-copy-field="`+c.field+`"><span>`+P(c.label)+`</span>`)
	}

	// the block line: the word in <strong>, the rest from the plural id
	wantRaw(t, body, `<strong>`+P("Form")+`</strong> `+pl.Plural("admin.forms.share_block_line", 3, i18n.A("name", "Contact")))
	wantRaw(t, share(solo.ID.String()), `<strong>`+P("Form")+`</strong> `+pl.Plural("admin.forms.share_block_line", 1, i18n.A("name", "Solo")))

	// a paused form with the spam check
	pb := share(paused.ID.String())
	wantAt(t, pb, `<p class="hm-callout__title">`, "This form is paused", `</p>`)
	wantAt(t, pb, `<div class="hm-callout__body">`, "The link below shows a not found page and the shortcode and Form block show nothing until you set the form to Active. Visitors cannot send it while it is paused.", `</div>`)
	wantAt(t, pb, `<p class="hm-muted">`, "This form uses the spam check widget, which plain HTML cannot show. Use the Form block, the shortcode or the link instead.", `</p>`)
	if strings.Contains(body, P("This form is paused")) {
		t.Error("an active form is described as paused")
	}

	// English without a pack
	en, een, _ := newFormRig(t)
	e := een.addForm("Contact", contactFields...)
	engl := en.do("GET", "/admin/forms/design/"+e.ID.String()+"/share", "owner-token", nil, nil).Body.String()
	for _, want := range []string{"Share and embed: Contact", "Where this form is used", "Hosted form page", "Copy shortcode", "Link to just the form", "Your own HTML", "<strong>Form</strong> block: Contact, 3 fields"} {
		if !strings.Contains(engl, want) {
			t.Errorf("English share tab lacks %q", want)
		}
	}
}
