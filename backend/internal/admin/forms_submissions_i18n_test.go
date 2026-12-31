package admin

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/form"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/i18n/i18ntest"
)

// subGetFail is a form store whose GetSubmission fails.
type subGetFail struct{ *fakeForms }

func (subGetFail) GetSubmission(context.Context, uuid.UUID) (*form.FormSubmission, error) {
	return nil, errors.New("boom")
}

// subListFormsFail is a form store whose ListForms fails.
type subListFormsFail struct{ *fakeForms }

func (subListFormsFail) ListForms(context.Context, string) ([]*form.Form, error) {
	return nil, errors.New("boom")
}

// subUpdateFail is a form store whose UpdateSubmission fails.
type subUpdateFail struct{ *fakeForms }

func (subUpdateFail) UpdateSubmission(context.Context, uuid.UUID, *form.UpdateSubmissionInput) (*form.FormSubmission, error) {
	return nil, errors.New("boom")
}

// subDeleteFail is a form store whose DeleteSubmission fails.
type subDeleteFail struct{ *fakeForms }

func (subDeleteFail) DeleteSubmission(context.Context, uuid.UUID) error { return errors.New("boom") }

// pseudoStoreRig is a forms rig with the pseudo pack as the admin default over store.
func pseudoStoreRig(t *testing.T, store FormStore) *rig {
	t.Helper()
	g, _, _ := newFormRig(t, func(d *Deps) { d.Growth.Forms = store })
	pseudoDefault(t, g)
	return g
}

// wantErrorPage asserts an error screen: heading and message in the pack.
func wantErrorPage(t *testing.T, body, heading, message string) {
	t.Helper()
	wantAt(t, body, `<h1 class="hm-empty__title">`, heading, `</h1>`)
	wantAt(t, body, `</h1><p class="hm-muted">`, message, `</p>`)
}

func TestSubmissionTrackerFollowsUserLanguage(t *testing.T) {
	t.Parallel()

	pl := pseudoL(t)
	g, ff := pseudoFormRig(t)
	contact := ff.addForm("Contact", contactFields...)
	now := time.Now()
	ago := func(days int) time.Time { return now.Add(-time.Duration(days) * 24 * time.Hour) }
	for range 2 {
		ff.addSub(contact, form.SubmissionStatusRead, ago(1), map[string]any{"name": "Ada"})
	}
	ff.addSub(contact, form.SubmissionStatusRead, ago(3), map[string]any{"name": "Bob"})
	solo := ff.addForm("Solo", contactFields...)
	ff.addSub(solo, form.SubmissionStatusRead, ago(2), map[string]any{"name": "Cy"})

	body := g.do("GET", "/admin/forms/design/"+contact.ID.String()+"/submissions", "owner-token", nil, nil).Body.String()
	wantRaw(t, body, `<ol class="hm-tracker" aria-label="`+pl.T(msgFormsTrackerLabel)+`"`)

	day := func(daysAgo int) string {
		return analyticsNow().In(g.a.siteLocation(t.Context())).AddDate(0, 0, -daysAgo).Format("2 Jan")
	}
	tips := func(f *form.Form) []string {
		_, tr, err := g.a.submissionOverview(t.Context(), ff, f)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, b := range tr.Blocks {
			out = append(out, b.Tip)
		}
		return out
	}
	has := func(got []string, want string) {
		t.Helper()
		for _, g := range got {
			if g == want {
				return
			}
		}
		t.Errorf("no tip %q in %q", want, got)
	}
	d := func(daysAgo int) i18n.Arg { return i18n.A("date", day(daysAgo)) }
	got := tips(contact)
	has(got, pl.T(msgFormsTrackerNone, d(0)))
	has(got, pl.Plural(msgFormsTrackerDayBusiest, 2, d(1), i18n.A("n", "2")))
	has(got, pl.Plural(msgFormsTrackerDay, 1, d(3), i18n.A("n", "1")))
	has(tips(solo), pl.Plural(msgFormsTrackerDayBusiest, 1, d(2), i18n.A("n", "1")))

	// the capped label
	cf := newFakeForms()
	busy := cf.addForm("Busy", contactFields...)
	for i := range submissionTrackerCap + 1 {
		cf.addSub(busy, form.SubmissionStatusRead, now.Add(-time.Duration(i)*time.Second), nil)
	}
	_, tr, err := g.a.submissionOverview(t.Context(), cf, busy)
	if err != nil {
		t.Fatal(err)
	}
	if want := pl.T(msgFormsTrackerLabelCapped, i18n.A("n", fmtNum(submissionTrackerCap))); tr.Label != want {
		t.Errorf("capped label %q, want %q", tr.Label, want)
	}
	if _, tr, _ := g.a.submissionOverview(t.Context(), ff, contact); tr.Label != pl.T(msgFormsTrackerLabel) {
		t.Errorf("label %q", tr.Label)
	}

	// English without a pack
	en, een, _ := newFormRig(t)
	e := een.addForm("Contact", contactFields...)
	een.addSub(e, form.SubmissionStatusRead, ago(1), nil)
	_, etr, _ := en.a.submissionOverview(t.Context(), een, e)
	var etips []string
	for _, b := range etr.Blocks {
		etips = append(etips, b.Tip)
	}
	if etr.Label != "Submissions per day, last 30 days" || !strings.Contains(strings.Join(etips, "|"), day(1)+": 1 submission, busiest") {
		t.Errorf("English tracker: %q %q", etr.Label, etips)
	}
}

func TestSubmissionDrawerFollowsUserLanguage(t *testing.T) {
	t.Parallel()

	P := i18ntest.Pseudo
	g, ff := pseudoFormRig(t)
	contact := ff.addForm("Contact", append([]form.FormField{{ID: "z", Type: form.FieldTypeCheckbox, Label: "Agree", Name: "agree"}}, contactFields...)...)
	s := ff.addSub(contact, form.SubmissionStatusRead, time.Now().Add(-time.Hour), map[string]any{"name": "Ada", "agree": true, "other": false})
	s.Attribution = &form.Attribution{First: &form.Touch{Channel: "search", Source: "google", Landing: "/a"}, Last: &form.Touch{Channel: "direct"}}
	body := g.do("GET", "/admin/forms/design/"+contact.ID.String()+"/submissions?s="+s.ID.String(), "owner-token", nil, nil).Body.String()

	wantAt(t, body, `<dt>`, "First touch", `</dt><dd>search / google / /a</dd>`)
	wantAt(t, body, `<dt>`, "Last touch", `</dt>`)
	wantRaw(t, body, `<p class="hm-ss__answer-label">Agree</p><p class="hm-ss__answer-value">`+P("Yes")+`</p>`)
	wantRaw(t, body, `<p class="hm-ss__answer-label">other</p><p class="hm-ss__answer-value">`+P("No")+`</p>`)

	// the file stays English data
	csv := g.do("GET", "/admin/forms/submissions/export.csv?form="+contact.ID.String(), "owner-token", nil, nil).Body.String()
	if !strings.Contains(csv, "Received (UTC),Status,Submission ID,Agree,Name") || !strings.Contains(csv, ",Yes,Ada,") || !strings.Contains(csv, "other: No") || strings.Contains(csv, P("Yes")) {
		t.Errorf("the CSV export left English:\n%s", csv)
	}

	// English without a pack
	en, een, _ := newFormRig(t)
	e := een.addForm("Contact", contactFields...)
	es := een.addSub(e, form.SubmissionStatusRead, time.Now().Add(-time.Hour), map[string]any{"agree": true})
	es.Attribution = s.Attribution
	eb := en.do("GET", "/admin/forms/design/"+e.ID.String()+"/submissions?s="+es.ID.String(), "owner-token", nil, nil).Body.String()
	for _, want := range []string{`<dt>First touch</dt>`, `<dt>Last touch</dt>`, `<p class="hm-ss__answer-value">Yes</p>`} {
		if !strings.Contains(eb, want) {
			t.Errorf("English drawer lacks %q", want)
		}
	}
}

func TestSubmissionActionsFollowUserLanguage(t *testing.T) {
	t.Parallel()

	P := i18ntest.Pseudo
	pl := pseudoL(t)
	g, ff, mail := newFormRig(t)
	pseudoDefault(t, g)
	contact := ff.addForm("Contact", contactFields...)
	now := time.Now()
	var subs []*form.FormSubmission
	for i := range 3 {
		subs = append(subs, ff.addSub(contact, form.SubmissionStatusNew, now.Add(-time.Duration(i+1)*time.Hour), map[string]any{"name": "Ada"}))
	}
	s := subs[0]
	sp := "/admin/forms/submissions/"
	sid := s.ID.String()
	post := func(path string, v url.Values) string {
		t.Helper()
		rec := g.do("POST", path, "owner-token", v, nil)
		if rec.Code != 303 {
			t.Fatalf("POST %s: %d", path, rec.Code)
		}
		return flashText(t, rec)
	}
	flash := func(what, got, want string) {
		t.Helper()
		if got != want {
			t.Errorf("%s flash %q, want %q", what, got, want)
		}
	}

	// the loader
	missing := g.do("GET", sp+uuid.NewString(), "owner-token", nil, nil)
	if missing.Code != 404 {
		t.Fatalf("unknown submission: %d", missing.Code)
	}
	wantErrorPage(t, missing.Body.String(), "Submission not found", "That submission does not exist.")
	wantAt(t, missing.Body.String(), `href="/admin/forms/submissions"><span>`, "Back to submissions", `</span>`)
	rec := pseudoStoreRig(t, subGetFail{ff}).do("GET", sp+sid, "owner-token", nil, nil)
	if rec.Code != 500 {
		t.Fatalf("load failure: %d", rec.Code)
	}
	wantErrorPage(t, rec.Body.String(), "Something went wrong", "The submission could not be loaded.")
	rec = pseudoStoreRig(t, subListFormsFail{ff}).do("GET", "/admin/forms/submissions?form="+contact.ID.String(), "owner-token", nil, nil)
	if rec.Code != 500 {
		t.Fatalf("list failure: %d", rec.Code)
	}
	wantErrorPage(t, rec.Body.String(), "Something went wrong", "The forms could not be loaded.")

	// the status
	bad := g.do("POST", sp+sid+"/status", "owner-token", url.Values{"status": {"bogus"}}, nil)
	if bad.Code != 400 {
		t.Fatalf("bad status: %d", bad.Code)
	}
	wantErrorPage(t, bad.Body.String(), "Bad request", "That is not a submission status.")
	rec = pseudoStoreRig(t, subUpdateFail{ff}).do("POST", sp+sid+"/status", "owner-token", url.Values{"status": {"read"}}, nil)
	if rec.Code != 500 {
		t.Fatalf("update failure: %d", rec.Code)
	}
	wantErrorPage(t, rec.Body.String(), "Something went wrong", "The submission could not be updated.")
	for st, id := range map[string]string{"new": msgFormsMarkedNew, "read": msgFormsMarkedRead, "archived": msgFormsMarkedArchived, "spam": msgFormsMarkedSpam} {
		flash("status "+st, post(sp+sid+"/status", url.Values{"status": {st}}), pl.T(id))
	}
	if got, want := markedText(pl, "later"), pl.T(msgFormsMarkedAs, i18n.A("status", "later")); got != want || !strings.Contains(got, "later") {
		t.Errorf("fallback flash %q, want %q", got, want)
	}

	// the email
	emailTo := func(to string) string { return post(sp+sid+"/email", url.Values{"to": {to}}) }
	mail.on = false
	flash("email off", emailTo("a@example.com"), pl.T(msgFormsEmailOff))
	mail.on = true
	flash("email empty", emailTo(""), pl.T(msgFormsEmailBadTo))
	many := make([]string, 11)
	for i := range many {
		many[i] = fmt.Sprintf("u%d@example.com", i)
	}
	flash("email 11", emailTo(strings.Join(many, ",")), pl.T(msgFormsEmailBadTo))
	mail.err = errors.New("smtp")
	flash("email fail", emailTo("a@example.com"), pl.T(msgFormsEmailFail))
	mail.err = nil
	got := emailTo("a@example.com, b@example.com")
	flash("email", got, pl.T(msgFormsEmailed, i18n.A("to", "a@example.com, b@example.com")))
	if !strings.Contains(got, "a@example.com, b@example.com") {
		t.Errorf("the recipients are data: %q", got)
	}

	// the delete
	confirm := g.do("GET", sp+sid+"/delete", "owner-token", nil, nil).Body.String()
	wantAt(t, confirm, `<h1>`, "Delete this submission?", `</h1>`)
	wantRaw(t, confirm, `<p>`+esc(pl.T(msgFormsSubDeleteBody, i18n.A("date", fmtDateTime(s.CreatedAt))))+`</p>`)
	wantRaw(t, confirm, `<button type="submit" class="hm-btn hm-btn--danger"><span>`+P("Delete submission")+`</span>`)
	rec = pseudoStoreRig(t, subDeleteFail{ff}).do("POST", sp+sid+"/delete", "owner-token", url.Values{}, nil)
	if rec.Code != 500 {
		t.Fatalf("delete failure: %d", rec.Code)
	}
	wantErrorPage(t, rec.Body.String(), "Something went wrong", "The submission could not be deleted.")

	// the bulk actions
	bulk := "/admin/forms/submissions/bulk?form=" + contact.ID.String()
	ids := []string{subs[1].ID.String(), subs[2].ID.String()}
	flash("bulk none", post(bulk, url.Values{"action": {"read"}}), pl.T(msgFormsBulkNone))
	badBulk := g.do("POST", bulk, "owner-token", url.Values{"action": {"bogus"}, "id": ids}, nil)
	if badBulk.Code != 400 {
		t.Fatalf("bad bulk: %d", badBulk.Code)
	}
	wantErrorPage(t, badBulk.Body.String(), "Bad request", "That is not a bulk action.")
	for act, id := range map[string]string{"read": msgFormsBulkRead, "archive": msgFormsBulkArchive, "spam": msgFormsBulkSpam, "new": msgFormsBulkNew} {
		flash("bulk "+act+" one", post(bulk, url.Values{"action": {act}, "id": ids[:1]}), pl.Plural(id, 1))
		flash("bulk "+act+" other", post(bulk, url.Values{"action": {act}, "id": ids}), pl.Plural(id, 2))
	}
	bc := g.do("POST", bulk, "owner-token", url.Values{"action": {"delete"}, "id": ids}, nil)
	wantRaw(t, bc.Body.String(), `<title>`+P("Delete submissions")+` · `)
	flash("bulk delete other", post(bulk, url.Values{"action": {"delete"}, "id": ids, "confirm": {"1"}}), pl.Plural(msgFormsBulkDelete, 2))
	flash("delete", post(sp+sid+"/delete", url.Values{}), pl.T(msgFormsSubDeleted))
	one := ff.addSub(contact, form.SubmissionStatusNew, now, nil)
	flash("bulk delete one", post(bulk, url.Values{"action": {"delete"}, "id": {one.ID.String()}, "confirm": {"1"}}), pl.Plural(msgFormsBulkDelete, 1))

	// English without a pack
	en, een, _ := newFormRig(t)
	e := een.addForm("Contact", contactFields...)
	es := een.addSub(e, form.SubmissionStatusNew, now, nil)
	erec := en.do("POST", sp+es.ID.String()+"/status", "owner-token", url.Values{"status": {"read"}}, nil)
	if got := flashText(t, erec); got != "Marked as read." {
		t.Errorf("English status flash %q", got)
	}
	erec = en.do("POST", "/admin/forms/submissions/bulk?form="+e.ID.String(), "owner-token", url.Values{"action": {"archive"}, "id": {es.ID.String()}}, nil)
	if got := flashText(t, erec); got != "1 submission archived." {
		t.Errorf("English bulk flash %q", got)
	}
}
