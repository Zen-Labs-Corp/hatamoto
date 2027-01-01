package server

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	"errors"
	"log/slog"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/cdnpurge"
	"hatamoto.dev/core/internal/config"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/purgestate"
	"hatamoto.dev/core/internal/urlpattern"
)

func TestPurgeItemRules(t *testing.T) {
	id := uuid.New()
	live := &entity.Entity{ID: id, Status: entity.StatusPublished}
	draft := &entity.Entity{ID: id, Status: entity.StatusDraft}
	for name, c := range map[string]struct {
		ev   entity.Event
		kind string // "" = no purge
	}{
		"publish":          {entity.Event{Kind: entity.EventPublished, ID: id}, pgKindPublished},
		"edit live":        {entity.Event{Kind: entity.EventUpdated, ID: id, Status: "published", PrevStatus: "published"}, pgKindPublished},
		"unpublish":        {entity.Event{Kind: entity.EventUpdated, ID: id, Status: "draft", PrevStatus: "published"}, pgKindUnpublished},
		"edit draft":       {entity.Event{Kind: entity.EventUpdated, ID: id, Status: "draft", PrevStatus: "draft"}, ""},
		"create draft":     {entity.Event{Kind: entity.EventCreated, ID: id, Status: "draft"}, ""},
		"delete live":      {entity.Event{Kind: entity.EventDeleted, ID: id, Entity: live}, pgKindDeleted},
		"delete draft":     {entity.Event{Kind: entity.EventDeleted, ID: id, Entity: draft}, ""},
		"import":           {entity.Event{Kind: entity.EventImportCompleted, Import: &entity.ImportSummary{IDs: []uuid.UUID{id}}}, pgKindImport},
		"import none kept": {entity.Event{Kind: entity.EventImportCompleted, Import: &entity.ImportSummary{}}, ""},
	} {
		it, ok := purgeItem(c.ev)
		if ok != (c.kind != "") || it.Kind != c.kind {
			t.Errorf("%s: got (%q, %v), want kind %q", name, it.Kind, ok, c.kind)
		}
	}
}

func TestPurgeResolverURLs(t *testing.T) {
	ents := map[uuid.UUID]*entity.Entity{}
	add := func(slug, schema, locale string, st entity.EntityStatus) *entity.Entity {
		e := &entity.Entity{ID: uuid.New(), Slug: slug, Locale: locale, Status: st,
			Schema: &entity.EntitySchema{Slug: schema, IsBuiltin: schema == entity.PartSchemaSlug || schema == entity.BlockSchemaSlug}, Attributes: jsontext.Value(`{}`)}
		ents[e.ID] = e
		return e
	}
	warned := 0
	base := "https://example.com"
	res := &purgeResolver{
		baseURL: func(context.Context) string { return base },
		get: func(_ context.Context, id uuid.UUID) (*entity.Entity, error) {
			if e, ok := ents[id]; ok {
				return e, nil
			}
			return nil, entity.ErrEntityNotFound
		},
		locate: func(_ context.Context, e *entity.Entity) entity.EntityLocation {
			if e.Schema.Slug == "post" {
				return entity.EntityLocation{Path: "/blog/" + e.Slug, ArchivePath: "/blog"}
			}
			return entity.EntityLocation{Path: "/" + e.Slug}
		},
		localeHidden: func(_ context.Context, l string) bool { return l == "fr" },
		warnBase:     func() { warned++ },
	}
	ctx := context.Background()
	check := func(name string, got []string, want ...string) {
		t.Helper()
		if len(got) != len(want) {
			t.Errorf("%s: got %v want %v", name, got, want)
			return
		}
		for i := range want {
			if got[i] != want[i] {
				t.Errorf("%s: got %v want %v", name, got, want)
				return
			}
		}
	}

	page := add("a", "page", "en", entity.StatusPublished)
	post := add("p", "post", "en", entity.StatusPublished)
	check("page", res.URLs(ctx, cdnpurge.Item{Kind: pgKindPublished, ID: page.ID}), "https://example.com/a")
	check("post with archive", res.URLs(ctx, cdnpurge.Item{Kind: pgKindPublished, ID: post.ID}),
		"https://example.com/blog/p", "https://example.com/blog")

	check("hidden locale", res.URLs(ctx, cdnpurge.Item{Kind: pgKindPublished, ID: add("b", "page", "fr", entity.StatusPublished).ID}))
	check("part schema", res.URLs(ctx, cdnpurge.Item{Kind: pgKindPublished, ID: add("c", entity.PartSchemaSlug, "en", entity.StatusPublished).ID}))
	check("block schema", res.URLs(ctx, cdnpurge.Item{Kind: pgKindPublished, ID: add("d", entity.BlockSchemaSlug, "en", entity.StatusPublished).ID}))
	check("reverted publish", res.URLs(ctx, cdnpurge.Item{Kind: pgKindPublished, ID: add("e", "page", "en", entity.StatusDraft).ID}))
	check("unpublished draft keeps old URL", res.URLs(ctx, cdnpurge.Item{Kind: pgKindUnpublished, ID: add("f", "page", "en", entity.StatusDraft).ID}), "https://example.com/f")
	check("deleted", res.URLs(ctx, cdnpurge.Item{Kind: pgKindDeleted, Entity: page}), "https://example.com/a")
	check("import", res.URLs(ctx, cdnpurge.Item{Kind: pgKindImport, IDs: []uuid.UUID{page.ID, uuid.New()}}), "https://example.com/a")
	check("paths", res.URLs(ctx, cdnpurge.Item{Paths: []string{"/old", "/old/x"}}), "https://example.com/old", "https://example.com/old/x")
	check("all item", res.URLs(ctx, cdnpurge.Item{All: true}))

	base = ""
	check("no base", res.URLs(ctx, cdnpurge.Item{Paths: []string{"/old"}}))
	if warned != 1 {
		t.Errorf("warnBase called %d times, want 1", warned)
	}
}

func TestPurgeResolverURLsBothFormsWithTrailingSlash(t *testing.T) {
	e := &entity.Entity{ID: uuid.New(), Slug: "p", Locale: "en", Status: entity.StatusPublished,
		Schema: &entity.EntitySchema{Slug: "post"}, Attributes: jsontext.Value(`{}`)}
	res := &purgeResolver{
		baseURL: func(context.Context) string { return "https://example.com" },
		get:     func(context.Context, uuid.UUID) (*entity.Entity, error) { return e, nil },
		locate: func(context.Context, *entity.Entity) entity.EntityLocation {
			return entity.EntityLocation{Path: "/blog/p", ArchivePath: "/blog"}
		},
		public: func(_ context.Context, p string) string { return urlpattern.PublicPath(p, true) },
	}
	ctx := context.Background()
	got := res.URLs(ctx, cdnpurge.Item{Kind: pgKindPublished, ID: e.ID})
	want := []string{"https://example.com/blog/p", "https://example.com/blog/p/", "https://example.com/blog", "https://example.com/blog/"}
	if !slices.Equal(got, want) {
		t.Errorf("entity: got %v want %v", got, want)
	}
	got = res.URLs(ctx, cdnpurge.Item{Paths: []string{"/old"}})
	want = []string{"https://example.com/old", "https://example.com/old/"}
	if !slices.Equal(got, want) {
		t.Errorf("paths: got %v want %v", got, want)
	}
}

func TestNewPurgeRunnerNilWhenUnset(t *testing.T) {
	purgestate.Reset()
	t.Cleanup(purgestate.Reset)
	s := &Server{cfg: &config.Config{}}
	if s.newPurgeRunner() != nil {
		t.Error("runner built with nothing configured")
	}
	s.cfg.Purge.URL = "https://cdn.example.com/purge"
	if s.newPurgeRunner() == nil {
		t.Error("runner not built with a purge URL")
	}
}

func TestPageCacheClearNotifiesPurge(t *testing.T) {
	n := 0
	p := &pageCacheService{cleared: func() { n++ }}
	if _, err := p.Clear(context.Background()); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Errorf("cleared called %d times, want 1", n)
	}
}

type fakeNotifier struct{ items []cdnpurge.Item }

func (f *fakeNotifier) Notify(it cdnpurge.Item) { f.items = append(f.items, it) }

func TestPurgeSinkEntryUsers(t *testing.T) {
	id := uuid.New()
	u1, u2 := uuid.New(), uuid.New()
	live := &entity.Entity{ID: id, Status: entity.StatusPublished}
	updated := entity.Event{Kind: entity.EventUpdated, ID: id, Status: "published", PrevStatus: "published"}
	type res struct {
		ids   []uuid.UUID
		every bool
		err   error
	}
	for name, c := range map[string]struct {
		ev        entity.Event
		res       res
		wantItems []cdnpurge.Item
		wantCalls [][]uuid.UUID
		wantWarn  bool
	}{
		"two users": {updated, res{ids: []uuid.UUID{u1, u2}},
			[]cdnpurge.Item{{Kind: pgKindPublished, ID: id}, {Kind: pgKindImport, IDs: []uuid.UUID{u1, u2}}},
			[][]uuid.UUID{{id}}, false},
		"menu user": {updated, res{every: true},
			[]cdnpurge.Item{{Kind: pgKindPublished, ID: id}, {All: true}},
			[][]uuid.UUID{{id}}, false},
		"draft edit": {entity.Event{Kind: entity.EventUpdated, ID: id, Status: "draft", PrevStatus: "draft"}, res{ids: []uuid.UUID{u1}},
			nil, nil, false},
		"delete live": {entity.Event{Kind: entity.EventDeleted, ID: id, Entity: live}, res{ids: []uuid.UUID{u1}},
			[]cdnpurge.Item{{Kind: pgKindDeleted, ID: id, Entity: live}, {Kind: pgKindImport, IDs: []uuid.UUID{u1}}},
			[][]uuid.UUID{{id}}, false},
		"import": {entity.Event{Kind: entity.EventImportCompleted, Import: &entity.ImportSummary{IDs: []uuid.UUID{id, u2}}}, res{ids: []uuid.UUID{u1}},
			[]cdnpurge.Item{{Kind: pgKindImport, IDs: []uuid.UUID{id, u2}}, {Kind: pgKindImport, IDs: []uuid.UUID{u1}}},
			[][]uuid.UUID{{id, u2}}, false},
		"lookup error": {updated, res{err: errors.New("boom")},
			[]cdnpurge.Item{{Kind: pgKindPublished, ID: id}},
			[][]uuid.UUID{{id}}, true},
	} {
		var calls [][]uuid.UUID
		var logs bytes.Buffer
		n := &fakeNotifier{}
		sink := purgeSink{
			r: n,
			users: func(_ context.Context, targets []uuid.UUID) ([]uuid.UUID, bool, error) {
				calls = append(calls, targets)
				return c.res.ids, c.res.every, c.res.err
			},
			logger: slog.New(slog.NewTextHandler(&logs, nil)),
		}
		sink.Emit(context.Background(), c.ev)
		if !reflect.DeepEqual(n.items, c.wantItems) {
			t.Errorf("%s: items = %+v, want %+v", name, n.items, c.wantItems)
		}
		if !reflect.DeepEqual(calls, c.wantCalls) {
			t.Errorf("%s: lookups = %v, want %v", name, calls, c.wantCalls)
		}
		if got := strings.Count(logs.String(), "level=WARN"); got != map[bool]int{true: 1, false: 0}[c.wantWarn] {
			t.Errorf("%s: %d warnings: %s", name, got, logs.String())
		}
	}
}

func TestPurgeSinkTranslatedFactUpdate(t *testing.T) {
	for _, tc := range []struct{ name, locale, path string }{
		{"translated page", "fr", "/fr/hours"},
		{"single language", "en", "/hours"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			target, page := uuid.New(), uuid.New()
			n := &fakeNotifier{}
			sink := purgeSink{
				r: n,
				users: func(_ context.Context, ids []uuid.UUID) ([]uuid.UUID, bool, error) {
					if !slices.Equal(ids, []uuid.UUID{target}) {
						t.Fatalf("lookup targets = %v, want changed entry %s", ids, target)
					}
					return []uuid.UUID{page}, false, nil
				},
			}
			sink.Emit(context.Background(), entity.Event{Kind: entity.EventUpdated, ID: target, Status: "published", PrevStatus: "published"})
			if len(n.items) != 2 || n.items[1].Kind != pgKindImport || !slices.Equal(n.items[1].IDs, []uuid.UUID{page}) {
				t.Fatalf("purge items = %+v; want embedding page queued", n.items)
			}
			res := &purgeResolver{
				baseURL: func(context.Context) string { return "https://example.test" },
				get: func(_ context.Context, id uuid.UUID) (*entity.Entity, error) {
					if id != page {
						t.Fatalf("resolved %s, want embedding page %s", id, page)
					}
					return &entity.Entity{ID: page, Locale: tc.locale, Slug: "hours", Status: entity.StatusPublished, Schema: &entity.EntitySchema{Slug: "page"}}, nil
				},
				locate: func(_ context.Context, e *entity.Entity) entity.EntityLocation {
					return entity.EntityLocation{Path: tc.path}
				},
			}
			if got := res.URLs(context.Background(), n.items[1]); !slices.Equal(got, []string{"https://example.test" + tc.path}) {
				t.Fatalf("purge URLs = %v", got)
			}
		})
	}
}
