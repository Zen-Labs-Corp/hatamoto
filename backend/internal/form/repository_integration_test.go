//go:build integration

package form_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/database"
	"hatamoto.dev/core/internal/form"
)

func seedSubmission(t *testing.T, db *database.DB, formID uuid.UUID, age time.Duration, status, ip string) {
	t.Helper()
	ctx := database.WithSuperadmin(context.Background())
	conn, err := db.GetConn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	_, err = conn.Exec(ctx, `INSERT INTO hatamoto_form_submissions (form_id, data, metadata, status, created_at)
		VALUES ($1, '{}', jsonb_build_object('ip_address', $2::text), $3, now() - make_interval(secs => $4))`,
		formID, ip, status, age.Seconds())
	if err != nil {
		t.Fatal(err)
	}
}

func TestPurgeExpiredSubmissions(t *testing.T) {
	ctx := database.WithSuperadmin(context.Background())
	db := testDB(t)
	repo := form.NewPostgresRepository(db)
	day := 24 * time.Hour

	mk := func(name string, days int) *form.Form {
		f, err := repo.CreateForm(ctx, &form.CreateFormInput{Name: name, Slug: name, Fields: []form.FormField{}, Settings: form.FormSettings{RetentionDays: days}})
		if err != nil {
			t.Fatal(err)
		}
		return f
	}
	kept, purged := mk("never", 0), mk("thirty", 30)
	for _, f := range []*form.Form{kept, purged} {
		seedSubmission(t, db, f.ID, 40*day, "new", "")
		seedSubmission(t, db, f.ID, 40*day, "spam", "")
		seedSubmission(t, db, f.ID, 10*day, "new", "")
	}
	half := mk("half-year", 180)
	seedSubmission(t, db, half.ID, 190*day, "new", "")
	seedSubmission(t, db, half.ID, 170*day, "new", "")

	n, files, rows, err := repo.PurgeExpiredSubmissions(ctx)
	if err != nil {
		t.Fatal(err)
	}
	perForm := map[string]int{}
	for _, r := range rows {
		if r.ID == uuid.Nil || r.FormID == uuid.Nil {
			t.Errorf("purged row without ids: %+v", r)
		}
		perForm[r.FormSlug]++
	}
	if len(rows) != 3 || perForm["thirty"] != 2 || perForm["half-year"] != 1 {
		t.Errorf("purged rows by form slug = %v, want thirty:2 half-year:1", perForm)
	}
	if n != 3 {
		t.Errorf("purged %d rows, want 3 (old new + old spam + old half-year)", n)
	}
	if len(files) != 0 {
		t.Errorf("rows without file answers returned files: %v", files)
	}
	if c, _ := repo.GetSubmissionCount(ctx, purged.ID); c != 1 {
		t.Errorf("30-day form has %d submissions, want 1", c)
	}
	if c, _ := repo.GetSubmissionCount(ctx, half.ID); c != 1 {
		t.Errorf("180-day form has %d submissions, want 1", c)
	}
	if c, _ := repo.GetSubmissionCount(ctx, kept.ID); c != 3 {
		t.Errorf("form without retention has %d submissions, want 3", c)
	}
}

// A purge returns the uploads of every deleted row (spam included), reading
// them from the stored answers under any key, and leaves newer rows' files alone.
func TestPurgeExpiredSubmissionsReturnsFiles(t *testing.T) {
	ctx := database.WithSuperadmin(context.Background())
	db := testDB(t)
	repo := form.NewPostgresRepository(db)
	day := 24 * time.Hour

	f, err := repo.CreateForm(ctx, &form.CreateFormInput{Name: "Apply", Slug: "apply",
		Fields: []form.FormField{
			{ID: "a", Name: "cv", Label: "CV", Type: form.FieldTypeFile},
			{ID: "b", Name: "note", Label: "Note", Type: form.FieldTypeText},
		},
		Settings: form.FormSettings{RetentionDays: 180}})
	if err != nil {
		t.Fatal(err)
	}
	id := func(c string) string { return strings.Repeat(c, 32) }
	var seedAs func(key string, age time.Duration, status, cv, note string)
	seed := func(age time.Duration, status, cv, note string) { seedAs("cv", age, status, cv, note) }
	seedAs = func(key string, age time.Duration, status, cv, note string) {
		conn, err := db.GetConn(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Release()
		_, err = conn.Exec(ctx, `INSERT INTO hatamoto_form_submissions (form_id, data, metadata, status, created_at)
			VALUES ($1, jsonb_build_object($6::text, jsonb_build_object('id', $2::text, 'name', 'a.pdf', 'size', 1, 'type', 'application/pdf'), 'note', $3::text), '{}', $4, now() - make_interval(secs => $5))`,
			f.ID, cv, note, status, age.Seconds(), key)
		if err != nil {
			t.Fatal(err)
		}
	}
	seed(190*day, "new", id("a"), "x")
	seed(190*day, "spam", id("b"), "y")
	seed(170*day, "new", id("c"), "z")
	// A file stored under a key that is no longer a file field is still returned.
	seedAs("old_cv", 190*day, "new", id("e"), "w")
	// A non-file field holding a ref-shaped string is never treated as a file.
	seed(190*day, "new", "not-an-id", id("d"))

	n, files, _, err := repo.PurgeExpiredSubmissions(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if n != 4 {
		t.Fatalf("purged %d rows, want 4", n)
	}
	got := map[string]bool{}
	for _, pf := range files {
		if pf.FormID != f.ID {
			t.Errorf("file %s has form %s, want %s", pf.FileID, pf.FormID, f.ID)
		}
		got[pf.FileID] = true
	}
	if len(got) != 3 || !got[id("a")] || !got[id("b")] || !got[id("e")] {
		t.Fatalf("returned files = %v, want the old new and spam rows' files only", got)
	}
}

func TestCountRecentSubmissionsByIP(t *testing.T) {
	ctx := database.WithSuperadmin(context.Background())
	db := testDB(t)
	repo := form.NewPostgresRepository(db)
	f, err := repo.CreateForm(ctx, &form.CreateFormInput{Name: "Contact", Fields: []form.FormField{}})
	if err != nil {
		t.Fatal(err)
	}
	seedSubmission(t, db, f.ID, 10*time.Minute, "new", "203.0.113.5")
	seedSubmission(t, db, f.ID, 20*time.Minute, "spam", "203.0.113.5")
	seedSubmission(t, db, f.ID, 2*time.Hour, "new", "203.0.113.5")
	seedSubmission(t, db, f.ID, 5*time.Minute, "new", "203.0.113.9")
	seedSubmission(t, db, f.ID, 5*time.Minute, "new", "")

	since := time.Now().Add(-time.Hour)
	for ip, want := range map[string]int{"203.0.113.5": 2, "203.0.113.9": 1, "198.51.100.1": 0, "": 0} {
		got, err := repo.CountRecentSubmissionsByIP(ctx, f.ID, ip, since)
		if err != nil || got != want {
			t.Errorf("count(%q) = %d, %v; want %d", ip, got, err, want)
		}
	}
}

func TestListSubmissionsSearch(t *testing.T) {
	ctx := database.WithSuperadmin(context.Background())
	db := testDB(t)
	repo := form.NewPostgresRepository(db)

	mk := func(slug string) *form.Form {
		f, err := repo.CreateForm(ctx, &form.CreateFormInput{Name: slug, Slug: slug, Fields: []form.FormField{}})
		if err != nil {
			t.Fatal(err)
		}
		return f
	}
	seed := func(f *form.Form, status, data string) {
		t.Helper()
		conn, err := db.GetConn(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Release()
		if _, err := conn.Exec(ctx, `INSERT INTO hatamoto_form_submissions (form_id, data, metadata, status)
			VALUES ($1, $2::jsonb, '{}', $3)`, f.ID, data, status); err != nil {
			t.Fatal(err)
		}
	}
	a, other := mk("search-a"), mk("search-b")
	seed(a, "new", `{"name":"Ada Lovelace","msg":"50%_off today"}`)
	seed(a, "read", `{"name":"Grace Hopper","msg":"500 off"}`)
	seed(a, "spam", `{"name":"Alan Turing","msg":"back\\slash"}`)
	seed(other, "new", `{"name":"Ada Other","msg":"50%_off"}`)

	list := func(p form.ListSubmissionsParams) ([]*form.FormSubmission, int) {
		t.Helper()
		rows, total, err := repo.ListSubmissions(ctx, a.ID, &p)
		if err != nil {
			t.Fatal(err)
		}
		return rows, total
	}
	for _, tc := range []struct {
		name string
		p    form.ListSubmissionsParams
		want int
	}{
		{"no search", form.ListSubmissionsParams{}, 3},
		{"blank search", form.ListSubmissionsParams{Search: "   "}, 3},
		{"case-insensitive", form.ListSubmissionsParams{Search: "LOVELACE"}, 1},
		{"percent and underscore are literal", form.ListSubmissionsParams{Search: "50%_off"}, 1},
		{"lone percent is literal", form.ListSubmissionsParams{Search: "%"}, 1},
		{"lone underscore is literal", form.ListSubmissionsParams{Search: "_"}, 1},
		{"backslash is literal", form.ListSubmissionsParams{Search: `\`}, 1},
		{"search and status", form.ListSubmissionsParams{Search: "a", Status: "read"}, 1},
		{"search excludes other status", form.ListSubmissionsParams{Search: "Lovelace", Status: "spam"}, 0},
		{"other form never matches", form.ListSubmissionsParams{Search: "Other"}, 0},
		{"quote is data, not SQL", form.ListSubmissionsParams{Search: `'); DROP TABLE x;--`}, 0},
	} {
		rows, total := list(tc.p)
		if len(rows) != tc.want || total != tc.want {
			t.Errorf("%s: got %d rows, total %d; want %d", tc.name, len(rows), total, tc.want)
		}
	}
}

func TestSubmissionIDs(t *testing.T) {
	ctx := database.WithSuperadmin(context.Background())
	db := testDB(t)
	repo := form.NewPostgresRepository(db)
	f, err := repo.CreateForm(ctx, &form.CreateFormInput{Name: "ids", Slug: "ids", Fields: []form.FormField{}})
	if err != nil {
		t.Fatal(err)
	}
	seedSubmission(t, db, f.ID, time.Hour, "new", "")
	seedSubmission(t, db, f.ID, time.Hour, "spam", "")
	ids, err := repo.SubmissionIDs(ctx, f.ID)
	if err != nil || len(ids) != 2 {
		t.Fatalf("SubmissionIDs = %v, %v; want 2 ids", ids, err)
	}
}
