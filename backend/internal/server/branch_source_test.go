package server

import (
	"context"
	"regexp"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/changeset"
	"hatamoto.dev/core/internal/contentsource"
	"hatamoto.dev/core/internal/history"
)

var allBranchKinds = map[changeset.Kind]bool{
	changeset.KindEntity: true, changeset.KindTerm: true, changeset.KindMenu: true,
	changeset.KindRedirect: true, changeset.KindMedia: true,
}

func testBranchRelIn() branchRelIn {
	return branchRelIn{
		CSID: 42, Kinds: allBranchKinds, EntityCols: []string{"id", "status", "published_at", "updated_at"},
		Defs: history.Defaults{"hatamoto_terms": {"origin": `'owner'::text`}},
	}
}

var bareTable = regexp.MustCompile(`(?:^|[^.\w])hatamoto_\w+`)

func TestBranchRelationsQualified(t *testing.T) {
	src := newBranchSource(testBranchRelIn())
	for _, table := range src.Tables() {
		rel := src.Relation(table)
		if m := bareTable.FindString(rel); m != "" {
			t.Errorf("%s: unqualified table %q in %s", table, m, rel)
		}
		if !strings.Contains(rel, "public.") {
			t.Errorf("%s: relation not schema-qualified: %s", table, rel)
		}
		if !strings.Contains(rel, "ci.changeset_id = 42") && table != branchMedia {
			t.Errorf("%s: relation does not read the branch items: %s", table, rel)
		}
		ctx := contentsource.With(context.Background(), src)
		out := contentsource.Shadow(ctx, "SELECT * FROM "+table+" x")
		if strings.Count(out, "WITH hatamoto_") != 1 || !strings.HasPrefix(out, "WITH "+table+" AS (") {
			t.Errorf("%s: shadow output is not one WITH: %.120s", table, out)
		}
	}
}

func TestBranchRelationsKinds(t *testing.T) {
	in := testBranchRelIn()
	in.Kinds = map[changeset.Kind]bool{changeset.KindTerm: true, changeset.KindMenu: true}
	got := strings.Join(newBranchSource(in).Tables(), " ")
	if got != "hatamoto_menu_items hatamoto_menus hatamoto_terms" {
		t.Errorf("tables = %q", got)
	}
	in.Kinds = nil
	if src := newBranchSource(in); len(src.Tables()) != 0 || src.Relation(branchEntities) != "" {
		t.Errorf("no items still shadow %v", src.Tables())
	}
	all := strings.Join(newBranchSource(testBranchRelIn()).Tables(), " ")
	if all != "hatamoto_entities hatamoto_media hatamoto_menu_items hatamoto_menus hatamoto_redirects hatamoto_terms" {
		t.Errorf("all tables = %q", all)
	}
}

func TestBranchRelationsDrafts(t *testing.T) {
	in := testBranchRelIn()
	live := newBranchSource(in).Relation(branchEntities)
	in.LiveDrafts = true
	drafts := newBranchSource(in).Relation(branchEntities)
	if strings.HasPrefix(live, "SELECT e.* FROM public.hatamoto_entities e WHERE") == false || strings.Contains(live, "AS published_at") {
		t.Errorf("live part of an editor view is not plain: %.200s", live)
	}
	if !strings.HasPrefix(drafts, entitiesDraftsSQL(in.EntityCols)+" WHERE") {
		t.Errorf("live part with drafts is not the draft remap: %.300s", drafts)
	}
}

func TestBranchRelationsNoPayloadText(t *testing.T) {
	in := testBranchRelIn()
	in.CSID = -7
	rel := newBranchSource(in).Relation(branchTerms)
	if !strings.Contains(rel, "ci.changeset_id = -7") {
		t.Errorf("changeset id is not formatted from the int: %s", rel)
	}
	if strings.Contains(rel, "'origin', pg_catalog.to_jsonb('owner'::text)") == false {
		t.Errorf("new rows do not start from the literal defaults: %s", rel)
	}
}

func TestBranchSourceMemo(t *testing.T) {
	b := &branchSource{}
	calls := 0
	build := func() (any, error) { calls++; return calls, nil }
	x, _ := b.Memo("k", build)
	y, _ := b.Memo("k", build)
	if x != y || calls != 1 {
		t.Errorf("memo built %d times: %v %v", calls, x, y)
	}
	if _, ok := b.At(); ok || !b.ReadOnly() {
		t.Error("a branch is read only and not a point in time")
	}
}
