package platformimport

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func readFixtureZip(t *testing.T) *Export {
	t.Helper()
	r, n := buildZip(t, "testdata/zip")
	a, err := OpenArchive(r, n, DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	exp, err := readZip(a, "uploads/Field-Ledger.zip")
	if err != nil {
		t.Fatal(err)
	}
	return exp
}

func TestZipReader(t *testing.T) {
	exp := readFixtureZip(t)
	if exp.Source != SourceSubstack || exp.Ref != "field-ledger" || !exp.NeedsAuthor || len(exp.Posts) != 5 {
		t.Fatalf("export = %+v", exp)
	}
	want := []struct {
		id, slug, status, level string
		old                     []string
	}{
		{"1001", "first-roast", StatusPublished, "public", []string{"/p/first-roast"}},
		{"1002", "members-notes", StatusPublished, "members", []string{"/p/members-notes"}},
		{"1003", "paid-deep-dive", StatusPublished, "paid", []string{"/p/paid-deep-dive"}},
		{"1004", "founders-letter", StatusPublished, "paid", []string{"/p/founders-letter"}},
		{"1005", "draft-idea", StatusDraft, "public", nil},
	}
	for i, w := range want {
		p := exp.Posts[i]
		if p.ID != w.id || p.Slug != w.slug || p.Status != w.status || p.Access.Level != w.level || strings.Join(p.OldPaths, ",") != strings.Join(w.old, ",") {
			t.Errorf("post %d = %+v", i, p)
		}
		if p.Kind != KindPost || p.HTML == "" || p.Excerpt == "" {
			t.Errorf("post %d body/excerpt/kind: %+v", i, p)
		}
	}
	if got := exp.Posts[0].PublishedAt; !got.Equal(time.Date(2025, 3, 4, 9, 30, 0, 0, time.UTC)) {
		t.Errorf("published at = %v", got)
	}
	if !exp.Posts[4].PublishedAt.IsZero() {
		t.Errorf("draft has a date")
	}
	if len(exp.Warnings) != 0 {
		t.Errorf("warnings = %v", exp.Warnings)
	}
	skipped := map[string]int{}
	for _, s := range exp.NotImported {
		skipped[s.What] = s.Count
	}
	if skipped["stats"] != 1 || skipped["member list"] != 1 {
		t.Errorf("not imported = %+v", exp.NotImported)
	}
}

func TestZipReaderNeverParsesMemberList(t *testing.T) {
	r, n := memZip(t,
		zipEntry{name: "posts.csv", body: "post_id,post_date,is_published,audience,title\n9.one,2025-01-01T00:00:00Z,true,everyone,One\n"},
		zipEntry{name: "posts/9.one.html", body: "<p>x</p>"},
		// invalid CSV quoting after the header: a reader that parsed the rows would fail
		zipEntry{name: "email_list.x.csv", body: "email,active_subscription,plan\n\"broken,row\nreader@example.test\"\"\n"})
	a, err := OpenArchive(r, n, DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	exp, err := readZip(a, "x.zip")
	if err != nil {
		t.Fatal(err)
	}
	if len(exp.NotImported) != 1 || exp.NotImported[0].What != "member list" {
		t.Fatalf("not imported = %+v", exp.NotImported)
	}
	if strings.Contains(strings.ToLower(strings.Join(exp.Warnings, " ")), "reader@") || strings.Contains(fmtExport(exp), "reader@") {
		t.Fatal("an address leaked into the export")
	}
}

func TestZipReaderMissingPostsCSV(t *testing.T) {
	r, n := memZip(t, zipEntry{name: "other.csv", body: "a\n"})
	a, err := OpenArchive(r, n, DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := readZip(a, "x.zip"); !errors.Is(err, ErrUnknownFormat) {
		t.Fatalf("err = %v", err)
	}
}

func TestZipReaderMissingBodyIsDraft(t *testing.T) {
	r, n := memZip(t, zipEntry{name: "posts.csv", body: "post_id,post_date,is_published,audience,title\n9.one,2025-01-01T00:00:00Z,true,vip,One\n"})
	a, _ := OpenArchive(r, n, DefaultLimits())
	exp, err := readZip(a, "x.zip")
	if err != nil {
		t.Fatal(err)
	}
	p := exp.Posts[0]
	if p.Status != StatusDraft || len(p.OldPaths) != 0 || p.Access.Level != "public" || len(exp.Warnings) != 2 {
		t.Fatalf("post = %+v, warnings = %v", p, exp.Warnings)
	}
}
