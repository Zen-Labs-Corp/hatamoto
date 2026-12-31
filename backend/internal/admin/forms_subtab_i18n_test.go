package admin

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/form"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/i18n/i18ntest"
)

// subTabFixture is a form with a text, an email and a radio column and three
// submissions: a new one, a read one with every drawer detail, and a spam one.
type subTabFixture struct {
	form  *form.Form
	read  *form.FormSubmission
	empty *form.FormSubmission
	base  string
}

func subTabForm(ff *fakeForms) subTabFixture {
	fm := ff.addForm("Contact",
		form.FormField{ID: "a", Type: form.FieldTypeText, Label: "Name", Name: "name"},
		form.FormField{ID: "b", Type: form.FieldTypeEmail, Label: "Email", Name: "email"},
		form.FormField{ID: "r", Type: form.FieldTypeRadio, Label: "Plan", Name: "plan"},
	)
	now := time.Now()
	ff.addSub(fm, form.SubmissionStatusNew, now.Add(-time.Hour), map[string]any{"name": "Ada", "email": "ada@example.com"})
	read := ff.addSub(fm, form.SubmissionStatusRead, now.Add(-30*time.Hour), map[string]any{"name": "Bob", "plan": true})
	read.Metadata = form.SubmissionMetadata{
		UserAgent: "iPhone Mobile",
		Referrer:  "https://ref.example/x",
		PageURL:   "https://site.example/contact",
		Consent: []form.ConsentRecord{
			{Label: "Terms", Version: "v1"},
			{Label: "Privacy", Link: "https://site.example/privacy", Version: "v2"},
		},
	}
	ff.addSub(fm, form.SubmissionStatusSpam, now.Add(-72*time.Hour), map[string]any{"name": "Cy"})
	empty := ff.addSub(fm, form.SubmissionStatusRead, now.Add(-100*24*time.Hour), nil)
	return subTabFixture{form: fm, read: read, empty: empty, base: "/admin/forms/design/" + fm.ID.String() + "/submissions"}
}

// subListSubsFail is a form store whose ListSubmissions fails.
type subListSubsFail struct{ *fakeForms }

func (subListSubsFail) ListSubmissions(context.Context, uuid.UUID, *form.ListSubmissionsParams) ([]*form.FormSubmission, int, error) {
	return nil, 0, errors.New("boom")
}

var drawerHX = map[string]string{"HX-Request": "true", "HX-Target": "hm-ss-drawer"}

func TestSubmissionsTabFollowsUserLanguage(t *testing.T) {
	t.Parallel()

	pl := pseudoL(t)
	P := i18ntest.Pseudo
	g, ff := pseudoFormRig(t)
	fx := subTabForm(ff)
	body := g.do("GET", fx.base, "owner-token", nil, nil).Body.String()

	wantRaw(t, body, `<title>`, pl.T(msgFormsSubsTitle, i18n.A("name", "Contact")))
	wantRaw(t, body, `<div class="hm-pageheader__title"><h1>`, P("Submissions"), `</h1>`)
	wantRaw(t, body, `<nav class="hm-tabs" aria-label="`, P("Form sections"), `"`)
	wantRaw(t, body, `<h2 class="hm-card__title" id="ss-activity-title">`, P("Submissions, last 30 days"), `</h2>`)
	wantRaw(t, body, `<label class="hm-visually-hidden" for="ss-q">`, P("Search answers"), `</label>`)
	wantRaw(t, body, `role="status">`, pl.Plural(msgFormsSubsSummary, 4, i18n.A("n", "4")), `</p>`)
	for _, label := range []string{"Submissions", "Unread", "Conversion", "Spam"} {
		wantRaw(t, body, `<dt class="hm-statcard__label">`, P(label), `</dt>`)
	}
	wantRaw(t, body, `<dd class="hm-statcard__value">`, P("Not available"), `</dd>`)
	wantRaw(t, body, `<dd class="hm-statcard__note hm-muted">`, P("Last 30 days"), `</dd>`)
	wantRaw(t, body, `href="/admin/forms/submissions/export.csv?form=`+fx.form.ID.String()+`"`)
	wantRaw(t, body, `<span>`, P("Export CSV"), `</span>`)

	// the table: caption, columns, badge, row label, bulk bar, status filter
	caption := pl.T(msgFormsSubsCaption, i18n.A("name", "Contact"))
	wantRaw(t, body, `<caption class="hm-visually-hidden">`, caption, `</caption>`)
	for _, col := range []string{"From", "Email", "Page", "Received"} {
		wantRaw(t, body, `">`, P(col), `</th>`)
	}
	wantRaw(t, body, `<span class="hm-badge__dot" aria-hidden="true"></span>`, P("New"), `</span>`)
	wantRaw(t, body, pl.T(msgFormsRowFrom, i18n.A("name", "Ada")), `~`)
	for _, label := range []string{"Mark read", "Mark as spam", "Delete"} {
		wantRaw(t, body, `<span>`, P(label), `</span></button>`)
	}
	wantRaw(t, body, `<legend class="hm-visually-hidden">`, P("Status"), `</legend>`)
	for _, label := range []string{"All", "Unread", "Read", "Spam"} {
		wantRaw(t, body, `<span class="hm-segmented__btn">`, P(label), `</span>`)
	}
	wantRaw(t, body, `<td data-label="Plan">`, P("Yes"))
	wantRaw(t, body, `hx-target="#hm-ss-drawer">`, pl.T(msgFormsAnonymous), `</a>`)

	// states
	nomatch := g.do("GET", fx.base+"?q=zzz", "owner-token", nil, nil).Body.String()
	wantAt(t, nomatch, `<p class="hm-empty__title">`, "No submissions match", `</p>`)
	wantRaw(t, nomatch, `<p class="hm-muted">`, P("Try a different word or status."), `</p>`)
	wantRaw(t, nomatch, `<span>`, P("Clear filters"), `</span>`)
	none := ff.addForm("Empty", contactFields...)
	blank := g.do("GET", "/admin/forms/design/"+none.ID.String()+"/submissions", "owner-token", nil, nil).Body.String()
	wantAt(t, blank, `<p class="hm-empty__title">`, "No submissions", `</p>`)
	wantRaw(t, blank, `<p class="hm-muted">`, P("Submissions appear here when visitors send this form."), `</p>`)
	one := ff.addForm("One", contactFields...)
	ff.addSub(one, form.SubmissionStatusRead, time.Now(), map[string]any{"name": "Solo"})
	solo := g.do("GET", "/admin/forms/design/"+one.ID.String()+"/submissions", "owner-token", nil, nil).Body.String()
	wantRaw(t, solo, `role="status">`, pl.Plural(msgFormsSubsSummary, 1, i18n.A("n", "1")), `</p>`)

	// English without a pack
	eg, eff, _ := newFormRig(t)
	efx := subTabForm(eff)
	en := eg.do("GET", efx.base, "owner-token", nil, nil).Body.String()
	for _, want := range []string{
		`<title>Submissions: Contact`,
		`role="status">4 submissions</p>`,
		`<caption class="hm-visually-hidden">Submissions of Contact</caption>`,
		`<h1>Submissions</h1>`,
		`<dd class="hm-statcard__note hm-muted">Last 30 days</dd>`,
		`<dd class="hm-statcard__value">Not available</dd>`,
		`<legend class="hm-visually-hidden">Status</legend>`,
		`<span>Export CSV</span>`,
	} {
		if !strings.Contains(en, want) {
			t.Errorf("English tab lacks %q", want)
		}
	}
	eone := eff.addForm("One", contactFields...)
	eff.addSub(eone, form.SubmissionStatusRead, time.Now(), map[string]any{"name": "Solo"})
	if body := eg.do("GET", "/admin/forms/design/"+eone.ID.String()+"/submissions", "owner-token", nil, nil).Body.String(); !strings.Contains(body, `role="status">1 submission</p>`) {
		t.Error("English summary of one submission")
	}
}

func TestSubmissionDrawerWordsFollowUserLanguage(t *testing.T) {
	t.Parallel()

	pl := pseudoL(t)
	P := i18ntest.Pseudo
	g, ff := pseudoFormRig(t)
	fx := subTabForm(ff)
	g.a.deps.Growth.FormMail = &fakeFormMail{on: true}
	page := g.do("GET", fx.base+"?s="+fx.read.ID.String(), "owner-token", nil, nil).Body.String()
	partial := g.do("GET", fx.base+"?s="+fx.read.ID.String(), "owner-token", nil, drawerHX).Body.String()
	editor := g.do("GET", fx.base+"?s="+fx.read.ID.String(), "editor-token", nil, drawerHX).Body.String()
	blank := g.do("GET", fx.base+"?s="+fx.empty.ID.String(), "owner-token", nil, drawerHX).Body.String()

	// both render paths read the pack
	for _, body := range []string{page, partial} {
		wantRaw(t, body, `<nav class="hm-row" aria-label="`, P("Submissions"), `"`)
		wantRaw(t, body, `title="`, P("Previous (k)"), `"`)
		wantRaw(t, body, `aria-label="`, P("Previous submission"), `"`)
		wantRaw(t, body, `<span>`, P("Mark as spam"), `</span></button></form>`)
		wantRaw(t, body, `<span>`, P("Mark unread"), `</span></button></form>`)
		wantRaw(t, body, `<span>`, P("Delete"), `</span></a>`)
		wantRaw(t, body, `<div class="hm-menu" id="hm-ss-more" popover role="menu" aria-label="`, P("More actions"), `"`)
		wantRaw(t, body, `role="menuitem">`, P("Archive"), `</button>`)
		wantRaw(t, body, `<span>`, P("Forward"), `</span></button>`)
		wantRaw(t, body, `placeholder="`, P("name@example.com, ..."), `"`)
		wantRaw(t, body, `<dt>`, P("Received"), `</dt>`)
		wantRaw(t, body, `<dt>`, P("Page"), `</dt><dd>/contact</dd>`)
		wantRaw(t, body, `<dt>`, P("Referrer"), `</dt>`)
		wantRaw(t, body, `<dt>`, P("Device"), `</dt><dd>`, P("mobile"), `</dd>`)
		wantRaw(t, body, `<dt>`, P("Consent"), `</dt><dd>`, pl.T(msgFormsConsentVersion, i18n.A("label", "Terms"), i18n.A("version", "v1")), `</dd>`)
		wantRaw(t, body, `<dt>`, P("Location"), `</dt><dd>`, P("Not recorded"), `</dd>`)
		wantRaw(t, body, `<dt>`, P("Notifications go to"), `</dt><dd>`, P("the site address"), `</dd>`)
		wantRaw(t, body, `<dt>`, P("Webhooks"), `</dt><dd>`, P("None"), `</dd>`)
		wantRaw(t, body, `class="hm-ss__answer-value">`, P("Yes"), `</p>`)
		wantRaw(t, body, `<span class="hm-ss__empty">`, P("Not answered"), `</span>`)
		// the Required marker of hm/field follows the drawer's language (adminLocalizerOf, map "V")
		wantRaw(t, body, `<span class="hm-field__req"><span class="hm-visually-hidden">(</span>`, P("Required"), `<span class="hm-visually-hidden">)</span></span>`)
	}
	// the consent with a link and the dialog chrome (the page only)
	wantRaw(t, partial, `<dd>`, pl.T(msgFormsConsentLinkVersion, i18n.A("label", "Privacy"), i18n.A("link", "https://site.example/privacy"), i18n.A("version", "v2")), `</dd>`)
	wantRaw(t, page, P("Submission"), `</h2>`)
	wantRaw(t, page, `<span>`, P("Close"), `</span></button></form>`)
	wantRaw(t, partial, P("Forward by email"))

	// a submission without data or metadata
	wantRaw(t, blank, `<p><strong>`, pl.T(msgFormsAnonymous), `</strong></p>`)
	wantRaw(t, blank, `<dt>`, P("Notifications go to"), `</dt><dd>`, P("the site address"), `</dd>`)

	// an editor sees no Webhooks row, but still the pack
	if strings.Contains(editor, P("Webhooks")) {
		t.Error("an editor's drawer lists webhooks")
	}
	wantRaw(t, editor, `<dt>`, P("Device"), `</dt>`)

	// a file answer: Download and the link note
	fg, ffm, fsub, _, _ := fileRig(t)
	pseudoDefault(t, fg)
	fg.a.deps.Growth.FormFileLinkCounts = func(_ context.Context, _ uuid.UUID) (map[string]FileLinkCounts, error) {
		return map[string]FileLinkCounts{"cv": {2, 1}}, nil
	}
	fbody := fg.do("GET", "/admin/forms/design/"+ffm.ID.String()+"/submissions?s="+fsub.ID.String(), "owner-token", nil, drawerHX).Body.String()
	wantRaw(t, fbody, `<span>`, P("Download"), `</span></a>`)
	note := pl.T(msgFormsLinkNote,
		i18n.A("links", pl.Plural(msgFormsTimes, 2, i18n.A("n", "2"))),
		i18n.A("downloads", pl.Plural(msgFormsTimes, 1, i18n.A("n", "1"))))
	wantRaw(t, fbody, `<p class="hm-muted">`, note, `</p>`)

	// English without a pack
	eg, eff, _ := newFormRig(t)
	efx := subTabForm(eff)
	en := eg.do("GET", efx.base+"?s="+efx.read.ID.String(), "owner-token", nil, drawerHX).Body.String()
	for _, want := range []string{
		`<dt>Device</dt><dd>mobile</dd>`,
		`<dt>Consent</dt><dd>Terms, version v1</dd>`,
		`<dd>Privacy (https://site.example/privacy), version v2</dd>`,
		`<dt>Location</dt><dd>Not recorded</dd>`,
		`<dt>Notifications go to</dt><dd>the site address</dd>`,
		`<dt>Webhooks</dt><dd>None</dd>`,
		`role="menuitem">Archive</button>`,
		`title="Previous (k)"`,
	} {
		if !strings.Contains(en, want) {
			t.Errorf("English drawer lacks %q", want)
		}
	}
}

func TestSubmissionsTabErrorsFollowUserLanguage(t *testing.T) {
	t.Parallel()

	pl := pseudoL(t)
	P := i18ntest.Pseudo
	g, ff := pseudoFormRig(t)
	fx := subTabForm(ff)
	other := ff.addForm("Other", contactFields...)
	osub := ff.addSub(other, form.SubmissionStatusNew, time.Now(), map[string]any{"name": "Z"})

	rec := g.do("GET", fx.base+"?s="+osub.ID.String(), "owner-token", nil, nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("wrong form: %d", rec.Code)
	}
	wantErrorPage(t, rec.Body.String(), "Submission not found", "That submission does not belong to this form.")
	wantRaw(t, rec.Body.String(), `<span>`, P("Back to submissions"), `</span>`)

	get := pseudoStoreRig(t, subGetFail{ff})
	rec = get.do("GET", fx.base+"?s="+fx.read.ID.String(), "owner-token", nil, nil)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("get fail: %d", rec.Code)
	}
	wantErrorPage(t, rec.Body.String(), "Something went wrong", "The submission could not be loaded.")

	list := pseudoStoreRig(t, subListSubsFail{ff})
	rec = list.do("GET", fx.base, "owner-token", nil, nil)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("list fail: %d", rec.Code)
	}
	wantErrorPage(t, rec.Body.String(), "Something went wrong", "The submissions could not be loaded.")

	fg, _, _, _, path := fileRig(t)
	pseudoDefault(t, fg)
	rec = fg.do("GET", strings.TrimSuffix(path, "cv")+"nope", "owner-token", nil, nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("file: %d", rec.Code)
	}
	wantErrorPage(t, rec.Body.String(), "Not found", "That file does not exist.")

	// a store that cannot open the file (the form's directory is unreadable)
	t.Run("file open failure", func(t *testing.T) {
		if os.Geteuid() == 0 {
			t.Skip("root ignores permissions")
		}
		dir := t.TempDir()
		og, ofm, _, _, opath := fileRigAt(t, dir)
		pseudoDefault(t, og)
		formDir := filepath.Join(dir, ofm.ID.String())
		if err := os.Chmod(formDir, 0); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(formDir, 0o700) })
		if _, err := os.ReadDir(formDir); err == nil {
			t.Skip("directory modes are not enforced")
		}
		rec := og.do("GET", opath, "owner-token", nil, nil)
		if rec.Code != http.StatusInternalServerError {
			t.Fatalf("file open fail: %d", rec.Code)
		}
		wantErrorPage(t, rec.Body.String(), "Something went wrong", "The file could not be opened.")
	})
	// the drawer partial 500 (forms_tabs.go) needs a render failure that cannot be forced
	// cleanly; the literal ratchet covers it (a counted http.Error literal fails there).

	// the body cap runs before the guard: the site's admin language answers
	req := httptest.NewRequest(http.MethodPost, "/admin/forms/new", strings.NewReader("x=1"))
	req.ContentLength = maxFormBody + 1
	big := httptest.NewRecorder()
	g.h.ServeHTTP(big, req)
	if big.Code != http.StatusRequestEntityTooLarge || big.Body.String() != pl.T(msgErrBodyTooLarge)+"\n" {
		t.Errorf("413: %d %q", big.Code, big.Body.String())
	}

	// English without a pack
	eg, _, _ := newFormRig(t)
	ereq := httptest.NewRequest(http.MethodPost, "/admin/forms/new", strings.NewReader("x=1"))
	ereq.ContentLength = maxFormBody + 1
	erec := httptest.NewRecorder()
	eg.h.ServeHTTP(erec, ereq)
	if erec.Code != http.StatusRequestEntityTooLarge || erec.Body.String() != "request body too large\n" {
		t.Errorf("English 413: %d %q", erec.Code, erec.Body.String())
	}
}
