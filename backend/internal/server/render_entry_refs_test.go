package server

import (
	"context"
	"slices"
	"testing"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/entity"
)

func TestOrderRefRows(t *testing.T) {
	t.Parallel()
	ent := func(slug string) *entity.Entity { return &entity.Entity{ID: uuid.New(), Slug: slug} }
	a, b, c := ent("a"), ent("b"), ent("c")
	s1, s2 := ent("shared"), ent("shared")
	missing := uuid.NewString()

	cases := []struct {
		name         string
		values       []string
		byID, bySlug []*entity.Entity
		want         []*entity.Entity
	}{
		{"stored order, shuffled lookup", []string{b.ID.String(), c.ID.String(), a.ID.String()}, []*entity.Entity{a, b, c}, nil, []*entity.Entity{b, c, a}},
		{"missing id skipped", []string{missing, a.ID.String()}, []*entity.Entity{a}, nil, []*entity.Entity{a}},
		{"repeated id once", []string{a.ID.String(), b.ID.String(), a.ID.String()}, []*entity.Entity{a, b}, nil, []*entity.Entity{a, b}},
		{"id then its slug once", []string{a.ID.String(), "a"}, []*entity.Entity{a}, []*entity.Entity{a}, []*entity.Entity{a}},
		{"slug resolves", []string{"c", a.ID.String()}, []*entity.Entity{a}, []*entity.Entity{c}, []*entity.Entity{c, a}},
		{"first of two same-slug rows", []string{"shared"}, nil, []*entity.Entity{s1, s2}, []*entity.Entity{s1}},
		{"missed uuid is not a slug", []string{missing}, nil, []*entity.Entity{{ID: uuid.New(), Slug: missing}}, nil},
		{"urn uuid picks by id", []string{uuid.MustParse(a.ID.String()).URN()}, []*entity.Entity{a}, nil, []*entity.Entity{a}},
		{"unknown slug skipped", []string{"nope"}, nil, []*entity.Entity{a}, nil},
	}
	for _, tc := range cases {
		got := orderRefRows(tc.values, tc.byID, tc.bySlug)
		if !slices.Equal(got, tc.want) {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestUnresolvedRefValues(t *testing.T) {
	t.Parallel()
	a, gone := &entity.Entity{ID: uuid.New()}, uuid.New()
	s := &entity.Entity{ID: uuid.New(), Slug: "s"}
	for name, c := range map[string]struct {
		values []string
		want   []string
	}{
		"id hit":      {[]string{a.ID.String()}, nil},
		"slug hit":    {[]string{"s"}, nil},
		"dup missing": {[]string{gone.String(), "s", gone.String(), "x", "x"}, []string{gone.String(), "x"}},
		"all missing": {[]string{"y", gone.String()}, []string{"y", gone.String()}},
	} {
		got := unresolvedRefValues(c.values, []*entity.Entity{a}, []*entity.Entity{s})
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: got %v, want %v", name, got, c.want)
		}
	}
}

func TestSplitRefValues(t *testing.T) {
	t.Parallel()
	id := uuid.New()
	ids, slugs := splitRefValues([]string{id.String(), "my-slug", "x"})
	if len(ids) != 1 || ids[0] != id || !slices.Equal(slugs, []string{"my-slug", "x"}) {
		t.Errorf("split = %v %v", ids, slugs)
	}
}

func TestListItemID(t *testing.T) {
	t.Parallel()
	e := &entity.Entity{ID: uuid.New(), Name: "N", Attributes: []byte(`{}`)}
	if got := listItem(e, "/x").ID; got != e.ID.String() {
		t.Errorf("listItem ID = %q, want %q", got, e.ID)
	}
	if got := relatedItems([]*entity.Entity{{ID: e.ID, Name: "N", Status: entity.StatusPublished, Attributes: []byte(`{}`)}}, "", 5,
		func(*entity.Entity) string { return "/x" }); len(got) != 1 || got[0].ID != e.ID.String() {
		t.Errorf("relatedItems ID = %+v", got)
	}
}

type pagedLister struct {
	rows  []*entity.Entity
	calls int
}

func (p *pagedLister) ListPublishedFiltered(_ context.Context, _ entity.ListFilter, page, perPage int) ([]*entity.Entity, int, error) {
	p.calls++
	lo := min((page-1)*perPage, len(p.rows))
	hi := min(lo+perPage, len(p.rows))
	return p.rows[lo:hi], len(p.rows), nil
}

func TestListAllPages(t *testing.T) {
	mk := func(n int) []*entity.Entity {
		rows := make([]*entity.Entity, n)
		for i := range rows {
			rows[i] = &entity.Entity{ID: uuid.New()}
		}
		return rows
	}
	l := &pagedLister{rows: mk(250)}
	got, err := listAllPages(context.Background(), l, entity.ListFilter{})
	if err != nil || len(got) != 250 || l.calls != 3 {
		t.Fatalf("got %d rows, %d calls, err %v; want 250 rows, 3 calls", len(got), l.calls, err)
	}
	if _, err := listAllPages(context.Background(), &pagedLister{rows: mk(refMaxPages*refPageSize + 1)}, entity.ListFilter{}); err == nil {
		t.Error("rows past the page bound must fail")
	}
}
