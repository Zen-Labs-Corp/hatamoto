package admin

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/analytics"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/form"
)

// landingTraffic answers the landing-page ranking with fixed rows.
type landingTraffic struct {
	fakeTraffic
	rows []analytics.TrafficTop
}

func (l *landingTraffic) TrafficTop(context.Context, analytics.Dim, time.Time, time.Time, int) ([]analytics.TrafficTop, error) {
	return l.rows, nil
}

func TestRelTime(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 7, 12, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		ago  time.Duration
		want string
	}{
		{30 * time.Second, "just now"},
		{5 * time.Minute, "5m ago"},
		{59 * time.Minute, "59m ago"},
		{7 * time.Hour, "7h ago"},
		{23*time.Hour + 59*time.Minute, "23h ago"},
		{24 * time.Hour, "yesterday"},
		{47 * time.Hour, "yesterday"},
		{48 * time.Hour, "2 days ago"},
		{3 * 24 * time.Hour, "3 days ago"},
		{29 * 24 * time.Hour, "29 days ago"},
		{40 * 24 * time.Hour, "28 Sep 2026"},
	} {
		if got := relTime(now, now.Add(-c.ago)); got != c.want {
			t.Errorf("relTime(-%s) = %q, want %q", c.ago, got, c.want)
		}
	}
}

func TestChoiceColumnsTab(t *testing.T) {
	t.Parallel()
	sel := func(n string) form.FormField { return form.FormField{Name: n, Type: form.FieldTypeSelect} }
	txt := form.FormField{Name: "t", Type: form.FieldTypeText}
	for name, c := range map[string]struct {
		fields []form.FormField
		want   []string
	}{
		"none":     {[]form.FormField{txt}, nil},
		"one":      {[]form.FormField{txt, sel("a")}, []string{"a"}},
		"radio":    {[]form.FormField{{Name: "r", Type: form.FieldTypeRadio}, sel("b")}, []string{"r", "b"}},
		"capped":   {[]form.FormField{sel("a"), sel("b"), sel("c")}, []string{"a", "b"}},
		"no field": {nil, nil},
	} {
		got := choiceColumns(&form.Form{Fields: c.fields})
		if len(got) != len(c.want) {
			t.Fatalf("%s: got %d columns, want %d", name, len(got), len(c.want))
		}
		for i, ff := range got {
			if ff.Name != c.want[i] {
				t.Errorf("%s: column %d = %s, want %s", name, i, ff.Name, c.want[i])
			}
		}
	}
}

func TestFormConversionTab(t *testing.T) {
	t.Parallel()
	f := &form.Form{ID: uuid.New(), Slug: "contact", Status: form.StatusActive}
	sub := func(page string) *form.FormSubmission {
		return &form.FormSubmission{Metadata: form.SubmissionMetadata{PageURL: page}}
	}
	subs := []*form.FormSubmission{sub("https://qa.test/contact?x=1"), sub("https://qa.test/contact"), sub("")}
	from, to := time.Now().AddDate(0, 0, -30), time.Now()
	for name, c := range map[string]struct {
		traffic         Traffic
		value, note     string
		wantUnavailable bool
	}{
		"ratio":       {&landingTraffic{rows: []analytics.TrafficTop{{K1: "/contact", Counts: analytics.Counts{Visits: 10}}, {K1: "/other", Counts: analytics.Counts{Visits: 500}}}}, "20.0%", "10 page visits", false},
		"nil traffic": {nil, "", "", true},
		"zero visits": {&landingTraffic{rows: []analytics.TrafficTop{{K1: "/other", Counts: analytics.Counts{Visits: 9}}}}, "", "", true},
	} {
		a := &Admin{}
		a.deps.Growth.Traffic = c.traffic
		a.deps.Growth.FormUsage = pageUsage("contact", "contact")
		a.deps.Content.PublicPath = func(_ context.Context, e *entity.Entity) string { return "/" + e.Slug }
		st := a.formConversion(context.Background(), f, subs, from, to)
		if c.wantUnavailable {
			if st.Value != "Not available" || st.Note != "" {
				t.Errorf("%s: %+v, want not available", name, st)
			}
			continue
		}
		if st.Value != c.value || st.Note != c.note {
			t.Errorf("%s: value %q note %q, want %q %q", name, st.Value, st.Note, c.value, c.note)
		}
	}
}

// pageUsage places the form on one published page.
func pageUsage(formSlug, pageSlug string) func(context.Context) (map[string][]entity.FormPlacement, error) {
	return func(context.Context) (map[string][]entity.FormPlacement, error) {
		return map[string][]entity.FormPlacement{formSlug: {
			{EntityID: uuid.New(), Kind: entity.PlacementPage, Name: "Page", Slug: pageSlug, SchemaSlug: "page", Status: string(entity.StatusPublished)},
			{Kind: entity.PlacementArea, Name: "Footer", Area: "Footer"},
		}}, nil
	}
}

func TestFormPagesTab(t *testing.T) {
	t.Parallel()
	a := &Admin{}
	a.deps.Growth.FormUsage = pageUsage("contact", "b")
	a.deps.Content.PublicPath = func(_ context.Context, e *entity.Entity) string { return "/" + e.Slug }
	f := &form.Form{Slug: "contact", Status: form.StatusActive}

	// The placements' published pages and the hosted page; an area has no path.
	got := a.formPages(context.Background(), f)
	if want := []string{"/b", "/f/contact"}; strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("pages = %v, want %v", got, want)
	}
	// A paused form has no hosted page.
	f.Status = form.StatusInactive
	if got := a.formPages(context.Background(), f); len(got) != 1 || got[0] != "/b" {
		t.Fatalf("paused pages = %v, want [/b]", got)
	}
}

func TestSubmissionDrawerTabEmptyMetadata(t *testing.T) {
	t.Parallel()
	a := &Admin{}
	f := &form.Form{Fields: []form.FormField{
		{Name: "email", Label: "Email", Type: form.FieldTypeEmail},
		{Name: "h", Label: "Heading", Type: form.FieldTypeHeading},
	}}
	now := time.Date(2026, 11, 7, 12, 0, 0, 0, time.UTC)
	// No Data at all (store off) and no metadata: no panic, only the fixed rows.
	d := a.buildSubmissionDrawer(context.Background(), f, &form.FormSubmission{ID: uuid.New(), CreatedAt: now.Add(-time.Hour), Status: form.SubmissionStatusNew}, now, "tok")
	if d.Title != "Anonymous" || d.ReplyURL != "" || len(d.Answers) != 0 {
		t.Errorf("empty drawer: %+v", d)
	}
	labels := map[string]string{}
	for _, x := range d.Details {
		labels[x.Label] = x.Value
	}
	if len(d.Details) != 3 || labels["Received"] != "1h ago" || labels["Location"] != "Not recorded" || labels["Notifications go to"] != "the site address" {
		t.Errorf("details: %+v", d.Details)
	}
	// An answer for a deleted field still shows, after the form's own.
	s := &form.FormSubmission{ID: uuid.New(), CreatedAt: now, Data: map[string]any{"email": "ada@qa.test", "gone": "x"},
		Metadata: form.SubmissionMetadata{PageURL: "https://qa.test/c", UserAgent: "iPhone Mobile"}}
	d = a.buildSubmissionDrawer(context.Background(), f, s, now, "tok")
	if d.ReplyURL != "mailto:ada@qa.test" || len(d.Answers) != 2 || d.Answers[1].Label != "gone" {
		t.Errorf("drawer: %+v", d)
	}
}

func TestSubmissionDrawerShowsConsentWording(t *testing.T) {
	t.Parallel()
	a := &Admin{}
	f := &form.Form{Fields: []form.FormField{{Name: "agree", Label: "Terms", Type: form.FieldTypeConsent}}}
	s := &form.FormSubmission{ID: uuid.New(), CreatedAt: time.Now(), Data: map[string]any{"agree": "Yes"},
		Metadata: form.SubmissionMetadata{Consent: []form.ConsentRecord{
			{Field: "agree", Label: "I accept the terms", Link: "/terms", Version: "0123456789ab"},
			{Field: "news", Label: "News", Version: "ba9876543210"}}}}
	d := a.buildSubmissionDrawer(context.Background(), f, s, time.Now(), "tok")
	var got []string
	for _, x := range d.Details {
		if x.Label == "Consent" {
			got = append(got, x.Value)
		}
	}
	if len(got) != 2 || got[0] != "I accept the terms (/terms), version 0123456789ab" || got[1] != "News, version ba9876543210" {
		t.Errorf("consent rows = %q", got)
	}
}

// ISC-6: the row is From (name over company), Email, the choice fields' answers, Page and Received
// with the exact time as its title; a checkbox group counts as a choice, a lone checkbox does not.
func TestSubmissionsTabColumnsAndRow(t *testing.T) {
	t.Parallel()
	opts := []form.FieldOption{{Label: "A", Value: "a"}}
	f := &form.Form{Fields: []form.FormField{
		{Name: "name", Label: "Name", Type: form.FieldTypeText},
		{Name: "company", Label: "Company", Type: form.FieldTypeText},
		{Name: "email", Label: "Email", Type: form.FieldTypeEmail},
		{Name: "topic", Label: "Topic", Type: form.FieldTypeSelect},
		{Name: "agree", Label: "I agree", Type: form.FieldTypeCheckbox},
		{Name: "size", Label: "Team size", Type: form.FieldTypeRadio},
		{Name: "extras", Label: "Extras", Type: form.FieldTypeCheckbox, Options: opts},
	}}
	var labels []string
	for _, c := range submissionsTabColumns(adminEnglish(), f) {
		labels = append(labels, c.Label)
	}
	if got, want := strings.Join(labels, "|"), "From|Email|Topic|Team size|Page|Received"; got != want {
		t.Fatalf("columns = %s, want %s", got, want)
	}
	now := time.Date(2026, 11, 7, 12, 0, 0, 0, time.UTC)
	s := &form.FormSubmission{ID: uuid.New(), CreatedAt: now.Add(-3 * time.Hour), Status: form.SubmissionStatusRead,
		Data:     map[string]any{"name": "Ada", "company": "Acme", "email": "ada@qa.test", "topic": "Sales", "size": "10"},
		Metadata: form.SubmissionMetadata{PageURL: "https://qa.test/pricing"}}
	cells := submissionsTabRow(adminEnglish(), f, s, now, time.UTC, "/open").Cells
	if len(cells) != 6 {
		t.Fatalf("%d cells, want 6", len(cells))
	}
	if cells[0].Text != "Ada" || cells[0].Sub != "Acme" || cells[1].Text != "ada@qa.test" || cells[2].Text != "Sales" || cells[3].Text != "10" || cells[4].Text != "/pricing" {
		t.Errorf("cells: %+v", cells)
	}
	if cells[5].Text != "3h ago" || cells[5].Title != "7 Nov 2026 09:00" {
		t.Errorf("received cell = %q title %q", cells[5].Text, cells[5].Title)
	}
}

// The row link opens the drawer through htmx; its target id is the one the tab handler answers
// with the bare drawer, so the template's body id must stay equal to it.
func TestSubmissionsRowOpensDrawerThroughHTMX(t *testing.T) {
	t.Parallel()

	s := &form.FormSubmission{ID: uuid.New(), Status: form.SubmissionStatusRead, Data: map[string]any{"name": "Ada"}}
	f := &form.Form{}
	attrs := submissionsTabRow(adminEnglish(), f, s, time.Now(), time.UTC, "/open?s=1").Cells[0].LinkAttrs
	want := map[string]string{"hx-get": "/open?s=1", "hx-target": "#hm-ss-drawer", "hx-swap": "innerHTML", "hx-sync": "#hm-ss-drawer:replace", "hx-push-url": "true"}
	for k, v := range want {
		if attrs[k] != v {
			t.Errorf("%s = %q, want %q", k, attrs[k], v)
		}
	}
	if _, ok := attrs["data-hm-ss-open"]; !ok {
		t.Error("data-hm-ss-open missing")
	}
	tpl, err := os.ReadFile("../../web/admin/pages/forms/submissionstab.html")
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range []string{`id="hm-ss-drawer" data-hm-ss-drawer-body`, `"ID" "hm-ss-drawer-dialog"`} {
		if !strings.Contains(string(tpl), w) {
			t.Errorf("submissionstab.html must contain %s", w)
		}
	}
}

func TestFileLinkNote(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		in   FileLinkCounts
		want string
	}{
		{FileLinkCounts{}, ""},
		{FileLinkCounts{Links: 1}, "Linked by a plugin 1 time, downloaded 0 times by link"},
		{FileLinkCounts{Links: 2, Downloads: 1}, "Linked by a plugin 2 times, downloaded 1 time by link"},
		{FileLinkCounts{Links: 1, Downloads: 1}, "Linked by a plugin 1 time, downloaded 1 time by link"},
	} {
		if got := fileLinkNote(adminEnglish(), c.in); got != c.want {
			t.Errorf("fileLinkNote(%+v) = %q, want %q", c.in, got, c.want)
		}
	}
}

func linkNoteSubmission() (*form.Form, *form.FormSubmission) {
	file := func(id string) map[string]any {
		return map[string]any{"id": strings.Repeat(id, 16), "name": "a.pdf", "size": 3, "type": "application/pdf"}
	}
	f := &form.Form{Fields: []form.FormField{{Name: "attachment", Label: "Attachment", Type: form.FieldTypeFile}}}
	s := &form.FormSubmission{ID: uuid.New(), Data: map[string]any{"attachment": file("ab"), "old_upload": file("cd")}}
	return f, s
}

func TestSubmissionDrawerFileLinkNote(t *testing.T) {
	t.Parallel()
	f, s := linkNoteSubmission()
	now := time.Now()
	a := &Admin{}
	a.deps.Growth.FormFileLinkCounts = func(_ context.Context, id uuid.UUID) (map[string]FileLinkCounts, error) {
		if id != s.ID {
			t.Errorf("counts asked for %v, want %v", id, s.ID)
		}
		return map[string]FileLinkCounts{"attachment": {2, 1}, "old_upload": {1, 0}}, nil
	}
	d := a.buildSubmissionDrawer(context.Background(), f, s, now, "tok")
	if len(d.Answers) != 2 ||
		d.Answers[0].LinkNote != "Linked by a plugin 2 times, downloaded 1 time by link" ||
		d.Answers[1].Label != "old_upload" || d.Answers[1].LinkNote != "Linked by a plugin 1 time, downloaded 0 times by link" {
		t.Errorf("answers: %+v", d.Answers)
	}

	// Without a reader, or on a read error, there is no note.
	for name, b := range map[string]*Admin{"nil reader": {}, "error": {}} {
		if name == "error" {
			b.deps.Growth.FormFileLinkCounts = func(context.Context, uuid.UUID) (map[string]FileLinkCounts, error) {
				return nil, errors.New("down")
			}
		}
		for _, ans := range b.buildSubmissionDrawer(context.Background(), f, s, now, "tok").Answers {
			if ans.LinkNote != "" {
				t.Errorf("%s: note %q", name, ans.LinkNote)
			}
		}
	}
}

func TestSubmissionDrawerRendersFileLinkNote(t *testing.T) {
	t.Parallel()
	g := newRig(t)
	f, s := linkNoteSubmission()
	g.a.deps.Growth.FormFileLinkCounts = func(context.Context, uuid.UUID) (map[string]FileLinkCounts, error) {
		return map[string]FileLinkCounts{"attachment": {2, 1}}, nil
	}
	d := g.a.buildSubmissionDrawer(context.Background(), f, s, time.Now(), "tok")
	h, err := g.a.RenderPartial("hm/formssubdrawer", d)
	out := string(h)
	if err != nil {
		t.Fatal(err)
	}
	if want := `<p class="hm-muted">Linked by a plugin 2 times, downloaded 1 time by link</p>`; !strings.Contains(out, want) {
		t.Errorf("drawer lacks %q", want)
	}
	if strings.Count(out, "by link") != 1 {
		t.Errorf("only the counted file shows a note:\n%s", out)
	}
}
