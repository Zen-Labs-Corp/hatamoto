//go:build integration

package platformimport

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/taxonomy"
	"hatamoto.dev/core/internal/wpimport"
)

func jsonUnmarshal(raw []byte, v any) error { return jsonx.Unmarshal(raw, v, jsonx.StoredLoose) }

func wantAccess(t *testing.T, r entityRow, want map[string]any) {
	t.Helper()
	got, has := r.Attrs["access"]
	if want == nil {
		if has {
			t.Errorf("%s: access = %v, want none", r.Slug, got)
		}
		return
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s: access = %v, want %v", r.Slug, got, want)
	}
}

func noErrors(t *testing.T, res *Result) {
	t.Helper()
	if len(res.Errors) != 0 {
		t.Fatalf("errors: %+v", res.Errors)
	}
}

func TestImportRun_Substack(t *testing.T) {
	e := newTestEnv(t, SourceSubstack)
	exp := readFixtureZip(t)
	picked := e.pickedPerson(t, SourceSubstack)
	o := Options{AuthorID: &picked, Drafts: true, SkipMedia: true}

	res := e.run(t, exp, o)
	noErrors(t, res)
	if res.Created != 5 || res.Updated != 0 || res.Failed != 0 {
		t.Fatalf("first run = %+v", res)
	}
	first := e.row(t, "substack:post:1001")
	if first.Slug != "first-roast" || first.Status != "published" || first.Schema != "post" {
		t.Errorf("first = %+v", first)
	}
	if first.Published == nil || !first.Published.Equal(time.Date(2025, 3, 4, 9, 30, 0, 0, time.UTC)) {
		t.Errorf("published_at = %v", first.Published)
	}
	if first.Attrs["excerpt"] != "A small batch and a notebook" {
		t.Errorf("excerpt = %v", first.Attrs["excerpt"])
	}
	if first.Byline == nil || *first.Byline != picked {
		t.Errorf("byline = %v, want %s", first.Byline, picked)
	}
	wantAccess(t, first, nil)
	wantAccess(t, e.row(t, "substack:post:1002"), map[string]any{"level": "members"})
	wantAccess(t, e.row(t, "substack:post:1003"), map[string]any{"level": "paid"})
	wantAccess(t, e.row(t, "substack:post:1004"), map[string]any{"level": "paid"})
	if d := e.row(t, "substack:post:1005"); d.Status != "draft" || d.Published != nil {
		t.Errorf("draft = %+v", d)
	}

	// Without the drafts option the draft is left out.
	// A second run updates in place.
	posts := e.entityCount(t, SourceSubstack)
	res = e.run(t, exp, o)
	noErrors(t, res)
	if res.Created != 0 || res.Updated != 5 {
		t.Fatalf("second run = %+v", res)
	}
	if n := e.entityCount(t, SourceSubstack); n != posts {
		t.Errorf("entities %d -> %d", posts, n)
	}
}

func TestImportRun_SubstackSkipsDrafts(t *testing.T) {
	e := newTestEnv(t, SourceSubstack)
	picked := e.pickedPerson(t, SourceSubstack)
	res := e.run(t, readFixtureZip(t), Options{AuthorID: &picked, SkipMedia: true})
	noErrors(t, res)
	if res.Created != 4 || res.Skipped != 1 {
		t.Errorf("result = %+v", res)
	}
}

func TestImportRun_Ghost(t *testing.T) {
	e := newTestEnv(t, SourceGhost)
	exp := readFixtureJSON(t)
	o := Options{Drafts: true, SkipMedia: true}

	res := e.run(t, exp, o)
	noErrors(t, res)
	if res.Created != 6 || res.Authors != 2 || res.Terms != 2 {
		t.Fatalf("first run = %+v", res)
	}
	p1 := e.row(t, "ghost:post:p1")
	if p1.Slug != "why-we-measure-twice" || p1.Attrs["excerpt"] != "Measuring twice saves a cut." {
		t.Errorf("p1 = %+v", p1)
	}
	var mara string
	_ = e.pool.QueryRow(t.Context(), `SELECT name FROM hatamoto_entities WHERE id = $1`, p1.Byline).Scan(&mara)
	if p1.Byline == nil || mara != "Mara Okafor" {
		t.Errorf("byline of the two-author post = %q, want the first author", mara)
	}
	if tags, _ := p1.Attrs["tags"].([]any); len(tags) != 2 || tags[0] != "Field notes" || tags[1] != "Tools" {
		t.Errorf("tags attribute = %v", p1.Attrs["tags"])
	}
	if n := e.count(t, `SELECT count(*) FROM hatamoto_entity_terms et JOIN hatamoto_entities e ON e.id = et.entity_id WHERE e.metadata->>'import_key' = 'ghost:post:p1'`); n != 2 {
		t.Errorf("terms linked to p1 = %d, want 2", n)
	}
	var bio string
	_ = e.pool.QueryRow(t.Context(), `SELECT attributes->>'bio' FROM hatamoto_entities WHERE metadata->>'import_key' = 'ghost:author:u1'`).Scan(&bio)
	if bio != "<p>Writes about measuring things.</p>" {
		t.Errorf("bio = %q", bio)
	}
	wantAccess(t, e.row(t, "ghost:post:p2"), map[string]any{"level": "members"})
	wantAccess(t, e.row(t, "ghost:post:p3"), map[string]any{"level": "paid"})
	wantAccess(t, e.row(t, "ghost:post:p4"), map[string]any{"level": "tiers", "tiers": []any{"inner-circle"}})
	wantAccess(t, p1, nil)
	if d := e.row(t, "ghost:post:p5"); d.Status != "draft" {
		t.Errorf("draft = %+v", d)
	}
	page := e.row(t, "ghost:page:p6")
	if page.Schema != "page" || page.Slug != "about" || page.Attrs["description"] != "Who writes here." {
		t.Errorf("page = %+v", page)
	}

	before := map[string]int{
		"entities": e.entityCount(t, SourceGhost),
		"terms":    e.count(t, `SELECT count(*) FROM hatamoto_import_map WHERE source LIKE 'ghost:%' AND kind = 'term'`),
		"people":   e.count(t, `SELECT count(*) FROM hatamoto_entities WHERE metadata->>'import_key' LIKE 'ghost:author:%'`),
	}
	res = e.run(t, exp, o)
	noErrors(t, res)
	if res.Created != 0 || res.Updated != 6 {
		t.Fatalf("second run = %+v", res)
	}
	after := map[string]int{
		"entities": e.entityCount(t, SourceGhost),
		"terms":    e.count(t, `SELECT count(*) FROM hatamoto_import_map WHERE source LIKE 'ghost:%' AND kind = 'term'`),
		"people":   e.count(t, `SELECT count(*) FROM hatamoto_entities WHERE metadata->>'import_key' LIKE 'ghost:author:%'`),
	}
	if !reflect.DeepEqual(before, after) {
		t.Errorf("counts changed: %v -> %v", before, after)
	}
}

func TestImportRun_Feed(t *testing.T) {
	e := newTestEnv(t, SourceFeed)
	for _, file := range []string{"rss.xml", "atom.xml"} {
		exp := readFixtureFeed(t, file)
		o := Options{Drafts: true, SkipMedia: true}
		res := e.run(t, exp, o)
		noErrors(t, res)
		if res.Created+res.Updated != len(exp.Posts) || res.Failed != 0 {
			t.Fatalf("%s first run = %+v", file, res)
		}
		n := e.entityCount(t, SourceFeed)
		res = e.run(t, exp, o)
		noErrors(t, res)
		if res.Created != 0 || res.Updated != len(exp.Posts) {
			t.Fatalf("%s second run = %+v", file, res)
		}
		if got := e.entityCount(t, SourceFeed); got != n {
			t.Errorf("%s entities %d -> %d", file, n, got)
		}
	}

	exp := readFixtureFeed(t, "rss.xml")
	var draft Post
	for _, p := range exp.Posts {
		if p.SummaryOnly {
			draft = p
		}
	}
	if d := e.row(t, keyOf(SourceFeed, KindPost, draft.ID)); d.Status != "draft" {
		t.Errorf("summary-only item = %+v", d)
	}
	if res := e.run(t, exp, Options{SkipMedia: true}); res.Skipped != 1 {
		t.Errorf("without drafts: %+v", res)
	}
}

// An entity the owner edited after the import keeps its edits, access included.
func TestImportRun_KeepsOwnerEdits(t *testing.T) {
	e := newTestEnv(t, SourceSubstack)
	exp := readFixtureZip(t)
	picked := e.pickedPerson(t, SourceSubstack)
	o := Options{AuthorID: &picked, Drafts: true, SkipMedia: true}
	noErrors(t, e.run(t, exp, o))

	edit := func(key string, patch string) {
		t.Helper()
		tag, err := e.pool.Exec(context.Background(), `UPDATE hatamoto_entities SET attributes = attributes || $2::jsonb, updated_at = now() + interval '1 minute' WHERE metadata->>'import_key' = $1`, key, patch)
		if err != nil || tag.RowsAffected() != 1 {
			t.Fatalf("edit %s: %v %v", key, err, tag)
		}
	}
	edit("substack:post:1001", `{"access":{"level":"paid"},"seo_title":"Mine"}`)

	res := e.run(t, exp, o)
	noErrors(t, res)
	if len(res.KeptEdits) != 1 || res.Updated != 4 {
		t.Fatalf("second run: kept %v, updated %d", res.KeptEdits, res.Updated)
	}
	kept := e.row(t, "substack:post:1001")
	wantAccess(t, kept, map[string]any{"level": "paid"})
	if kept.Attrs["seo_title"] != "Mine" {
		t.Errorf("attribute lost: %v", kept.Attrs)
	}

	// With overwriting on, the attributes are replaced but a stored access is
	// still never dropped.
	o.OverwriteEdited = true
	res = e.run(t, exp, o)
	noErrors(t, res)
	if len(res.KeptEdits) != 0 {
		t.Fatalf("overwrite run kept %v", res.KeptEdits)
	}
	again := e.row(t, "substack:post:1001")
	wantAccess(t, again, map[string]any{"level": "paid"})
	if _, ok := again.Attrs["seo_title"]; ok {
		t.Errorf("overwrite kept the attribute: %v", again.Attrs)
	}
}

// The edit and access guards follow the entity, not the export's file name: a
// re-run under another file name still keeps what the owner changed.
func TestImportRun_KeepsOwnerEditsUnderNewFileName(t *testing.T) {
	e := newTestEnv(t, SourceSubstack)
	r, n := buildZip(t, "testdata/zip")
	a, err := OpenArchive(r, n, DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	read := func(name string) *Export {
		exp, err := readZip(a, name)
		if err != nil {
			t.Fatal(err)
		}
		return exp
	}
	expA, expB := read("export-a.zip"), read("export-b.zip")
	if expA.Ref == expB.Ref {
		t.Fatalf("refs match: %q", expA.Ref)
	}
	picked := e.pickedPerson(t, SourceSubstack)
	o := Options{AuthorID: &picked, Drafts: true, SkipMedia: true}
	res := e.run(t, expA, o)
	noErrors(t, res)
	if len(res.KeptEdits) != 0 {
		t.Fatalf("first run kept %v", res.KeptEdits)
	}
	tag, err := e.pool.Exec(context.Background(), `UPDATE hatamoto_entities SET attributes = attributes || '{"access":{"level":"paid"},"seo_title":"Mine"}'::jsonb, updated_at = now() + interval '1 minute' WHERE metadata->>'import_key' = 'substack:post:1001'`)
	if err != nil || tag.RowsAffected() != 1 {
		t.Fatalf("edit: %v %v", err, tag)
	}
	res = e.run(t, expB, o)
	noErrors(t, res)
	if len(res.KeptEdits) != 1 {
		t.Fatalf("kept %v", res.KeptEdits)
	}
	kept := e.row(t, "substack:post:1001")
	wantAccess(t, kept, map[string]any{"level": "paid"})
	if kept.Attrs["seo_title"] != "Mine" {
		t.Errorf("attribute lost: %v", kept.Attrs)
	}
	// A third run under the first name sees the same edit.
	res = e.run(t, expA, o)
	noErrors(t, res)
	if len(res.KeptEdits) != 1 {
		t.Fatalf("third run kept %v", res.KeptEdits)
	}
}

// A tag of the site that the first run adopted is not rewritten by later runs.
func TestImportRun_AdoptedTagKeptOnRerun(t *testing.T) {
	e := newTestEnv(t, SourceGhost)
	ctx := context.Background()
	parent, err := e.d.Taxonomy.CreateTerm(ctx, taxonomy.CreateTermInput{Kind: "tag", Name: "Parent tag", Slug: "adopt-parent"})
	if err != nil {
		t.Fatal(err)
	}
	own, err := e.d.Taxonomy.CreateTerm(ctx, taxonomy.CreateTermInput{Kind: "tag", Name: "Field notes (mine)", Slug: "field-notes", Description: "my own words", ParentID: &parent.ID})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = e.pool.Exec(ctx, `DELETE FROM hatamoto_terms WHERE id = ANY($1)`, []uuid.UUID{own.ID, parent.ID})
	})
	exp := readFixtureJSON(t)
	o := Options{Drafts: true, SkipMedia: true}
	for run := 1; run <= 2; run++ {
		noErrors(t, e.run(t, exp, o))
		got, err := e.d.Taxonomy.GetTerm(ctx, own.ID)
		if err != nil {
			t.Fatal(err)
		}
		if got.Name != own.Name || got.Description != "my own words" || got.ParentID == nil || *got.ParentID != parent.ID {
			t.Fatalf("run %d rewrote the adopted tag: %+v", run, got)
		}
	}
}

// A cancelled context during the content phase returns the context error
// instead of failing every remaining post; nothing is written.
func TestImportContent_CancelReturnsContextError(t *testing.T) {
	e := newTestEnv(t, SourceSubstack)
	exp := readFixtureZip(t)
	picked := e.pickedPerson(t, SourceSubstack)
	noErrors(t, e.run(t, exp, Options{AuthorID: &picked, Drafts: true, SkipMedia: true}))
	before := e.entityCount(t, SourceSubstack)
	r, err := NewRunner(e.d, wpimport.NewSourceStore(e.pool, exp.Source, exp.Ref), exp, Options{AuthorID: &picked, Drafts: true, SkipMedia: true})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := r.importContent(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v, want the context error", err)
	}
	if r.res.Failed != 0 || r.res.Created+r.res.Updated != 0 {
		t.Fatalf("failed %d, created %d, updated %d; a cancelled run must not list posts as failed", r.res.Failed, r.res.Created, r.res.Updated)
	}
	if got := e.entityCount(t, SourceSubstack); got != before {
		t.Fatalf("entities %d, was %d", got, before)
	}
}
