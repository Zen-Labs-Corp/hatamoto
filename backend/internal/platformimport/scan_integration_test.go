//go:build integration

package platformimport

import (
	"bytes"
	"context"
	"io"
	"os"
	"reflect"
	"strings"
	"testing"
)

// scanCounts counts, scoped to what one source and fixture could write, the
// rows a scan must leave alone. Whole-table counts would race other packages.
func (e *testEnv) scanCounts(t *testing.T, source string, oldPaths []string, mediaNames []string) map[string]int {
	t.Helper()
	m := map[string]int{
		"entities":  e.entityCount(t, source),
		"id map":    e.count(t, `SELECT count(*) FROM hatamoto_import_map WHERE source LIKE $1`, source+":%"),
		"runs":      e.count(t, `SELECT count(*) FROM hatamoto_import_runs WHERE source = $1`, source),
		"redirects": e.count(t, `SELECT count(*) FROM hatamoto_redirects WHERE source_path = ANY($1)`, oldPaths),
		"media":     e.count(t, `SELECT count(*) FROM hatamoto_media WHERE original_filename = ANY($1)`, mediaNames),
		"terms":     e.count(t, `SELECT count(*) FROM hatamoto_terms WHERE kind = 'tag' AND slug = ANY($1)`, []string{"field-notes", "tools", "workshop", "finishing"}),
	}
	return m
}

// oldPaths lists every address the export names.
func oldPaths(exp *Export) []string {
	out := []string{}
	for _, p := range exp.Posts {
		out = append(out, p.OldPaths...)
	}
	for _, a := range exp.Authors {
		out = append(out, a.OldPath)
	}
	for _, tg := range exp.Tags {
		out = append(out, tg.OldPath)
	}
	for _, r := range exp.Redirects {
		out = append(out, r.From)
	}
	return out
}

// scanFile runs Detect, Read and Scan on one in-memory file and asserts that
// nothing was written.
func scanFile(t *testing.T, source string, r io.ReaderAt, size int64, name string) *Report {
	t.Helper()
	e := newTestEnv(t, source)
	ctx := context.Background()
	got, err := Detect(r, size, name)
	if err != nil || got != source {
		t.Fatalf("Detect = %q, %v; want %q", got, err, source)
	}
	exp, err := Read(ctx, "", r, size, name)
	if err != nil {
		t.Fatal(err)
	}
	names := []string{"1.png", "2.png", "3.png", "missing.png", "a.png", "b.png", "inline.png", "mara.png", "vise.png"}
	before := e.scanCounts(t, source, oldPaths(exp), names)
	report := Scan(exp)
	if after := e.scanCounts(t, source, oldPaths(exp), names); !reflect.DeepEqual(before, after) {
		t.Errorf("a scan wrote rows: %v -> %v", before, after)
	}
	if before["entities"] != 0 || before["redirects"] != 0 {
		t.Errorf("the scan started on a dirty database: %v", before)
	}
	// Fixture tier names are valid slugs: no access warning. (A summary-only
	// feed item still warns, which is a reader warning.)
	for _, w := range report.Warnings {
		if strings.Contains(w, "tier") || strings.Contains(w, "paid") {
			t.Errorf("access warning: %s", w)
		}
	}
	return report
}

func TestImportScan_SubstackZip(t *testing.T) {
	r, n := buildZip(t, "testdata/zip")
	rep := scanFile(t, SourceSubstack, r, n, "field-ledger.zip")
	if rep.Posts != (PostCounts{Total: 5, Public: 1, Members: 1, Paid: 2, Drafts: 1}) || rep.Authors != 0 || !rep.NeedsAuthor ||
		rep.Tags != 0 || rep.Images != 4 || rep.OldAddresses != 4 {
		t.Errorf("report = %+v", rep)
	}
	if got := notImported(rep); got["stats"] != 1 || got["member list"] != 1 {
		t.Errorf("not imported = %+v", rep.NotImported)
	}
}

func TestImportScan_GhostJSON(t *testing.T) {
	data, err := os.ReadFile("testdata/json/export.json")
	if err != nil {
		t.Fatal(err)
	}
	red, err := os.ReadFile("testdata/json/redirects.json")
	if err != nil {
		t.Fatal(err)
	}
	r, n := memZip(t, zipEntry{name: "content.json", body: string(data)}, zipEntry{name: "redirects.json", body: string(red)})
	rep := scanFile(t, SourceGhost, r, n, "site.zip")
	if rep.Posts != (PostCounts{Total: 5, Public: 1, Members: 1, Paid: 1, Tiers: 1, Drafts: 1}) || rep.Pages != (PostCounts{Total: 1, Public: 1}) ||
		rep.Authors != 2 || rep.NeedsAuthor || rep.Tags != 2 || rep.OldAddresses != 11 {
		t.Errorf("report = %+v", rep)
	}
	if got := notImported(rep); got["redirect pattern"] != 1 {
		t.Errorf("not imported = %+v", rep.NotImported)
	}
}

func TestImportScan_Feed(t *testing.T) {
	for _, c := range []struct {
		file  string
		total int
		draft int
		auth  int
		tags  int
	}{{"rss.xml", 3, 1, 2, 3}, {"atom.xml", 2, 0, 1, 2}} {
		data, err := os.ReadFile("testdata/feed/" + c.file)
		if err != nil {
			t.Fatal(err)
		}
		rep := scanFile(t, SourceFeed, bytes.NewReader(data), int64(len(data)), c.file)
		if rep.Posts.Total != c.total || rep.Posts.Drafts != c.draft || rep.Authors != c.auth || rep.Tags != c.tags || rep.NeedsAuthor {
			t.Errorf("%s: report = %+v", c.file, rep)
		}
	}
}
