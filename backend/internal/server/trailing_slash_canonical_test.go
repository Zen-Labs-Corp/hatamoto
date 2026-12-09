package server

import (
	"context"
	"encoding/json/jsontext"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/menu"
)

type slashSchemas []*entity.EntitySchema

func (l slashSchemas) List(context.Context) ([]*entity.EntitySchema, error) { return l, nil }

// slashSnapshot builds a URL snapshot from schema settings with the
// trailing-slash setting on or off, through the registry like the server does.
func slashSnapshot(t *testing.T, on bool, defs map[string]string) *entity.URLSnapshot {
	t.Helper()
	var schemas slashSchemas
	for slug, settings := range defs {
		s := &entity.EntitySchema{ID: uuid.New(), Name: slug, Slug: slug}
		if settings != "" {
			s.Settings = jsontext.Value(settings)
		}
		schemas = append(schemas, s)
	}
	reg := entity.NewURLRegistry(schemas, nil)
	reg.SetTrailingSlash(func(context.Context) (bool, error) { return on, nil })
	snap, err := reg.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return snap
}

func TestSlashCanonicalAndRedirectTargets(t *testing.T) {
	t.Parallel()
	defs := map[string]string{
		"page":   "",
		"post":   "",
		"capped": `{"url_pattern":"/capped/{slug}","archive_path":"/capped","archive_limit":5}`,
	}
	for _, tc := range []struct {
		on                     bool
		canonical, cappedRedir string
	}{
		{true, "/about/", "/capped/"},
		{false, "/about", "/capped"},
	} {
		snap := slashSnapshot(t, tc.on, defs)
		f := newRouteFixture(t)
		f.deps.snapshot = func(context.Context) (*entity.URLSnapshot, error) { return snap, nil }
		f.deps.repo = &fakeResolveRepo{rows: []*entity.Entity{fixtureEntity("page", "about", "")}}
		srv := newRouteTestServer()
		res, _, err := srv.resolveRouteWith(context.Background(), f.deps, "/about", httptest.NewRequest("GET", "/about", nil))
		if err != nil || res == nil || res.CanonicalURL != tc.canonical {
			t.Errorf("on=%v: canonical = %+v %v, want %s", tc.on, res, err, tc.canonical)
		}
		res, _, err = srv.resolveRouteWith(context.Background(), f.deps, "/capped", httptest.NewRequest("GET", "/capped?page=2", nil))
		if err != nil || res == nil || res.Redirect == nil || res.Redirect.Target != tc.cappedRedir {
			t.Errorf("on=%v: capped redirect = %+v %v, want %s", tc.on, res, err, tc.cappedRedir)
		}
	}
}

func TestSlashEntryRedirectTarget(t *testing.T) {
	t.Parallel()
	schema := &entity.EntitySchema{Slug: "item", Name: "Item", Settings: []byte(
		`{"url_pattern":"/events/{slug}","archive_path":"/events","archive_groups":{"attribute":"sort","divisor":1000,"path":"v{n}","anchor_attribute":"label","redirect_entries":true}}`)}
	res := &resolvedPage{Kind: resolveKindEntity, URL: "/events/other", Entity: &entity.Entity{
		Slug: "other", Schema: schema, Attributes: []byte(`{"sort":1008,"label":"v1"}`)}}
	for on, want := range map[bool]string{true: "/events/v1/#v1", false: "/events/v1#v1"} {
		snap := slashSnapshot(t, on, map[string]string{"item": string(schema.Settings)})
		if got := entryRedirectTarget(context.Background(), snap, "", res); got != want {
			t.Errorf("on=%v: target = %q, want %q", on, got, want)
		}
	}
}

func TestSlashMenuAndRelatedLinks(t *testing.T) {
	t.Parallel()
	homeID, otherID := uuid.New(), uuid.New()
	str := func(s string) *string { return &s }
	items := map[string]struct {
		it      *menu.MenuItem
		on, off string
	}{
		"page entity":   {&menu.MenuItem{EntityID: &otherID, EntitySlug: str("about")}, "/about/", "/about"},
		"post entity":   {&menu.MenuItem{EntityID: &otherID, EntitySlug: str("hello"), EntitySchemaSlug: str("post")}, "/blog/hello/", "/blog/hello"},
		"archive":       {&menu.MenuItem{LinkType: menu.LinkTypeArchive, SchemaSlug: str("post")}, "/blog/", "/blog"},
		"home":          {&menu.MenuItem{EntityID: &homeID, EntitySlug: str("platform")}, "/", "/"},
		"typed url":     {&menu.MenuItem{URL: str("/x"), EntitySlug: str("about")}, "/x", "/x"},
		"archive stale": {&menu.MenuItem{LinkType: menu.LinkTypeArchive, SchemaSlug: str("gone"), URL: str("/kept")}, "/kept", "/kept"},
	}
	for _, on := range []bool{true, false} {
		snap := slashSnapshot(t, on, map[string]string{"page": "", "post": ""})
		l := &navLinks{snap: snap, homeID: homeID}
		for name, tc := range items {
			want := tc.off
			if on {
				want = tc.on
			}
			if got := l.menuHref(tc.it); got != want {
				t.Errorf("on=%v %s: %q, want %q", on, name, got, want)
			}
		}
		page := fixtureEntity("page", "about", "")
		wantPage := "/about"
		if on {
			wantPage = "/about/"
		}
		if h, ok := pageNavHref(context.Background(), snap, nil, homeID, page); !ok || h != wantPage {
			t.Errorf("on=%v: pageNavHref = %q %v, want %s", on, h, ok, wantPage)
		}
		got := relatedLocator(context.Background(), snap, nil, "page")(relEntity("other", entity.StatusPublished, `{}`))
		if want := strings.Replace(wantPage, "about", "other", 1); got != want {
			t.Errorf("on=%v: related = %q, want %q", on, got, want)
		}
	}
}
