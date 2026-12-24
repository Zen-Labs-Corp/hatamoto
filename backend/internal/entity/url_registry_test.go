package entity

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"reflect"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"hatamoto.dev/core/internal/urlpattern"
)

func schemaWith(slug, settings string) *EntitySchema {
	s := &EntitySchema{ID: uuid.New(), Name: slug, Slug: slug}
	if settings != "" {
		s.Settings = jsontext.Value(settings)
	}
	return s
}

type fakeLister struct {
	schemas []*EntitySchema
	calls   int
}

func (f *fakeLister) List(context.Context) ([]*EntitySchema, error) {
	f.calls++
	return f.schemas, nil
}

func urlFor(t *testing.T, snap *URLSnapshot, schema string, attrs map[string]string, v urlpattern.Vars) string {
	t.Helper()
	u, ok, err := snap.Router().URLFor(schema, attrs, v)
	if err != nil || !ok {
		t.Fatalf("URLFor(%s) = %q,%v,%v", schema, u, ok, err)
	}
	return u
}

// With empty settings the registry must reproduce the core defaults.
func TestBuildURLSnapshot_Defaults(t *testing.T) {
	t.Parallel()
	snap, err := BuildURLSnapshot([]*EntitySchema{schemaWith("page", ""), schemaWith("post", `{}`), schemaWith("thing", "")}, nil)
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		schema string
		vars   urlpattern.Vars
		want   string
	}{
		{"page", urlpattern.Vars{Slug: "x"}, "/x"},
		{"thing", urlpattern.Vars{Slug: "x"}, "/x"},
		{"post", urlpattern.Vars{Slug: "x"}, "/blog/x"},
		{"blog", urlpattern.Vars{Slug: "x"}, "/blog/x"},
		{"article", urlpattern.Vars{Slug: "x"}, "/blog/x"},
		{"blog_post", urlpattern.Vars{Slug: "x"}, "/blog/x"},
	}
	for _, tc := range tests {
		if got := urlFor(t, snap, tc.schema, nil, tc.vars); got != tc.want {
			t.Errorf("%s: %q want %q", tc.schema, got, tc.want)
		}
	}
	post, _ := snap.Config("blog")
	if post.SchemaSlug != "post" || post.ArchivePath != "/blog" || post.SitemapGroup != "blog" || post.Explicit {
		t.Errorf("post config = %+v", post)
	}
	page, _ := snap.Config("page")
	if page.SitemapGroup != "misc" || page.ArchivePath != "" {
		t.Errorf("page config = %+v", page)
	}
	if _, ok := snap.Config("nope"); ok {
		t.Error("unknown schema should not resolve")
	}
	// /blog/x is a post, /x a page (page and thing share the default pattern).
	r := snap.Router()
	if c := r.Resolve("/blog/x"); len(c) < 1 || c[0].SchemaSlug != "post" {
		t.Errorf("resolve /blog/x = %+v", c)
	}
	if c := r.Resolve("/x"); len(c) != 2 {
		t.Errorf("resolve /x = %+v (page and thing share the default pattern)", c)
	}
}

// A legacy-style database with a `blog` row but no `post` row still gets the
// post defaults, and `post` resolves to it.
func TestBuildURLSnapshot_PostFamilyOwner(t *testing.T) {
	t.Parallel()
	snap, err := BuildURLSnapshot([]*EntitySchema{schemaWith("blog", ""), schemaWith("article", "")}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Configs()) != 1 {
		t.Fatalf("expected a single family route, got %d", len(snap.Configs()))
	}
	own, _ := snap.Router().CanonicalSchema("article")
	if own != "article" && own != "blog" {
		t.Fatalf("canonical = %q", own)
	}
	if got := urlFor(t, snap, "post", nil, urlpattern.Vars{Slug: "x"}); got != "/blog/x" {
		t.Errorf("post alias URL = %q", got)
	}
}

func TestBuildURLSnapshot_ExplicitSettings(t *testing.T) {
	t.Parallel()
	snap, err := BuildURLSnapshot([]*EntitySchema{
		schemaWith("page", ""),
		schemaWith("post", `{"url_pattern":"/news/{slug}","archive_path":"/news","aliases":["story"]}`),
		schemaWith("blog", `{"url_pattern":"/journal/{slug}","sitemap_group":"journal"}`),
		schemaWith("doc", `{"url_pattern":"/docs/{slug}","overrides":[{"attribute":"format","equals":"report","url_pattern":"/reports/{slug}","sitemap_group":"misc"},{"attribute":"kind","equals":"memo","url_pattern":"/memos/{slug}"}],"sitemap":{"priority":0.4,"changefreq":"yearly"},"section_pages":true}`),
		schemaWith("person", `{"url_pattern":"/people/{parent}/{slug}","sitemap_group":"crew"}`),
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	v := urlpattern.Vars{Slug: "x"}
	tests := []struct {
		schema string
		attrs  map[string]string
		vars   urlpattern.Vars
		want   string
	}{
		{"post", nil, v, "/news/x"},
		{"story", nil, v, "/news/x"},
		{"blog", nil, v, "/journal/x"}, // explicit settings opt out of the post family
		{"doc", nil, v, "/docs/x"},
		{"doc", map[string]string{"format": "report"}, v, "/reports/x"},
		{"person", nil, urlpattern.Vars{Parent: "p", Slug: "x"}, "/people/p/x"},
		{"person", nil, v, "/people/x"},
	}
	for _, tc := range tests {
		if got := urlFor(t, snap, tc.schema, tc.attrs, tc.vars); got != tc.want {
			t.Errorf("%s %v: %q want %q", tc.schema, tc.attrs, got, tc.want)
		}
	}
	doc, _ := snap.Config("doc")
	if doc.SitemapGroup != "docs" || !doc.SectionPages || !doc.Explicit ||
		doc.Sitemap.ChangeFreq != "yearly" || *doc.Sitemap.Priority != 0.4 {
		t.Errorf("doc = %+v", doc)
	}
	groups := []string{doc.Overrides[0].SitemapGroup, doc.Overrides[1].SitemapGroup}
	if !reflect.DeepEqual(groups, []string{"misc", "memos"}) {
		t.Errorf("override groups = %v", groups)
	}
	if blog, _ := snap.Config("blog"); blog.SitemapGroup != "journal" {
		t.Errorf("blog group = %q", blog.SitemapGroup)
	}
	if person, _ := snap.Config("person"); person.SitemapGroup != "crew" {
		t.Errorf("person group = %q", person.SitemapGroup)
	}
	// Explicit post (news) + explicit blog: no default family owner remains.
	if c := snap.Router().Resolve("/blog/x"); len(c) != 0 {
		t.Errorf("/blog/x should not resolve once post has its own pattern: %+v", c)
	}
}

// An explicit schema that claims a post-family slug (own slug or alias) owns
// the family: the empty default `post` must not register /post or sitemap rows.
func TestBuildURLSnapshot_ExplicitSchemaClaimsPostFamily(t *testing.T) {
	t.Parallel()
	snap, err := BuildURLSnapshot([]*EntitySchema{
		schemaWith("blog", `{"url_pattern":"/journal/{slug}","archive_path":"/journal","aliases":["post"]}`),
		schemaWith("post", ""),
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if c := snap.Router().Resolve("/blog/x"); len(c) != 0 {
		t.Errorf("/blog/x must not resolve: %+v", c)
	}
	if c := snap.Router().Resolve("/journal/x"); len(c) != 1 || c[0].SchemaSlug != "blog" {
		t.Errorf("/journal/x = %+v", c)
	}
	for _, cfg := range snap.Configs() {
		if cfg.SchemaSlug == "post" {
			t.Errorf("post must not be routed or in the sitemap: %+v", cfg)
		}
	}
	if own, ok := snap.Router().CanonicalSchema("post"); !ok || own != "blog" {
		t.Errorf("archive alias post -> %q,%v; want blog", own, ok)
	}
	if cfg, _ := snap.Config("blog"); cfg.ArchivePath != "/journal" {
		t.Errorf("blog archive = %q", cfg.ArchivePath)
	}
}

func TestBuildURLSnapshot_NeutralGroupFallbacks(t *testing.T) {
	t.Parallel()
	snap, err := BuildURLSnapshot([]*EntitySchema{
		schemaWith("flat", `{"url_pattern":"/{slug}"}`),
		schemaWith("sec", `{"url_pattern":"/a/b/{slug}"}`),
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if c, _ := snap.Config("flat"); c.SitemapGroup != "misc" {
		t.Errorf("flat group = %q", c.SitemapGroup)
	}
	if c, _ := snap.Config("sec"); c.SitemapGroup != "a" {
		t.Errorf("sec group = %q", c.SitemapGroup)
	}
}

func TestBuildURLSnapshot_InvalidSettingsFallBack(t *testing.T) {
	t.Parallel()
	snap, err := BuildURLSnapshot([]*EntitySchema{
		schemaWith("good", `{"url_pattern":"/g/{slug}"}`),
		schemaWith("bad", `{"url_pattern":"/nope"}`),
		schemaWith("garbage", `[1,2]`),
	}, nil)
	if err != nil {
		t.Fatalf("invalid stored settings must not fail the build: %v", err)
	}
	if got := urlFor(t, snap, "bad", nil, urlpattern.Vars{Slug: "x"}); got != "/x" {
		t.Errorf("bad = %q", got)
	}
	if got := urlFor(t, snap, "garbage", nil, urlpattern.Vars{Slug: "x"}); got != "/x" {
		t.Errorf("garbage = %q", got)
	}
	if got := urlFor(t, snap, "good", nil, urlpattern.Vars{Slug: "x"}); got != "/g/x" {
		t.Errorf("good = %q", got)
	}
}

func TestURLRegistry_CacheAndInvalidate(t *testing.T) {
	t.Parallel()
	l := &fakeLister{schemas: []*EntitySchema{schemaWith("doc", `{"url_pattern":"/docs/{slug}"}`)}}
	now := time.Unix(1000, 0)
	r := NewURLRegistry(l, nil)
	r.now = func() time.Time { return now }
	ctx := context.Background()

	u, ok, err := r.URLFor(ctx, "doc", nil, urlpattern.Vars{Slug: "x"})
	if err != nil || !ok || u != "/docs/x" {
		t.Fatalf("got %q %v %v", u, ok, err)
	}
	_, _ = r.Snapshot(ctx)
	if l.calls != 1 {
		t.Fatalf("snapshot should be cached, calls=%d", l.calls)
	}

	l.schemas = []*EntitySchema{schemaWith("doc", `{"url_pattern":"/papers/{slug}"}`)}
	if u, _, _ := r.URLFor(ctx, "doc", nil, urlpattern.Vars{Slug: "x"}); u != "/docs/x" {
		t.Fatalf("stale cache expected before invalidate, got %q", u)
	}
	r.Invalidate()
	if u, _, _ := r.URLFor(ctx, "doc", nil, urlpattern.Vars{Slug: "x"}); u != "/papers/x" {
		t.Fatalf("after invalidate got %q", u)
	}

	l.schemas = []*EntitySchema{schemaWith("doc", `{"url_pattern":"/files/{slug}"}`)}
	now = now.Add(urlRegistryTTL + time.Second)
	if u, _, _ := r.URLFor(ctx, "doc", nil, urlpattern.Vars{Slug: "x"}); u != "/files/x" {
		t.Fatalf("after TTL got %q", u)
	}
}

func TestService_SchemaChangesInvalidateURLRegistry(t *testing.T) {
	t.Parallel()
	svc, _, _ := newTestService()
	ctx := context.Background()
	reg := svc.URLRegistry()

	created, err := svc.CreateSchema(ctx, &CreateSchemaInput{
		Name: "Doc", Slug: "doc", Schema: validSchemaJSON,
		Settings: jsontext.Value(`{"url_pattern":"/docs/{slug}"}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	if u, ok, _ := reg.URLFor(ctx, "doc", nil, urlpattern.Vars{Slug: "x"}); !ok || u != "/docs/x" {
		t.Fatalf("after create: %q %v", u, ok)
	}

	upd := jsontext.Value(`{"url_pattern":"/papers/{slug}"}`)
	if _, err := svc.UpdateSchema(ctx, created.ID, &UpdateSchemaInput{Settings: &upd}); err != nil {
		t.Fatal(err)
	}
	if u, _, _ := reg.URLFor(ctx, "doc", nil, urlpattern.Vars{Slug: "x"}); u != "/papers/x" {
		t.Fatalf("after update: %q", u)
	}

	if err := svc.DeleteSchema(ctx, created.ID); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := reg.URLFor(ctx, "doc", nil, urlpattern.Vars{Slug: "x"}); ok {
		t.Fatal("deleted schema should no longer resolve")
	}
}

func TestService_RejectsInvalidSettings(t *testing.T) {
	t.Parallel()
	svc, _, _ := newTestService()
	_, err := svc.CreateSchema(context.Background(), &CreateSchemaInput{
		Name: "Doc", Slug: "doc", Schema: validSchemaJSON, Settings: jsontext.Value(`{"url_pattern":"/x"}`),
	})
	if err == nil {
		t.Fatal("expected validation error")
	}
}

func TestService_SchemaChangeCallback(t *testing.T) {
	t.Parallel()
	svc, _, _ := newTestService()
	ctx := context.Background()
	calls := 0
	svc.SetOnSchemaChange(func() { calls++ })

	created, err := svc.CreateSchema(ctx, &CreateSchemaInput{Name: "Doc", Slug: "doc", Schema: validSchemaJSON})
	if err != nil {
		t.Fatal(err)
	}
	upd := jsontext.Value(`{"archive_path":"/docs","url_pattern":"/docs/{slug}"}`)
	if _, err := svc.UpdateSchema(ctx, created.ID, &UpdateSchemaInput{Settings: &upd}); err != nil {
		t.Fatal(err)
	}
	if err := svc.DeleteSchema(ctx, created.ID); err != nil {
		t.Fatal(err)
	}
	if calls != 3 {
		t.Fatalf("callback ran %d times, want 3 (create, update, delete)", calls)
	}
	// A failed change must not purge anything.
	if _, err := svc.CreateSchema(ctx, &CreateSchemaInput{Name: "Bad", Slug: "bad", Schema: validSchemaJSON, Settings: jsontext.Value(`{"url_pattern":"/x"}`)}); err == nil {
		t.Fatal("expected validation error")
	}
	if calls != 3 {
		t.Fatalf("callback ran for a rejected change: %d", calls)
	}
}

func TestBuildURLSnapshot_ArchiveGroups(t *testing.T) {
	t.Parallel()
	const groups = `"archive_groups":{"attribute":"sort","divisor":1000,"path":"v{n}","anchor_attribute":"name"}`
	snap, err := BuildURLSnapshot([]*EntitySchema{
		schemaWith("item", `{"url_pattern":"/items/{slug}","archive_path":"/items","archive_limit":10,`+groups+`}`),
		schemaWith("plain", `{"url_pattern":"/p/{slug}","archive_path":"/p"}`),
		schemaWith("bad", `{"url_pattern":"/b/{slug}","archive_path":"/b","archive_limit":"x","archive_groups":{"attribute":"sort","divisor":0,"path":"v"}}`),
		schemaWith("nopath", `{"url_pattern":"/n/{slug}",`+groups+`}`),
		schemaWith("big", `{"url_pattern":"/g/{slug}","archive_path":"/g","archive_limit":5000}`),
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	cfg := func(slug string) *SchemaURLConfig {
		c, ok := snap.Config(slug)
		if !ok {
			t.Fatalf("no config for %s", slug)
		}
		return c
	}
	if c := cfg("item"); c.ArchiveLimit != 10 || !c.ArchiveGroups.Enabled() || c.ArchiveGroups.Path != "v{n}" {
		t.Errorf("item = limit %d groups %+v", c.ArchiveLimit, c.ArchiveGroups)
	}
	for _, slug := range []string{"plain", "bad", "nopath"} {
		if c := cfg(slug); c.ArchiveLimit != 0 || c.ArchiveGroups != (ArchiveGroupsSettings{}) {
			t.Errorf("%s must have no archive limit/groups: %d %+v", slug, c.ArchiveLimit, c.ArchiveGroups)
		}
	}
	if c := cfg("big"); c.ArchiveLimit != MaxArchiveLimit {
		t.Errorf("big limit = %d, want clamp to %d", c.ArchiveLimit, MaxArchiveLimit)
	}
	if got := urlFor(t, snap, "bad", nil, urlpattern.Vars{Slug: "x"}); got != "/b/x" {
		t.Errorf("invalid groups must not reset routing: %q", got)
	}
}

func TestURLSnapshot_OverrideAttributesGroups(t *testing.T) {
	t.Parallel()
	build := func(a, b string) []string {
		snap, err := BuildURLSnapshot([]*EntitySchema{schemaWith("item", a), schemaWith("other", b)}, nil)
		if err != nil {
			t.Fatal(err)
		}
		return snap.OverrideAttributes()
	}
	if got := build(`{"archive_path":"/i"}`, ``); len(got) != 0 {
		t.Errorf("no groups/overrides = %v", got)
	}
	const g = `"archive_groups":{"attribute":"sort","divisor":1,"path":"v{n}","anchor_attribute":"name"}`
	if got, want := build(`{"archive_path":"/i",`+g+`}`, `{"overrides":[{"attribute":"kind","equals":"a","url_pattern":"/a/{slug}"}]}`), []string{"kind", "name", "sort"}; !reflect.DeepEqual(got, want) {
		t.Errorf("with groups = %v want %v", got, want)
	}
	if got, want := build(`{"archive_path":"/i","archive_groups":{"attribute":"sort","divisor":1,"path":"v{n}"}}`, `{"overrides":[{"attribute":"sort","equals":"a","url_pattern":"/a/{slug}"}]}`), []string{"sort"}; !reflect.DeepEqual(got, want) {
		t.Errorf("dedupe = %v want %v", got, want)
	}
}

// blockingLister lets a test hold List open and count concurrent loads.
type blockingLister struct {
	schemas []*EntitySchema
	calls   atomic.Int32
	err     error
	release chan struct{}
}

func (l *blockingLister) List(context.Context) ([]*EntitySchema, error) {
	l.calls.Add(1)
	if l.release != nil {
		<-l.release
	}
	return l.schemas, l.err
}

func snapshotBurst(t *testing.T, r *URLRegistry, n int) []error {
	t.Helper()
	var wg sync.WaitGroup
	start := make(chan struct{})
	errs := make([]error, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, errs[i] = r.Snapshot(context.Background())
		}()
	}
	close(start)
	wg.Wait()
	return errs
}

func TestURLRegistry_ColdSnapshotsShareOneLoad(t *testing.T) {
	t.Parallel()
	l := &blockingLister{release: make(chan struct{})}
	r := NewURLRegistry(l, nil)
	go func() {
		if !r.flight.WaitForWaiters(50, 30*time.Second) {
			t.Error("not every caller joined the flight")
		}
		close(l.release)
	}()
	for _, err := range snapshotBurst(t, r, 50) {
		if err != nil {
			t.Fatal(err)
		}
	}
	if n := l.calls.Load(); n != 1 {
		t.Fatalf("lister ran %d times, want 1", n)
	}
}

func TestURLRegistry_FailedLoadIsShared(t *testing.T) {
	t.Parallel()
	boom := errors.New("db down")
	l := &blockingLister{err: boom}
	r := NewURLRegistry(l, nil)
	for _, err := range snapshotBurst(t, r, 50) {
		if !errors.Is(err, boom) {
			t.Fatalf("err = %v", err)
		}
	}
	if n := l.calls.Load(); n != 1 {
		t.Fatalf("lister ran %d times, want 1", n)
	}
}

func TestURLRegistry_InvalidateDuringLoadIsNotOverwritten(t *testing.T) {
	t.Parallel()
	l := &blockingLister{
		schemas: []*EntitySchema{schemaWith("doc", `{"url_pattern":"/old/{slug}"}`)},
		release: make(chan struct{}),
	}
	r := NewURLRegistry(l, nil)
	ctx := context.Background()
	done := make(chan struct{})
	go func() { defer close(done); _, _ = r.Snapshot(ctx) }()
	for l.calls.Load() == 0 {
		time.Sleep(time.Millisecond)
	}
	r.Invalidate()
	close(l.release)
	<-done

	l.schemas = []*EntitySchema{schemaWith("doc", `{"url_pattern":"/new/{slug}"}`)}
	u, _, err := r.URLFor(ctx, "doc", nil, urlpattern.Vars{Slug: "x"})
	if err != nil || u != "/new/x" {
		t.Fatalf("got %q %v; the older load must not be cached over the invalidation", u, err)
	}
}

func TestBuildURLSnapshot_Feed(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, settings string
		feed           bool
		archive        string
	}{
		{"on", `{"url_pattern":"/changelog/{slug}","archive_path":"/changelog","feed":true}`, true, "/changelog"},
		{"no archive", `{"url_pattern":"/changelog/{slug}","feed":true}`, false, ""},
		{"bad value keeps routing", `{"url_pattern":"/changelog/{slug}","archive_path":"/changelog","feed":"yes"}`, false, "/changelog"},
	} {
		schemas := []*EntitySchema{schemaWith("entry", tc.settings)}
		snap, err := BuildURLSnapshot(schemas, nil)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		cfg, ok := snap.Config("entry")
		if !ok {
			t.Fatalf("%s: no config", tc.name)
		}
		if cfg.Feed != tc.feed || cfg.ArchivePath != tc.archive {
			t.Errorf("%s: Feed=%v ArchivePath=%q, want %v %q", tc.name, cfg.Feed, cfg.ArchivePath, tc.feed, tc.archive)
		}
		if got := snap.EntityPath(&Entity{Slug: "x", Schema: schemas[0]}, nil); got != "/changelog/x" {
			t.Errorf("%s: path = %q, want /changelog/x", tc.name, got)
		}
	}
}

func TestURLRoutingIgnoresFeed(t *testing.T) {
	t.Parallel()
	a := jsontext.Value(`{"url_pattern":"/x/{slug}","archive_path":"/x"}`)
	b := jsontext.Value(`{"url_pattern":"/x/{slug}","archive_path":"/x","feed":true}`)
	if urlRouting(a) != urlRouting(b) {
		t.Error("feed must not count as a URL routing change")
	}
}

// The post path is empty when the URL pattern needs more than the slug.
func TestURLSnapshot_PostPath(t *testing.T) {
	for pattern, want := range map[string]string{
		"/news/{slug}":           "/news/hello",
		"/{year}/{month}/{slug}": "",
	} {
		snap, err := BuildURLSnapshot([]*EntitySchema{schemaWith("post", `{"url_pattern":"`+pattern+`"}`)}, nil)
		if err != nil {
			t.Fatal(err)
		}
		if got := snap.PostPath("hello"); got != want {
			t.Errorf("%s: %q, want %q", pattern, got, want)
		}
	}
}

func TestURLSnapshot_HasPostArchive(t *testing.T) {
	for settings, want := range map[string]bool{
		`{}`: true, // the built-in /blog
		`{"url_pattern":"/{year}/{month}/{slug}"}`:            false,
		`{"url_pattern":"/{slug}","archive_path":"/journal"}`: true,
	} {
		snap, err := BuildURLSnapshot([]*EntitySchema{schemaWith("post", settings)}, nil)
		if err != nil {
			t.Fatal(err)
		}
		if got := snap.HasPostArchive(); got != want {
			t.Errorf("%s: %v, want %v", settings, got, want)
		}
	}
}
